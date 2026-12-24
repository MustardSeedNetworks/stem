// SPDX-License-Identifier: BUSL-1.1

/*
 * Takes every frame on the wire while a socket is open: many cards otherwise drop
 * the frames of a VLAN that has no interface on this computer, before AF_PACKET or
 * XDP sees them. The membership is the socket's, so the kernel ends it when the
 * socket closes, even after a crash, and no other program's is touched. The socket
 * itself receives nothing until it is bound (protocol 0).
 */

#ifndef STEM_PROMISCUOUS_H
#define STEM_PROMISCUOUS_H

#include <errno.h>

#include <linux/if_packet.h>
#include <sys/socket.h>

#include <unistd.h>

/* The socket to close at the end, or -1 with errno set. */
static inline int stem_open_promiscuous(int ifindex)
{
    int                fd         = socket(AF_PACKET, SOCK_RAW | SOCK_CLOEXEC, 0);
    struct packet_mreq membership = {.mr_ifindex = ifindex, .mr_type = PACKET_MR_PROMISC};
    if (fd >= 0 &&
        setsockopt(fd, SOL_PACKET, PACKET_ADD_MEMBERSHIP, &membership, sizeof(membership)) != 0) {
        const int refused = errno;
        close(fd);
        errno = refused;
        return -1;
    }
    return fd;
}

#endif /* STEM_PROMISCUOUS_H */
