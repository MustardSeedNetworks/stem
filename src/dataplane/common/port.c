/*
 * port.c - whether a test's port still has the link that the test began with
 */

#include <errno.h>
#include <inttypes.h>
#include <stdio.h>
#include <string.h>

#include <dirent.h>
#include <net/if.h>
#include <unistd.h>

#include "rfc2544_internal.h"

#define PORT_FILE "/sys/class/net/%s/%s"
/* A VLAN on a bridge over a bond of cards is three deep. */
#define PORTS_BELOW 4

static bool read_number(const char *port, const char *name, const char *format, void *value)
{
    char path[256];
    snprintf(path, sizeof(path), PORT_FILE, port, name);
    FILE *file = fopen(path, "r");
    if (!file) {
        return false;
    }
    const bool found = fscanf(file, format, value) == 1;
    fclose(file);
    return found;
}

/* Only cards count: the virtual ports of a bridge come and go with containers and virtual
 * machines, and have no part in the way to the device. */
static int64_t changes_below(const char *port, int depth)
{
    static const char LOWER[] = "lower_";

    char path[256];
    snprintf(path, sizeof(path), PORT_FILE, port, "");
    DIR *directory = depth > 0 ? opendir(path) : NULL;
    if (!directory) {
        return 0;
    }
    int64_t              total = 0;
    const struct dirent *entry;
    while ((entry = readdir(directory)) != NULL) {
        if (strncmp(entry->d_name, LOWER, sizeof(LOWER) - 1) != 0) {
            continue;
        }
        const char *below   = entry->d_name + sizeof(LOWER) - 1;
        int64_t     changes = 0;
        snprintf(path, sizeof(path), PORT_FILE, below, "device");
        if (access(path, F_OK) == 0 &&
            read_number(below, "carrier_changes", "%" SCNd64, &changes)) {
            total += changes;
        }
        total += changes_below(below, depth - 1);
    }
    closedir(directory);
    return total;
}

int64_t rfc2544_link_changes(const char *port)
{
    int64_t changes;
    if (!read_number(port, "carrier_changes", "%" SCNd64, &changes)) {
        return -1;
    }
    return changes + changes_below(port, PORTS_BELOW);
}

port_state_t rfc2544_port_state(unsigned if_index, const char *port, int64_t link_changes)
{
    char name[IF_NAMESIZE];
    if (if_index != 0 && !if_indextoname(if_index, name) && errno == ENXIO) {
        return PORT_GONE;
    }
    unsigned flags;
    if (read_number(port, "flags", "%x", &flags) && !(flags & IFF_UP)) {
        return PORT_OFF;
    }
    if (link_changes >= 0 && rfc2544_link_changes(port) != link_changes) {
        return PORT_LINK_LOST;
    }
    return PORT_READY;
}
