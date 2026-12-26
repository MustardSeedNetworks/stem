/*
 * port.c - whether a test's port still has the link that the test began with
 */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <net/if.h>
#include <unistd.h>

#include "rfc2544_internal.h"

#define PORT_DIRECTORY "/sys/class/net/%.*s/"
#define NAME_LENGTH    (IF_NAMESIZE - 1)

static bool read_number(const char *port, const char *name, uint64_t *value)
{
    char path[256];
    snprintf(path, sizeof(path), PORT_DIRECTORY "%s", NAME_LENGTH, port, name);
    FILE *file = fopen(path, "r");
    if (!file) {
        return false;
    }
    char       line[32];
    const bool found = fgets(line, sizeof(line), file) != NULL;
    fclose(file);
    if (!found) {
        return false;
    }
    char *end;
    errno = 0;

    const uint64_t number = strtoull(line, &end, 0); /* The flags are hexadecimal */
    if (errno != 0 || end == line || *end != '\n') {
        return false;
    }
    *value = number;
    return true;
}

static void add_link(const char *port, link_counts_t *counts)
{
    uint64_t changes;
    if (counts->count < WATCHED_LINKS && read_number(port, "carrier_changes", &changes)) {
        snprintf(counts->link[counts->count].name, IF_NAMESIZE, "%s", port);
        counts->link[counts->count++].changes = changes;
    }
}

/* Only cards count: the virtual ports of a bridge come and go with containers and virtual
 * machines, and have no part in the way to the device. */
void rfc2544_count_links(const char *port, link_counts_t *counts)
{
    memset(counts, 0, sizeof(*counts));
    add_link(port, counts);

    struct if_nameindex *all = if_nameindex();
    if (!all) {
        return;
    }
    /* The port, and what is found below it: a VLAN on a bridge over a bond, say. The oldest
     * ports come first, so those of containers are the ones that may not fit. */
    char     found[WATCHED_LINKS][IF_NAMESIZE];
    uint32_t ports = 1;
    snprintf(found[0], IF_NAMESIZE, "%s", port);
    for (uint32_t i = 0; i < ports; i++) {
        for (const struct if_nameindex *below = all; below->if_name; below++) {
            char path[256];
            snprintf(path, sizeof(path), PORT_DIRECTORY "lower_%s", NAME_LENGTH, found[i],
                     below->if_name);
            if (access(path, F_OK) != 0) {
                continue;
            }
            snprintf(path, sizeof(path), PORT_DIRECTORY "device", NAME_LENGTH, below->if_name);
            if (access(path, F_OK) == 0) {
                add_link(below->if_name, counts);
            }
            if (ports < WATCHED_LINKS) {
                snprintf(found[ports++], IF_NAMESIZE, "%s", below->if_name);
            }
        }
    }
    if_freenameindex(all);
}

/* Whether the link has changed since then, or its card is no longer there. */
static bool link_changed(const link_counts_t *now, const char *name, uint64_t then)
{
    for (uint32_t i = 0; i < now->count; i++) {
        if (strcmp(now->link[i].name, name) == 0) {
            return now->link[i].changes != then;
        }
    }
    return true;
}

port_state_t rfc2544_port_state(unsigned if_index, const char *port, const link_counts_t *then,
                                char changed[IF_NAMESIZE])
{
    changed[0] = '\0';
    char name[IF_NAMESIZE];
    if (if_index != 0 && !if_indextoname(if_index, name) && errno == ENXIO) {
        return PORT_GONE;
    }
    uint64_t flags;
    if (read_number(port, "flags", &flags) && !(flags & IFF_UP)) {
        return PORT_OFF;
    }
    link_counts_t now;
    rfc2544_count_links(port, &now);
    /* From the lowest up: the link of a VLAN or a bridge only follows its card's. */
    for (uint32_t i = then->count; i-- > 0;) {
        if (link_changed(&now, then->link[i].name, then->link[i].changes)) {
            memcpy(changed, then->link[i].name, IF_NAMESIZE);
            return PORT_LINK_LOST;
        }
    }
    return PORT_READY;
}
