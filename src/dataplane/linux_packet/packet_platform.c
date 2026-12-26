/*
 * packet_platform.c - AF_PACKET platform implementation
 *
 * Fallback Linux implementation using AF_PACKET raw sockets.
 * Lower performance than AF_XDP but works on all Linux kernels.
 */

#include "platform_config.h"
#include "rfc2544.h"
#include "rfc2544_internal.h"

#if PLATFORM_LINUX

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>
#include <linux/if_ether.h>
#include <linux/if_packet.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/socket.h>

#include <fcntl.h>
#include <net/if.h>
#include <unistd.h>

#include "stem_errno.h"
#include "stem_netif.h"

/* worker_ctx_t and rfc2544_ctx_t are defined in rfc2544_internal.h */

#define TX_REMEMBERED 4096U
/* The kernel rounds what it counts for a frame up to its own buffer sizes. */
#define CHARGE_STEP  64U
#define CHARGES      (65536U / CHARGE_STEP)
#define CHARGE_LOOKS 8
/* A driver that lets go of a frame at once never shows one. Looking costs two calls a frame. */
#define CHARGE_TRIES 64

/* Platform context */
typedef struct {
    int                sock_fd;   /* Raw socket file descriptor */
    int                if_index;  /* Interface index */
    uint8_t            if_mac[6]; /* Interface MAC address */
    struct sockaddr_ll addr;      /* Socket address */

    /* Packet buffers */
    uint8_t *rx_buffer;
    uint8_t *tx_buffer;
    size_t   buffer_size;

    /* What the socket still holds of the frames sent, to know what waits at the card */
    uint16_t tx_lens[TX_REMEMBERED]; /* The last ones, in a ring */
    uint32_t tx_count;
    uint32_t charge[CHARGES];        /* By length / CHARGE_STEP: what the kernel counts for one */
    uint8_t  charge_looks[CHARGES];
    uint8_t  charge_tries[CHARGES];

    /* TPACKET v3 ring (if available) */
    void  *rx_ring;
    void  *tx_ring;
    size_t ring_size;
} platform_ctx_t;

#define BUFFER_SIZE 65536

/* ============================================================================
 * Platform Operations
 * ============================================================================ */

static int packet_init(rfc2544_ctx_t *ctx, worker_ctx_t *wctx)
{
    platform_ctx_t *pctx = calloc(1, sizeof(platform_ctx_t));
    if (!pctx) {
        return -ENOMEM;
    }

    /* Get interface index */
    pctx->if_index = if_nametoindex(ctx->config.interface);
    if (pctx->if_index == 0) {
        fprintf(stderr, "Failed to get interface index for %s\n", ctx->config.interface);
        free(pctx);
        return -ENODEV;
    }

    /* Create raw socket */
    pctx->sock_fd = socket(AF_PACKET, SOCK_RAW, htons(ETH_P_ALL));
    if (pctx->sock_fd < 0) {
        perror("socket");
        free(pctx);
        return -errno;
    }

    /* Bind to interface */
    memset(&pctx->addr, 0, sizeof(pctx->addr));
    pctx->addr.sll_family   = AF_PACKET;
    pctx->addr.sll_protocol = htons(ETH_P_ALL);
    pctx->addr.sll_ifindex  = pctx->if_index;

    if (bind(pctx->sock_fd, (struct sockaddr *)&pctx->addr, sizeof(pctx->addr)) < 0) {
        perror("bind");
        close(pctx->sock_fd);
        free(pctx);
        return -errno;
    }

    /* The reflector returns a burst of up to TX_BURST_MAX frames while the
     * trial builds the next, and the default receive buffer holds about a
     * dozen jumbo frames: the kernel dropped the rest and the trial counted
     * them as loss (D-STEM-116). The buffer holds four bursts of MTU-sized
     * frames, each charged at up to twice its size by the kernel. Forcing it
     * past net.core.rmem_max takes CAP_NET_ADMIN, which the service has. */
    int mtu = stem_interface_mtu(ctx->config.interface);
    if (mtu < ETH_DATA_LEN) {
        mtu = ETH_DATA_LEN;
    }
    int rcvbuf = (int)(4 * TX_BURST_MAX * 2 * ((uint32_t)mtu + ETH_HLEN));
    if (setsockopt(pctx->sock_fd, SOL_SOCKET, SO_RCVBUFFORCE, &rcvbuf, sizeof(rcvbuf)) < 0 &&
        setsockopt(pctx->sock_fd, SOL_SOCKET, SO_RCVBUF, &rcvbuf, sizeof(rcvbuf)) < 0) {
        fprintf(stderr, "[packet] Failed to size the receive buffer: %s\n", stem_strerror(errno));
    }

    /* Without the tags a test on a VLAN cannot tell whether they came back. */
    const int on = 1;
    if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_AUXDATA, &on, sizeof(on)) < 0) {
        const int err = errno;
        fprintf(stderr, "[packet] Failed to ask for VLAN tags: %s\n", stem_strerror(err));
        close(pctx->sock_fd);
        free(pctx);
        return -err;
    }

    /* Get interface MAC address */
    struct ifreq ifr;
    memset(&ifr, 0, sizeof(ifr));
    memcpy(ifr.ifr_name, ctx->config.interface,
           strnlen(ctx->config.interface, sizeof(ifr.ifr_name) - 1));
    if (ioctl(pctx->sock_fd, SIOCGIFHWADDR, &ifr) < 0) {
        perror("ioctl SIOCGIFHWADDR");
        close(pctx->sock_fd);
        free(pctx);
        return -errno;
    }
    memcpy(pctx->if_mac, ifr.ifr_hwaddr.sa_data, 6);

    /* Set promiscuous mode */
    struct packet_mreq mr;
    memset(&mr, 0, sizeof(mr));
    mr.mr_ifindex = pctx->if_index;
    mr.mr_type    = PACKET_MR_PROMISC;
    if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_ADD_MEMBERSHIP, &mr, sizeof(mr)) < 0) {
        perror("setsockopt PACKET_ADD_MEMBERSHIP");
        /* Continue anyway - might work without promisc */
    }

    /* Allocate buffers */
    pctx->buffer_size = BUFFER_SIZE;
    pctx->rx_buffer   = malloc(pctx->buffer_size);
    pctx->tx_buffer   = malloc(pctx->buffer_size);
    if (!pctx->rx_buffer || !pctx->tx_buffer) {
        free(pctx->rx_buffer);
        free(pctx->tx_buffer);
        close(pctx->sock_fd);
        free(pctx);
        return -ENOMEM;
    }

    /* Store context */
    memcpy(ctx->local_mac, pctx->if_mac, 6);
    wctx->pctx = pctx;

    fprintf(stderr, "[packet] Initialized on %s (ifindex=%d, MAC=%02x:%02x:%02x:%02x:%02x:%02x)\n",
            ctx->config.interface, pctx->if_index, pctx->if_mac[0], pctx->if_mac[1],
            pctx->if_mac[2], pctx->if_mac[3], pctx->if_mac[4], pctx->if_mac[5]);

    return 0;
}

static void packet_cleanup(worker_ctx_t *wctx)
{
    if (!wctx || !wctx->pctx) {
        return;
    }

    platform_ctx_t *pctx = wctx->pctx;

    if (pctx->sock_fd >= 0) {
        close(pctx->sock_fd);
    }

    free(pctx->rx_buffer);
    free(pctx->tx_buffer);
    free(pctx);
    wctx->pctx = NULL;
}

int packet_cut_off(const worker_ctx_t *wctx, int instead)
{
    const platform_ctx_t *pctx = wctx->pctx;
    if (!pctx) {
        return -EBADF;
    }
    return dup3(instead, pctx->sock_fd, O_CLOEXEC) < 0 ? -errno : 0;
}

/* Frames the kernel dropped for want of receive buffer since the last call:
 * PACKET_STATISTICS resets on every read. */
static uint64_t packet_take_kernel_drops(worker_ctx_t *wctx)
{
    platform_ctx_t      *pctx = wctx->pctx;
    struct tpacket_stats st   = {0};
    socklen_t            len  = sizeof(st);
    if (getsockopt(pctx->sock_fd, SOL_PACKET, PACKET_STATISTICS, &st, &len) < 0) {
        return KERNEL_DROPS_UNKNOWN;
    }
    return st.tp_drops;
}

/* What the kernel counts for the frames of this socket that the card still has */
static uint32_t bytes_held(const platform_ctx_t *pctx)
{
    int held = 0;
    return ioctl(pctx->sock_fd, SIOCOUTQ, &held) == 0 && held > 0 ? (uint32_t)held : 0;
}

/* The wire bytes of the newest frames that make up what the socket holds: the card sends
 * the oldest first. */
static uint64_t packet_tx_waiting(worker_ctx_t *wctx)
{
    platform_ctx_t *pctx   = wctx->pctx;
    const uint32_t  held   = bytes_held(pctx);
    const uint32_t  known  = pctx->tx_count < TX_REMEMBERED ? pctx->tx_count : TX_REMEMBERED;
    uint64_t        wire   = 0;
    uint32_t        summed = 0;
    for (uint32_t i = 1; i <= known && summed < held; i++) {
        const uint32_t len    = pctx->tx_lens[(pctx->tx_count - i) % TX_REMEMBERED];
        const uint32_t charge = pctx->charge[len / CHARGE_STEP];
        if (charge == 0) {
            /* The card does hold frames, so it is worth looking again. */
            pctx->charge_tries[len / CHARGE_STEP] = 0;
            return 0;
        }
        summed += charge;
        wire += len + WIRE_OVERHEAD;
    }
    return wire;
}

static int packet_send_batch(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    if (!wctx || !wctx->pctx || !pkts || count <= 0) {
        return -EINVAL;
    }

    platform_ctx_t *pctx = wctx->pctx;
    int             sent = 0;

    /* The caller learns only how many were sent, so the batch stops at the
     * first refusal and what was sent is always its first frames. */
    for (int i = 0; i < count; i++) {
        const uint32_t size = pkts[i].len / CHARGE_STEP % CHARGES;
        const bool     look =
            pctx->charge_looks[size] < CHARGE_LOOKS && pctx->charge_tries[size] < CHARGE_TRIES;
        const uint32_t held = look ? bytes_held(pctx) : 0;
        ssize_t        ret  = sendto(pctx->sock_fd, pkts[i].data, pkts[i].len, 0,
                                     (struct sockaddr *)&pctx->addr, sizeof(pctx->addr));
        if (ret < 0) {
            wctx->tx_errors++;
            break;
        }
        const uint32_t now_held = look ? bytes_held(pctx) : 0;
        pctx->charge_tries[size] += look;
        if (now_held > held) {
            /* Frames that left meanwhile only make it less. */
            pctx->charge_looks[size]++;
            if (now_held - held > pctx->charge[size]) {
                pctx->charge[size] = now_held - held;
            }
        }
        pctx->tx_lens[pctx->tx_count++ % TX_REMEMBERED] = (uint16_t)pkts[i].len;
        sent++;
        wctx->tx_packets++;
        wctx->tx_bytes += pkts[i].len;
    }

    return sent;
}

/* One frame into rx_buffer: its length, or -1. The kernel takes the outer VLAN tag out
 * of every frame it receives, whether or not the card did, and hands it over beside the
 * frame. */
static ssize_t receive_frame(const platform_ctx_t *pctx, struct sockaddr_ll *from, vlan_tag_t *tag)
{
    alignas(struct cmsghdr) uint8_t control[CMSG_SPACE(sizeof(struct tpacket_auxdata))];

    struct iovec  iov = {.iov_base = pctx->rx_buffer, .iov_len = pctx->buffer_size};
    struct msghdr msg = {.msg_name       = from,
                         .msg_namelen    = sizeof(*from),
                         .msg_iov        = &iov,
                         .msg_iovlen     = 1,
                         .msg_control    = control,
                         .msg_controllen = sizeof(control)};
    const ssize_t len = recvmsg(pctx->sock_fd, &msg, MSG_DONTWAIT);
    if (len < 0) {
        return len;
    }
    for (struct cmsghdr *c = CMSG_FIRSTHDR(&msg); c; c = CMSG_NXTHDR(&msg, c)) {
        if (c->cmsg_level == SOL_PACKET && c->cmsg_type == PACKET_AUXDATA) {
            struct tpacket_auxdata aux;
            memcpy(&aux, CMSG_DATA(c), sizeof(aux));
            if ((aux.tp_status & TP_STATUS_VLAN_VALID) != 0) {
                *tag = vlan_tag((aux.tp_status & TP_STATUS_VLAN_TPID_VALID) != 0 ? aux.tp_vlan_tpid
                                                                                 : ETH_P_8021Q,
                                aux.tp_vlan_tci);
            }
        }
    }
    return len;
}

static int packet_recv_batch(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    if (!wctx || !wctx->pctx || !pkts || max_count <= 0) {
        return -EINVAL;
    }

    const platform_ctx_t *pctx     = wctx->pctx;
    int                   received = 0;

    for (int i = 0; i < max_count; i++) {
        /* Callers poll after every transmitted frame, so an empty queue must
         * return at once: a timed wait here is rounded up to a whole jiffy and
         * held the generator to ~100 pps (#1239). */
        struct sockaddr_ll from = {0};
        vlan_tag_t         tag  = 0;
        ssize_t            ret  = receive_frame(pctx, &from, &tag);

        if (ret < 0) {
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                break; /* No more packets */
            }
            wctx->rx_errors++;
            continue;
        }

        /* Skip empty and outgoing packets */
        if (ret == 0 || from.sll_pkttype == PACKET_OUTGOING) {
            continue;
        }

        /* The generator stamps each frame from CLOCK_MONOTONIC, and latency is
         * the difference, so the receive time is read from that clock too. A
         * socket timestamp comes from the NIC's or the wall clock (D-STEM-131). */
        struct timespec ts;
        clock_gettime(CLOCK_MONOTONIC, &ts);
        uint64_t timestamp = (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;

        /* Fill packet structure */
        pkts[received].data = malloc(ret);
        if (pkts[received].data) {
            memcpy(pkts[received].data, pctx->rx_buffer, ret);
            pkts[received].len       = ret;
            pkts[received].timestamp = timestamp;
            pkts[received].vlan_tag  = tag;
            received++;
            wctx->rx_packets++;
            wctx->rx_bytes += ret;
        }
    }

    return received;
}

static void packet_release_batch(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count; i++) {
        free(pkts[i].data);
        pkts[i].data = NULL;
    }
}

static uint64_t packet_get_tx_timestamp(worker_ctx_t *wctx, packet_t *pkt)
{
    (void)wctx;
    return pkt->timestamp;
}

static uint64_t packet_get_rx_timestamp(worker_ctx_t *wctx, packet_t *pkt)
{
    (void)wctx;
    return pkt->timestamp;
}

/* Platform ops structure */
static const struct {
    const char *name;
    int (*init)(rfc2544_ctx_t *ctx, worker_ctx_t *wctx);
    void (*cleanup)(worker_ctx_t *wctx);
    int (*send_batch)(worker_ctx_t *wctx, packet_t *pkts, int count);
    int (*recv_batch)(worker_ctx_t *wctx, packet_t *pkts, int max_count);
    void (*release_batch)(worker_ctx_t *wctx, packet_t *pkts, int count);
    uint64_t (*get_tx_timestamp)(worker_ctx_t *wctx, packet_t *pkt);
    uint64_t (*get_rx_timestamp)(worker_ctx_t *wctx, packet_t *pkt);
    uint64_t (*take_kernel_drops)(worker_ctx_t *wctx);
    uint64_t (*tx_waiting)(worker_ctx_t *wctx);
} packet_ops = {
    .name              = "AF_PACKET",
    .init              = packet_init,
    .cleanup           = packet_cleanup,
    .send_batch        = packet_send_batch,
    .recv_batch        = packet_recv_batch,
    .release_batch     = packet_release_batch,
    .get_tx_timestamp  = packet_get_tx_timestamp,
    .get_rx_timestamp  = packet_get_rx_timestamp,
    .take_kernel_drops = packet_take_kernel_drops,
    .tx_waiting        = packet_tx_waiting,
};

const void *get_dataplane_packet_platform_ops(void)
{
    return &packet_ops;
}

#endif /* PLATFORM_LINUX */
