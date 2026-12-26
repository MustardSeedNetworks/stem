/*
 * port_drops.c - the frames that a port of this computer dropped, and why (stem_integrity.h)
 */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <dirent.h>
#include <unistd.h>

#include "platform_config.h"
#include "stem_integrity.h"

#if PLATFORM_LINUX
#include <linux/ethtool.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/socket.h>

#include <net/if.h>
#endif

/* Some drivers count one frame in two of these. That only makes the loss on the way smaller
 * than it was, never larger. */
static const char *const counters[] = {"rx_missed_errors", "rx_fifo_errors", "rx_dropped",
                                       "tx_dropped"};

static bool read_counter(const char *sysfs, const char *interface, const char *name,
                         uint64_t *value)
{
    char      path[256];
    const int needed = snprintf(path, sizeof(path), "%s/%s/statistics/%s", sysfs, interface, name);
    FILE     *f      = needed > 0 && (size_t)needed < sizeof(path) ? fopen(path, "r") : NULL;
    if (!f) {
        return false;
    }
    char       text[32] = "";
    const bool read     = fgets(text, sizeof(text), f) != NULL;
    fclose(f);
    char *end;
    errno  = 0;
    *value = strtoull(text, &end, 10);
    return read && errno == 0 && end != text && (*end == '\n' || *end == '\0');
}

static bool has_one_of(const char *name, const char *const *words)
{
    for (; *words; words++) {
        if (strcasestr(name, *words)) {
            return true;
        }
    }
    return false;
}

bool is_receive_drop_counter(const char *name)
{
    static const char *const words[] = {"miss",       "drop", "discard", "no_buf",
                                        "out_of_buf", "fifo", NULL};
    static const char *const other[] = {"tx", "xdp", NULL};
    return has_one_of(name, words) && !has_one_of(name, other);
}

bool is_checksum_error_counter(const char *name)
{
    static const char *const words[] = {"crc", "fcs", "frame_check", NULL};
    /* Fibre Channel over Ethernet has a checksum of its own inside the frame. */
    static const char *const other[] = {"tx", "fcoe", "fccrc", NULL};
    return has_one_of(name, words) && !has_one_of(name, other);
}

/* What a driver says that it counts. The kernel shows 0 for a counter it does not have. */
typedef struct {
    bool     drops;
    bool     checksum_errors;
    uint64_t most_checksum_errors; /* Some drivers count a frame under two names. */
} driver_counts_t;

#if PLATFORM_LINUX
static bool ask_driver(int fd, const char *interface, void *request)
{
    struct ifreq ifr = {.ifr_data = request};
    snprintf(ifr.ifr_name, sizeof(ifr.ifr_name), "%s", interface);
    return ioctl(fd, SIOCETHTOOL, &ifr) == 0;
}

static driver_counts_t look_through(const struct ethtool_gstrings *names,
                                    const struct ethtool_stats    *values)
{
    driver_counts_t counts = {0};
    for (uint32_t i = 0; i < names->len; i++) {
        char name[ETH_GSTRING_LEN + 1] = {0};
        memcpy(name, names->data + (size_t)i * ETH_GSTRING_LEN, ETH_GSTRING_LEN);
        counts.drops = counts.drops || is_receive_drop_counter(name);
        if (is_checksum_error_counter(name)) {
            counts.checksum_errors = true;
            if (values->data[i] > counts.most_checksum_errors) {
                counts.most_checksum_errors = values->data[i];
            }
        }
    }
    return counts;
}

static driver_counts_t ask_for_counts(int fd, const char *interface)
{
    driver_counts_t        counts = {0};
    struct ethtool_drvinfo info   = {.cmd = ETHTOOL_GDRVINFO};
    if (!ask_driver(fd, interface, &info) || info.n_stats == 0) {
        return counts;
    }
    const uint32_t           most   = info.n_stats;
    struct ethtool_gstrings *names  = calloc(1, sizeof(*names) + (size_t)most * ETH_GSTRING_LEN);
    struct ethtool_stats    *values = calloc(1, sizeof(*values) + (size_t)most * sizeof(__u64));
    if (names && values) {
        *names  = (struct ethtool_gstrings){ETHTOOL_GSTRINGS, ETH_SS_STATS, most};
        *values = (struct ethtool_stats){ETHTOOL_GSTATS, most};
        if (ask_driver(fd, interface, names) && ask_driver(fd, interface, values) &&
            names->len <= most && names->len == values->n_stats) {
            counts = look_through(names, values);
        }
    }
    free(names);
    free(values);
    return counts;
}

static driver_counts_t driver_counts(const char *interface)
{
    const int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return (driver_counts_t){0};
    }
    const driver_counts_t counts = ask_for_counts(fd, interface);
    close(fd);
    return counts;
}
#else
static driver_counts_t driver_counts(const char *interface)
{
    (void)interface;
    return (driver_counts_t){0};
}
#endif

static bool exists(const char *sysfs, const char *interface, const char *name)
{
    char path[256];
    snprintf(path, sizeof(path), "%s/%s/%s", sysfs, interface, name);
    return access(path, F_OK) == 0;
}

static bool read_line(const char *sysfs, const char *interface, const char *name, char *line,
                      int size)
{
    char path[256];
    snprintf(path, sizeof(path), "%s/%s/%s", sysfs, interface, name);
    FILE *f = fopen(path, "r");
    if (!f) {
        return false;
    }
    const bool read = fgets(line, size, f) != NULL;
    fclose(f);
    return read;
}

/* In a container, a VLAN or macvlan can stand on a port of the host, which is not listed here. A
 * veth names its other end the same way, but has no type. */
static bool stands_on_a_hidden_port(const char *sysfs, const char *interface)
{
    char own[32];
    char below[32];
    char type[64];
    return read_line(sysfs, interface, "ifindex", own, sizeof(own)) &&
           read_line(sysfs, interface, "iflink", below, sizeof(below)) && strcmp(own, below) != 0 &&
           read_line(sysfs, interface, "uevent", type, sizeof(type)) &&
           strncmp(type, "DEVTYPE=", strlen("DEVTYPE=")) == 0 &&
           strcmp(type, "DEVTYPE=veth\n") != 0;
}

/* The port asked about and those below it, each once however many others stand on it */
#define MAX_PORTS 128
#define NAME_SIZE 16 /* The kernel's own limit */

typedef struct {
    char   names[MAX_PORTS][NAME_SIZE];
    size_t count;
} port_list_t;

/* False if there is no room for the port. */
static bool add_port(port_list_t *list, const char *name)
{
    for (size_t i = 0; i < list->count; i++) {
        if (strcmp(list->names[i], name) == 0) {
            return true;
        }
    }
    if (list->count == MAX_PORTS || strlen(name) >= NAME_SIZE) {
        return false;
    }
    snprintf(list->names[list->count++], NAME_SIZE, "%s", name);
    return true;
}

#define LOWER_PREFIX "lower_"

static int is_lower_port(const struct dirent *entry)
{
    return strncmp(entry->d_name, LOWER_PREFIX, strlen(LOWER_PREFIX)) == 0;
}

/* The ports below a VLAN, a bond or a bridge: what is dropped there never reaches this one.
 * False if one of them cannot be looked at. */
static bool add_lower_ports(port_list_t *list, const char *sysfs, const char *interface)
{
    char path[256];
    snprintf(path, sizeof(path), "%s/%s", sysfs, interface);
    struct dirent **entries = NULL;
    const int       count   = scandir(path, &entries, is_lower_port, NULL);
    bool            added = count > 0 || (count == 0 && !stands_on_a_hidden_port(sysfs, interface));
    for (int i = 0; i < count; i++) {
        added = add_port(list, entries[i]->d_name + strlen(LOWER_PREFIX)) && added;
        free(entries[i]);
    }
    free(entries);
    return added;
}

/* The port asked about, then those below it. False if one of them cannot be looked at. */
static bool list_ports(port_list_t *list, const char *sysfs, const char *interface)
{
    bool all = add_port(list, interface);
    for (size_t n = 0; n < list->count; n++) {
        all = add_lower_ports(list, sysfs, list->names[n]) && all;
    }
    return all;
}

static bool is_card(const char *sysfs, const char *port)
{
    return exists(sysfs, port, "device");
}

port_count_t port_drops(const char *sysfs, const char *interface)
{
    port_list_t  list  = {.count = 0};
    port_count_t drops = {.known = list_ports(&list, sysfs, interface)};
    for (size_t n = 0; n < list.count; n++) {
        const char *port = list.names[n];
        /* Without a card of its own, the kernel itself counts what it drops at a port. */
        drops.known = (!is_card(sysfs, port) || driver_counts(port).drops) && drops.known;
        for (size_t i = 0; i < sizeof(counters) / sizeof(counters[0]); i++) {
            uint64_t value = 0;
            drops.known    = read_counter(sysfs, port, counters[i], &value) && drops.known;
            drops.frames += value;
        }
    }
    return drops;
}

port_count_t checksum_errors(const char *sysfs, const char *interface)
{
    port_list_t  list   = {.count = 0};
    port_count_t errors = {.known = list_ports(&list, sysfs, interface)};
    size_t       cards  = 0;
    for (size_t n = 0; n < list.count; n++) {
        if (is_card(sysfs, list.names[n])) {
            const driver_counts_t counts = driver_counts(list.names[n]);
            errors.known                 = counts.checksum_errors && errors.known;
            errors.frames += counts.most_checksum_errors;
            cards++;
        }
    }
    errors.known = cards > 0 && errors.known;
    return errors;
}
