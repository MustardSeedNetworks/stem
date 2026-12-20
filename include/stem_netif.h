/*
 * Interface facts the reflector and the test master both read at start.
 *
 * Header-only, like the other stem_*.h headers both dataplanes share: the
 * test master's C tests link the dataplane without the reflector's sources.
 */

#ifndef STEM_NETIF_H
#define STEM_NETIF_H

#ifdef __linux__

#include <errno.h>
#include <string.h>

#include <sys/ioctl.h>
#include <sys/socket.h>

#include <net/if.h>
#include <unistd.h>

/*
 * The interface MTU, which sizes the receive buffers: a frame larger than its
 * buffer is truncated or dropped, never measured or reflected (D-STEM-106).
 * Returns the negated errno on failure.
 */
static inline int stem_interface_mtu(const char *ifname)
{
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return -errno;
    }
    struct ifreq ifr = {0};
    memcpy(ifr.ifr_name, ifname, strnlen(ifname, sizeof(ifr.ifr_name) - 1));
    int rc = ioctl(fd, SIOCGIFMTU, &ifr) < 0 ? -errno : ifr.ifr_mtu;
    close(fd);
    return rc;
}

#endif /* __linux__ */

#endif /* STEM_NETIF_H */
