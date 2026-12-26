/*
 * port_drops.c - the frames that a port of this computer dropped itself (stem_integrity.h)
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

bool is_receive_drop_counter(const char *name)
{
    static const char *const words[]  = {"miss", "drop", "discard", "no_buf", "out_of_buf", "fifo"};
    static const char *const others[] = {"tx", "xdp"};
    for (size_t i = 0; i < sizeof(others) / sizeof(others[0]); i++) {
        if (strcasestr(name, others[i])) {
            return false;
        }
    }
    for (size_t i = 0; i < sizeof(words) / sizeof(words[0]); i++) {
        if (strcasestr(name, words[i])) {
            return true;
        }
    }
    return false;
}

#if PLATFORM_LINUX
static bool names_a_drop_counter(const struct ethtool_gstrings *names)
{
    for (uint32_t i = 0; i < names->len; i++) {
        char name[ETH_GSTRING_LEN + 1] = {0};
        memcpy(name, names->data + (size_t)i * ETH_GSTRING_LEN, ETH_GSTRING_LEN);
        if (is_receive_drop_counter(name)) {
            return true;
        }
    }
    return false;
}

static bool ask_driver(int fd, const char *interface, void *request)
{
    struct ifreq ifr = {.ifr_data = request};
    snprintf(ifr.ifr_name, sizeof(ifr.ifr_name), "%s", interface);
    return ioctl(fd, SIOCETHTOOL, &ifr) == 0;
}

/* The kernel shows 0 for a counter that the driver doesn't have. */
static bool driver_counts_drops(const char *interface)
{
    const int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return false;
    }
    struct ethtool_drvinfo info   = {.cmd = ETHTOOL_GDRVINFO};
    bool                   counts = false;
    if (ask_driver(fd, interface, &info) && info.n_stats > 0) {
        struct ethtool_gstrings *names =
            calloc(1, sizeof(*names) + (size_t)info.n_stats * ETH_GSTRING_LEN);
        if (names) {
            names->cmd        = ETHTOOL_GSTRINGS;
            names->string_set = ETH_SS_STATS;
            names->len        = info.n_stats;
            counts            = ask_driver(fd, interface, names) && names->len <= info.n_stats &&
                     names_a_drop_counter(names);
            free(names);
        }
    }
    close(fd);
    return counts;
}
#else
static bool driver_counts_drops(const char *interface)
{
    (void)interface;
    return false;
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

own_drops_t port_drops(const char *sysfs, const char *interface)
{
    port_list_t list  = {.count = 0};
    own_drops_t drops = {.known = add_port(&list, interface)};
    for (size_t n = 0; n < list.count; n++) {
        const char *port = list.names[n];
        /* Without a card of its own, the kernel itself counts what it drops at a port. */
        drops.known = (!exists(sysfs, port, "device") || driver_counts_drops(port)) && drops.known;
        for (size_t i = 0; i < sizeof(counters) / sizeof(counters[0]); i++) {
            uint64_t value = 0;
            drops.known    = read_counter(sysfs, port, counters[i], &value) && drops.known;
            drops.frames += value;
        }
        drops.known = add_lower_ports(&list, sysfs, port) && drops.known;
    }
    return drops;
}
