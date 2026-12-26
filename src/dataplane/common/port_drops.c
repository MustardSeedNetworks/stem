/*
 * port_drops.c - the frames that a port of this computer dropped itself (stem_integrity.h)
 */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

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

/* A virtual port has no card behind it: the kernel itself counts what it drops there. */
static bool has_card(const char *sysfs, const char *interface)
{
    char path[256];
    snprintf(path, sizeof(path), "%s/%s/device", sysfs, interface);
    return access(path, F_OK) == 0;
}

own_drops_t port_drops(const char *sysfs, const char *interface)
{
    own_drops_t drops = {.known = !has_card(sysfs, interface) || driver_counts_drops(interface)};
    for (size_t i = 0; i < sizeof(counters) / sizeof(counters[0]); i++) {
        uint64_t value = 0;
        drops.known    = read_counter(sysfs, interface, counters[i], &value) && drops.known;
        drops.frames += value;
    }
    return drops;
}
