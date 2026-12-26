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
    bool drops;
    bool checksum_errors;
} driver_counts_t;

/* False if there is no room for it. */
static bool add_checksum_counter(checksum_counts_t *list, const char *port, uint32_t index,
                                 uint64_t frames)
{
    if (list->count == MAX_CHECKSUM_COUNTERS) {
        return false;
    }
    snprintf(list->counters[list->count].port, PORT_NAME_SIZE, "%s", port);
    list->counters[list->count].index  = index;
    list->counters[list->count].frames = frames;
    list->count++;
    return true;
}

#if PLATFORM_LINUX
static bool ask_driver(int fd, const char *interface, void *request)
{
    struct ifreq ifr = {.ifr_data = request};
    snprintf(ifr.ifr_name, sizeof(ifr.ifr_name), "%s", interface);
    return ioctl(fd, SIOCETHTOOL, &ifr) == 0;
}

static driver_counts_t look_through(const char *interface, const struct ethtool_gstrings *names,
                                    const struct ethtool_stats *values, checksum_counts_t *list)
{
    driver_counts_t counts = {0};
    bool            room   = true;
    for (uint32_t i = 0; i < names->len; i++) {
        char name[ETH_GSTRING_LEN + 1] = {0};
        memcpy(name, names->data + (size_t)i * ETH_GSTRING_LEN, ETH_GSTRING_LEN);
        counts.drops = counts.drops || is_receive_drop_counter(name);
        if (list && is_checksum_error_counter(name)) {
            counts.checksum_errors = true;
            room = add_checksum_counter(list, interface, i, values->data[i]) && room;
        }
    }
    counts.checksum_errors = counts.checksum_errors && room;
    return counts;
}

static driver_counts_t ask_for_counts(int fd, const char *interface, checksum_counts_t *list)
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
            counts = look_through(interface, names, values, list);
        }
    }
    free(names);
    free(values);
    return counts;
}

/* Adds the driver's counters of checksum errors to `list`, if there is one. */
static driver_counts_t driver_counts(const char *interface, checksum_counts_t *list)
{
    const int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return (driver_counts_t){0};
    }
    const driver_counts_t counts = ask_for_counts(fd, interface, list);
    close(fd);
    return counts;
}
#else
static driver_counts_t driver_counts(const char *interface, checksum_counts_t *list)
{
    (void)interface;
    (void)list;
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

typedef struct {
    char   names[MAX_PORTS][PORT_NAME_SIZE];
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
    if (list->count == MAX_PORTS || strlen(name) >= PORT_NAME_SIZE) {
        return false;
    }
    snprintf(list->names[list->count++], PORT_NAME_SIZE, "%s", name);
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
    const int       count   = scandir(path, &entries, is_lower_port, alphasort);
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
        drops.known = (!is_card(sysfs, port) || driver_counts(port, NULL).drops) && drops.known;
        for (size_t i = 0; i < sizeof(counters) / sizeof(counters[0]); i++) {
            uint64_t value = 0;
            drops.known    = read_counter(sysfs, port, counters[i], &value) && drops.known;
            drops.frames += value;
        }
    }
    return drops;
}

void read_checksum_counts(const char *sysfs, const char *interface, checksum_counts_t *counts)
{
    port_list_t list  = {.count = 0};
    size_t      cards = 0;
    counts->count     = 0;
    counts->known     = list_ports(&list, sysfs, interface);
    for (size_t n = 0; n < list.count; n++) {
        if (is_card(sysfs, list.names[n])) {
            counts->known = driver_counts(list.names[n], counts).checksum_errors && counts->known;
            cards++;
        }
    }
    counts->known = cards > 0 && counts->known;
}

port_count_t checksum_errors_between(const checksum_counts_t *before,
                                     const checksum_counts_t *after)
{
    const port_count_t not_known = {.known = false};
    if (!before->known || !after->known || before->count != after->count) {
        return not_known;
    }
    port_count_t errors = {.known = true};
    uint64_t     most   = 0; /* Of this card */
    for (uint32_t i = 0; i < after->count; i++) {
        const uint64_t was = before->counters[i].frames;
        const uint64_t is  = after->counters[i].frames;
        if (strcmp(before->counters[i].port, after->counters[i].port) != 0 ||
            before->counters[i].index != after->counters[i].index || is < was) {
            return not_known;
        }
        if (i > 0 && strcmp(after->counters[i].port, after->counters[i - 1].port) != 0) {
            errors.frames += most;
            most = 0;
        }
        most = is - was > most ? is - was : most;
    }
    errors.frames += most;
    return errors;
}
