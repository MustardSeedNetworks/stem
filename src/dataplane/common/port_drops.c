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

static void add_drops(own_drops_t *sum, own_drops_t part)
{
    sum->known = sum->known && part.known;
    sum->frames += part.frames;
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
    char own[32], below[32], type[64];
    return read_line(sysfs, interface, "ifindex", own, sizeof(own)) &&
           read_line(sysfs, interface, "iflink", below, sizeof(below)) && strcmp(own, below) != 0 &&
           read_line(sysfs, interface, "uevent", type, sizeof(type)) &&
           strncmp(type, "DEVTYPE=", strlen("DEVTYPE=")) == 0 &&
           strcmp(type, "DEVTYPE=veth\n") != 0;
}

/* Ports can stand on one another this deep: the kernel's own limit */
#define MAX_LOWER_DEPTH 8

static own_drops_t drops_down_to_the_card(const char *sysfs, const char *interface, int depth);

/* The ports below a VLAN, a bond or a bridge: what is dropped there never reaches this one. */
static void add_lower_ports(const char *sysfs, const char *interface, int depth, own_drops_t *sum)
{
    char path[256];
    snprintf(path, sizeof(path), "%s/%s", sysfs, interface);
    DIR *port = opendir(path);
    if (!port) {
        sum->known = false;
        return;
    }
    static const char prefix[] = "lower_";
    bool              listed   = false;
    for (const struct dirent *entry = readdir(port); entry; entry = readdir(port)) {
        if (strncmp(entry->d_name, prefix, sizeof(prefix) - 1) == 0) {
            listed = true;
            add_drops(sum,
                      drops_down_to_the_card(sysfs, entry->d_name + sizeof(prefix) - 1, depth + 1));
        }
    }
    closedir(port);
    if (!listed && stands_on_a_hidden_port(sysfs, interface)) {
        sum->known = false;
    }
}

static own_drops_t drops_down_to_the_card(const char *sysfs, const char *interface, int depth)
{
    if (depth > MAX_LOWER_DEPTH) {
        return (own_drops_t){.known = false};
    }
    /* Without a card of its own, the kernel itself counts what it drops at a port. */
    own_drops_t drops = {.known =
                             !exists(sysfs, interface, "device") || driver_counts_drops(interface)};
    for (size_t i = 0; i < sizeof(counters) / sizeof(counters[0]); i++) {
        own_drops_t counted = {0};
        counted.known       = read_counter(sysfs, interface, counters[i], &counted.frames);
        add_drops(&drops, counted);
    }
    add_lower_ports(sysfs, interface, depth, &drops);
    return drops;
}

own_drops_t port_drops(const char *sysfs, const char *interface)
{
    return drops_down_to_the_card(sysfs, interface, 0);
}
