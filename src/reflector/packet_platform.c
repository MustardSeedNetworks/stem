/*
 * packet_platform.c - Maximum Performance Linux AF_PACKET implementation
 *
 * Copyright (c) 2025 Kris Armstrong
 *
 * HIGHLY OPTIMIZED AF_PACKET fallback for NICs without AF_XDP support.
 * Implements every possible optimization:
 * - PACKET_MMAP (zero-copy ring buffers)
 * - PACKET_FANOUT (multi-queue distribution)
 * - PACKET_QDISC_BYPASS (bypass qdisc layer)
 * - TPACKET_V2 (frame-level ring buffers)
 *
 * Expected performance: 100-200 Mbps (vs 50-100 Mbps without optimizations)
 * Still far below AF_XDP (10 Gbps), but maximum possible for AF_PACKET.
 */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <arpa/inet.h>
#include <linux/filter.h>
#include <linux/if_ether.h>
#include <linux/if_packet.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/socket.h>

#include <fcntl.h>
#include <net/if.h>
#include <poll.h>
#include <unistd.h>

#include "reflector.h"
#include "stem_errno.h"

/* Ring geometry. A standard-MTU link gets 4096 frames of 2048 bytes in 32
 * blocks of 256 KiB. A larger MTU gets larger frames in the same 8 MiB, so the
 * ring holds the same time at line rate: a jumbo frame takes six times as long
 * on the wire as a standard one. */
#define PACKET_FRAME_SIZE   2048
#define PACKET_BLOCK_SIZE   (256 * 1024)
#define PACKET_BLOCK_NR     32
#define PACKET_IDLE_WAIT_MS 100

/* Platform-specific context for optimized AF_PACKET */
struct platform_ctx {
    int      sock_fd;      /* AF_PACKET socket */
    int      udp_guard_fd; /* Prevent the kernel from rejecting reflected UDP probes. */
    uint16_t udp_guard_port;
    bool     udp_guard_configured;

    /* RX ring buffer (PACKET_MMAP) */
    void        *rx_ring;
    size_t       rx_ring_size;
    unsigned int rx_frame_num;
    unsigned int rx_frame_idx;

    /* Ring geometry: frames do not cross a block boundary. */
    uint32_t frame_size;
    uint32_t frames_per_block;

    /* Frames larger than a ring frame, which arrive truncated. */
    uint64_t truncated;
};

void packet_platform_cleanup(worker_ctx_t *wctx);
void packet_platform_release_batch(worker_ctx_t *wctx, const packet_t *pkts, int num_pkts);

static int open_udp_guard(const char *ifname, uint16_t port)
{
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return -1;
    }
    const struct sock_filter code[] = {BPF_STMT(BPF_RET | BPF_K, 0)};
    const struct sock_fprog  filter = {.len = 1, .filter = (struct sock_filter *)code};
    struct sockaddr_in       addr   = {
                .sin_family      = AF_INET,
                .sin_port        = htons(port),
                .sin_addr.s_addr = htonl(INADDR_ANY),
    };
    if (setsockopt(fd, SOL_SOCKET, SO_BINDTODEVICE, ifname, strlen(ifname) + 1) < 0 ||
        setsockopt(fd, SOL_SOCKET, SO_ATTACH_FILTER, &filter, sizeof(filter)) < 0 ||
        bind(fd, (struct sockaddr *)&addr, sizeof(addr)) < 0) {
        int saved_errno = errno;
        close(fd);
        errno = saved_errno;
        return -1;
    }
    return fd;
}

static int ignore_outgoing_packets(int fd)
{
    int enabled = 1;
    return setsockopt(fd, SOL_PACKET, PACKET_IGNORE_OUTGOING, &enabled, sizeof(enabled));
}

/* Keep frames to another host, which a promiscuous port receives, out of the ring. */
static int ignore_other_hosts(int fd)
{
    const struct sock_filter code[] = {
        BPF_STMT(BPF_LD | BPF_B | BPF_ABS, (uint32_t)(SKF_AD_OFF + SKF_AD_PKTTYPE)),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, PACKET_OTHERHOST, 0, 1),
        BPF_STMT(BPF_RET | BPF_K, 0),
        BPF_STMT(BPF_RET | BPF_K, UINT32_MAX),
    };
    const struct sock_fprog filter = {.len    = sizeof(code) / sizeof(code[0]),
                                      .filter = (struct sock_filter *)code};
    return setsockopt(fd, SOL_SOCKET, SO_ATTACH_FILTER, &filter, sizeof(filter));
}

int packet_platform_set_guard_port(worker_ctx_t *wctx, uint16_t port)
{
    struct platform_ctx *pctx = wctx->pctx;
    if (pctx->udp_guard_configured && pctx->udp_guard_port == port) {
        return 0;
    }

    int fd = port == 0 ? -1 : open_udp_guard(wctx->config->ifname, port);
    if (port != 0 && fd < 0 && errno != EADDRINUSE) {
        int err = errno;
        reflector_log(LOG_ERROR, "Failed to bind filtered UDP guard port %u: %s", port,
                      stem_strerror(err));
        return -err;
    }
    if (port != 0 && fd < 0) {
        reflector_log(LOG_INFO, "UDP port %u is already claimed; no guard socket needed", port);
    }
    if (pctx->udp_guard_fd >= 0) {
        close(pctx->udp_guard_fd);
    }
    pctx->udp_guard_fd         = fd;
    pctx->udp_guard_port       = port;
    pctx->udp_guard_configured = true;
    return 0;
}

/*
 * Set up a TPACKET_V2 RX ring. Returns 0 on success, -1 on failure.
 *
 * V2 publishes each frame to userspace as it lands. TPACKET_V3 is not used:
 * it publishes a block only when the block fills or its retire timer fires
 * (at least 1 ms, one jiffy on a coarser kernel), so at test rates every
 * reflected frame waited for that timer and the delay a test master measured
 * through this reflector carried it (#1681).
 */
static int setup_rx_ring(struct platform_ctx *pctx, int mtu)
{
    int version = TPACKET_V2;
    if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_VERSION, &version, sizeof(version)) < 0) {
        return -1;
    }

    /* tpacket_rcv puts the network header at
     * TPACKET_ALIGN(TPACKET2_HDRLEN + max(MAC header, 16)), and the frame must
     * hold it plus the whole packet, or the kernel truncates the copy. The MAC
     * header allows two VLAN tags in band. */
    uint32_t need = TPACKET_ALIGN(TPACKET2_HDRLEN + ETH_HLEN + 2 * VLAN_HDR_LEN) +
                    (uint32_t)(mtu > 0 ? mtu : ETH_DATA_LEN);
    uint32_t frame_size = TPACKET_ALIGN(need);
    if (frame_size < PACKET_FRAME_SIZE) {
        frame_size = PACKET_FRAME_SIZE;
    }
    /* The largest Linux MTU (loopback's 65536) still fits three frames a block. */
    uint32_t frames_per_block = PACKET_BLOCK_SIZE / frame_size;

    struct tpacket_req req = {
        .tp_block_size = PACKET_BLOCK_SIZE,
        .tp_frame_size = frame_size,
        .tp_block_nr   = PACKET_BLOCK_NR,
        .tp_frame_nr   = frames_per_block * PACKET_BLOCK_NR,
    };
    if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_RX_RING, &req, sizeof(req)) < 0) {
        return -1;
    }

    pctx->frame_size       = frame_size;
    pctx->frames_per_block = frames_per_block;
    pctx->rx_ring_size     = (size_t)req.tp_block_size * req.tp_block_nr;
    pctx->rx_frame_num     = req.tp_frame_nr;
    return 0;
}

/*
 * Receive buffer for non-ring mode. It holds a 9216-byte jumbo frame, the
 * largest MTU common NICs take.
 */
static __thread uint8_t simple_rx_buf[16384];

/* The kernel leaves this much of the ring frame unused before the packet: true for
 * TPACKET_V2 without PACKET_RESERVE, which moves the packet. */
static_assert(TPACKET_ALIGN(TPACKET2_HDRLEN + 16) - ETH_HLEN >= TPACKET2_HDRLEN + VLAN_HDR_LEN,
              "a VLAN tag must fit between the ring header and the packet");

/* The kernel takes the outer VLAN tag out of every frame it receives, whether or
 * not the card did, and hands it over beside the frame. Put it back, so that the
 * answer carries it: the VLAN_HDR_LEN bytes before the packet must be free. */
static void restore_vlan_tag(packet_t *pkt, uint32_t status, uint16_t tci, uint16_t tpid)
{
    if ((status & TP_STATUS_VLAN_VALID) == 0) {
        return;
    }
    const uint16_t tag[2] = {htons((status & TP_STATUS_VLAN_TPID_VALID) != 0 ? tpid : ETH_P_8021Q),
                             htons(tci)};
    pkt->data -= VLAN_HDR_LEN;
    pkt->len += VLAN_HDR_LEN;
    memmove(pkt->data, pkt->data + VLAN_HDR_LEN, ETH_TYPE_OFFSET);
    memcpy(pkt->data + ETH_TYPE_OFFSET, tag, sizeof(tag));
}

/* One frame from recvmsg, with its VLAN tag back in place: its length, 0 for one
 * longer than the buffer, or -1 when none waits. */
static ssize_t simple_recv(int fd, packet_t *pkt)
{
    alignas(struct cmsghdr) uint8_t control[CMSG_SPACE(sizeof(struct tpacket_auxdata))];

    struct iovec  iov = {.iov_base = simple_rx_buf + VLAN_HDR_LEN,
                         .iov_len  = sizeof(simple_rx_buf) - VLAN_HDR_LEN};
    struct msghdr msg = {.msg_iov        = &iov,
                         .msg_iovlen     = 1,
                         .msg_control    = control,
                         .msg_controllen = sizeof(control)};
    /* MSG_TRUNC returns the packet's real length, so a larger one is seen and
     * dropped rather than reflected cut short. */
    ssize_t len = recvmsg(fd, &msg, MSG_DONTWAIT | MSG_TRUNC);
    if (len <= 0) {
        return -1;
    }
    if ((size_t)len > iov.iov_len) {
        return 0;
    }
    pkt->data = iov.iov_base;
    pkt->len  = (uint32_t)len;
    for (struct cmsghdr *c = CMSG_FIRSTHDR(&msg); c; c = CMSG_NXTHDR(&msg, c)) {
        if (c->cmsg_level == SOL_PACKET && c->cmsg_type == PACKET_AUXDATA) {
            struct tpacket_auxdata aux;
            memcpy(&aux, CMSG_DATA(c), sizeof(aux));
            restore_vlan_tag(pkt, aux.tp_status, aux.tp_vlan_tci, aux.tp_vlan_tpid);
        }
    }
    return len;
}

static struct tpacket2_hdr *rx_frame(struct platform_ctx *pctx, uint32_t idx)
{
    size_t offset = (size_t)(idx / pctx->frames_per_block) * PACKET_BLOCK_SIZE +
                    (size_t)(idx % pctx->frames_per_block) * pctx->frame_size;
    return (struct tpacket2_hdr *)((uint8_t *)pctx->rx_ring + offset);
}

/*
 * Release a half-built worker and report the syscall's errno to the caller as
 * a negative value. The errno is captured before cleanup, whose close() would
 * otherwise overwrite it, so the daemon can name the cause (stem#1231).
 */
static int packet_platform_init_fail(worker_ctx_t *wctx, int err)
{
    packet_platform_cleanup(wctx);
    return -err;
}

/*
 * Initialize maximum performance AF_PACKET platform
 */
int packet_platform_init(const reflector_ctx_t *rctx, worker_ctx_t *wctx)
{
    struct platform_ctx *pctx = calloc(1, sizeof(*pctx));
    if (!pctx) {
        return -ENOMEM;
    }

    /* From here the worker owns pctx, so every failure exit below must go
     * through packet_platform_cleanup rather than free(pctx): freeing it
     * while wctx->pctx still pointed at it left a dangling pointer that
     * reflector_stop's cleanup loop freed a second time (double free,
     * SIGABRT) whenever a worker failed to initialise. */
    wctx->pctx         = pctx;
    pctx->udp_guard_fd = -1;

    /* Create AF_PACKET socket */
    /* Without a protocol it receives nothing before the bind below: not from the other
     * interfaces, nor what the filter keeps out. */
    pctx->sock_fd = socket(AF_PACKET, SOCK_RAW, 0);
    if (pctx->sock_fd < 0) {
        int err = errno;
        reflector_log(LOG_ERROR, "Failed to create AF_PACKET socket: %s", stem_strerror(err));
        return packet_platform_init_fail(wctx, err);
    }
    if (ignore_outgoing_packets(pctx->sock_fd) < 0) {
        int err = errno;
        reflector_log(LOG_ERROR, "Failed to suppress outgoing packet capture: %s",
                      stem_strerror(err));
        return packet_platform_init_fail(wctx, err);
    }

    if (ignore_other_hosts(pctx->sock_fd) < 0) {
        int err = errno;
        reflector_log(LOG_ERROR, "Failed to filter out frames to other hosts: %s",
                      stem_strerror(err));
        return packet_platform_init_fail(wctx, err);
    }

    if (setup_rx_ring(pctx, wctx->config->mtu) < 0) {
        int err = errno;
        reflector_log(LOG_ERROR, "Failed to setup TPACKET_V2: %s", stem_strerror(err));
        return packet_platform_init_fail(wctx, err);
    }

    /* mmap() the RX ring. TX uses sendmmsg(): batched direct sends retain
     * qdisc bypass and avoid silently dropping reflected probes. */
    bool use_simple_mode = false;
    pctx->rx_ring        = mmap(NULL, pctx->rx_ring_size, PROT_READ | PROT_WRITE,
                                MAP_SHARED | MAP_LOCKED | MAP_POPULATE, pctx->sock_fd, 0);
    if (pctx->rx_ring == MAP_FAILED && (errno == EAGAIN || errno == EPERM || errno == ENOMEM)) {
        reflector_log(
            LOG_INFO,
            "Locked packet rings unavailable; retrying zero-copy rings without MAP_LOCKED");
        pctx->rx_ring = mmap(NULL, pctx->rx_ring_size, PROT_READ | PROT_WRITE,
                             MAP_SHARED | MAP_POPULATE, pctx->sock_fd, 0);
    }
    if (pctx->rx_ring == MAP_FAILED) {
        reflector_log(LOG_WARN, "Failed to mmap ring buffers: %s", stem_strerror(errno));
        reflector_log(LOG_INFO, "Using simple recv/send mode (slower but more compatible)");
        use_simple_mode = true;
        int auxdata     = 1;
        if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_AUXDATA, &auxdata, sizeof(auxdata)) < 0) {
            int err = errno;
            reflector_log(LOG_ERROR, "Failed to ask for VLAN tags: %s", stem_strerror(err));
            return packet_platform_init_fail(wctx, err);
        }
        pctx->rx_ring      = NULL;
        pctx->rx_ring_size = 0;
    }

    if (!use_simple_mode) {
        pctx->rx_frame_idx = 0;

        reflector_log(LOG_INFO,
                      "Allocated PACKET_MMAP RX ring: %zu MB, %u frames of %u bytes; TX: batched "
                      "direct send",
                      pctx->rx_ring_size / (1024 * 1024), pctx->rx_frame_num, pctx->frame_size);
    }

    /* Bind to interface */
    struct sockaddr_ll sll = {0};
    sll.sll_family         = AF_PACKET;
    sll.sll_protocol       = htons(ETH_P_ALL);
    sll.sll_ifindex        = wctx->config->ifindex;

    if (bind(pctx->sock_fd, (struct sockaddr *)&sll, sizeof(sll)) < 0) {
        int err = errno;
        reflector_log(LOG_ERROR, "Failed to bind AF_PACKET socket: %s", stem_strerror(err));
        return packet_platform_init_fail(wctx, err);
    }

    /* AF_PACKET sees the probe before the UDP stack, but it does not claim the
     * destination port. Keep a UDP socket bound so Linux does not race the raw
     * reflected reply with an ICMP port-unreachable response. */
    if (wctx->worker_id == 0 &&
        (wctx->config->sig_filter == SIG_FILTER_ALL || wctx->config->sig_filter == SIG_FILTER_ITO ||
         wctx->config->sig_filter == SIG_FILTER_PROBEOT ||
         wctx->config->sig_filter == SIG_FILTER_DATAOT ||
         wctx->config->sig_filter == SIG_FILTER_LATENCY)) {
        if (wctx->config->ito_port == 0) {
            reflector_log(LOG_ERROR,
                          "AF_PACKET requires a UDP port for ITO reflection to suppress ICMP");
            return packet_platform_init_fail(wctx, EINVAL);
        }
        int guard_rc = packet_platform_set_guard_port(wctx, wctx->config->ito_port);
        if (guard_rc < 0) {
            return packet_platform_init_fail(wctx, -guard_rc);
        }
    }

    /* Enable PACKET_QDISC_BYPASS for faster TX */
    int qdisc_bypass = 1;
    if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_QDISC_BYPASS, &qdisc_bypass,
                   sizeof(qdisc_bypass)) < 0) {
        reflector_log(LOG_WARN, "Failed to enable QDISC bypass: %s", stem_strerror(errno));
    } else {
        reflector_log(LOG_INFO, "PACKET_QDISC_BYPASS enabled (faster TX)");
    }

    /* Enable PACKET_FANOUT for multi-queue distribution (if multiple workers) */
    if (rctx->num_workers > 1) {
        uint32_t fanout_arg = (getpid() & 0xffff) | (PACKET_FANOUT_HASH << 16);
        if (setsockopt(pctx->sock_fd, SOL_PACKET, PACKET_FANOUT, &fanout_arg, sizeof(fanout_arg)) <
            0) {
            reflector_log(LOG_WARN, "Failed to enable PACKET_FANOUT: %s", stem_strerror(errno));
        } else {
            reflector_log(LOG_INFO, "PACKET_FANOUT enabled (multi-queue distribution)");
        }
    }

    /* Increase socket buffer sizes */
    int bufsize = 4 * 1024 * 1024; /* 4MB */
    setsockopt(pctx->sock_fd, SOL_SOCKET, SO_RCVBUF, &bufsize, sizeof(bufsize));
    setsockopt(pctx->sock_fd, SOL_SOCKET, SO_SNDBUF, &bufsize, sizeof(bufsize));

    reflector_log(LOG_INFO, "Optimized AF_PACKET initialized on %s:", wctx->config->ifname);
    reflector_log(LOG_INFO, "  - PACKET_MMAP: zero-copy ring buffers");
    reflector_log(LOG_INFO, "  - TPACKET_V2: frame-level");
    reflector_log(LOG_INFO, "  - PACKET_QDISC_BYPASS: fast TX path");

    return 0;
}

/*
 * Cleanup AF_PACKET platform
 */
void packet_platform_cleanup(worker_ctx_t *wctx)
{
    struct platform_ctx *pctx = wctx->pctx;
    if (!pctx) {
        return;
    }

    if (pctx->rx_ring && pctx->rx_ring != MAP_FAILED) {
        munmap(pctx->rx_ring, pctx->rx_ring_size);
    }

    if (pctx->sock_fd >= 0) {
        close(pctx->sock_fd);
    }

    if (pctx->udp_guard_fd >= 0) {
        close(pctx->udp_guard_fd);
    }

    free(pctx);
    wctx->pctx = NULL;
}

/*
 * Wait up to PACKET_IDLE_WAIT_MS for a frame. Returns the socket error it
 * cleared, or 0.
 *
 * When the interface goes down the kernel unhooks the socket and leaves
 * ENETDOWN pending on it. The ring path never calls recv(), so nothing read
 * that error: poll() reported POLLERR at once on every call and the worker
 * spun a whole core for as long as the link stayed down, and after it came
 * back until a transmit happened to clear it (D-STEM-96). Reading SO_ERROR
 * clears it, and it is also the one moment the interruption is visible, so it
 * is reported here. The socket itself recovers: the kernel re-hooks it when
 * the interface comes back up.
 */
int packet_platform_wait(int fd, const char *ifname)
{
    struct pollfd pfd = {.fd = fd, .events = POLLIN};
    int           result;

    do {
        result = poll(&pfd, 1, PACKET_IDLE_WAIT_MS);
    } while (result < 0 && errno == EINTR);

    if (result <= 0 || (pfd.revents & POLLERR) == 0) {
        return 0;
    }

    int       err = 0;
    socklen_t len = sizeof(err);
    if (getsockopt(fd, SOL_SOCKET, SO_ERROR, &err, &len) < 0 || err == 0) {
        return 0;
    }
    reflector_log(LOG_WARN,
                  "Receive on %s interrupted: %s; reflecting resumes when the link is back", ifname,
                  stem_strerror(err));
    return err;
}

/*
 * Receive batch of packets from PACKET_MMAP ring (zero-copy)
 * Falls back to simple recv() if ring buffers not available.
 */
int packet_platform_recv_batch(worker_ctx_t *wctx, packet_t *pkts, int max_pkts)
{
    struct platform_ctx *pctx     = wctx->pctx;
    int                  num_pkts = 0;

    /* Simple mode: use basic recv() */
    if (!pctx->rx_ring) {
        for (int i = 0; i < max_pkts; i++) {
            ssize_t len = simple_recv(pctx->sock_fd, &pkts[num_pkts]);
            if (len < 0) {
                break;
            }
            if (unlikely(len == 0)) {
                pctx->truncated++;
                continue;
            }
            pkts[num_pkts].addr         = 0;
            pkts[num_pkts].timestamp    = wctx->config->measure_latency ? get_timestamp_ns() : 0;
            pkts[num_pkts].csum_partial = false;
            num_pkts++;
            /* In simple mode, process one at a time since we use single buffer */
            break;
        }
        if (num_pkts == 0) {
            packet_platform_wait(pctx->sock_fd, wctx->config->ifname);
        }
        return num_pkts;
    }

    /* Bounded by the ring so a run of truncated frames cannot spin here. */
    for (unsigned int seen = 0; num_pkts < max_pkts && seen < pctx->rx_frame_num; seen++) {
        struct tpacket2_hdr *hdr = rx_frame(pctx, pctx->rx_frame_idx);

        /* Check if frame is ready (kernel filled it) */
        if ((hdr->tp_status & TP_STATUS_USER) == 0) {
            /* No more packets ready */
            if (num_pkts == 0) {
                packet_platform_wait(pctx->sock_fd, wctx->config->ifname);
            }
            break;
        }

        /* A packet larger than the ring frame (the MTU grew after the start)
         * arrives cut short; reflecting the stub would send a malformed reply,
         * so it is counted as a drop instead. */
        if (unlikely(hdr->tp_snaplen < hdr->tp_len)) {
            pctx->truncated++;
            hdr->tp_status     = TP_STATUS_KERNEL;
            pctx->rx_frame_idx = (pctx->rx_frame_idx + 1) % pctx->rx_frame_num;
            continue;
        }

        /* Point directly at packet data in ring (zero-copy) */
        pkts[num_pkts].data = (uint8_t *)hdr + hdr->tp_mac;
        pkts[num_pkts].len  = hdr->tp_snaplen;
        pkts[num_pkts].addr = pctx->rx_frame_idx; /* Store frame index for release */
        restore_vlan_tag(&pkts[num_pkts], hdr->tp_status, hdr->tp_vlan_tci, hdr->tp_vlan_tpid);

        /* Only timestamp if latency measurement is enabled (avoid hot-path syscall overhead) */
        pkts[num_pkts].timestamp    = wctx->config->measure_latency ? get_timestamp_ns() : 0;
        pkts[num_pkts].csum_partial = (hdr->tp_status & TP_STATUS_CSUMNOTREADY) != 0;

        num_pkts++;
        pctx->rx_frame_idx = (pctx->rx_frame_idx + 1) % pctx->rx_frame_num;
    }

    return num_pkts;
}

/*
 * Send a packet batch directly. This remains compatible with veth devices and
 * uses one syscall for the batch while PACKET_QDISC_BYPASS keeps the fast path.
 */
int packet_platform_send_batch(worker_ctx_t *wctx, packet_t *pkts, int num_pkts)
{
    struct platform_ctx *pctx = wctx->pctx;

    /* Validate num_pkts to prevent out-of-bounds access */
    if (unlikely(num_pkts < 0 || num_pkts > BATCH_SIZE)) {
        reflector_log(LOG_ERROR, "Invalid num_pkts: %d (must be 0-%d)", num_pkts, BATCH_SIZE);
        return 0;
    }

    struct mmsghdr messages[BATCH_SIZE] = {0};
    struct iovec   iovecs[BATCH_SIZE]   = {0};
    for (int i = 0; i < num_pkts; i++) {
        if (!pkts[i].data || pkts[i].len == 0) {
            reflector_log(LOG_ERROR, "Invalid packet at batch index %d", i);
            packet_platform_release_batch(wctx, pkts, num_pkts);
            return -1;
        }
        iovecs[i].iov_base             = pkts[i].data;
        iovecs[i].iov_len              = pkts[i].len;
        messages[i].msg_hdr.msg_iov    = &iovecs[i];
        messages[i].msg_hdr.msg_iovlen = 1;
    }

    /* sendmmsg copies what it sends, so every frame goes back to the ring. */
    int sent = sendmmsg(pctx->sock_fd, messages, (unsigned int)num_pkts, MSG_DONTWAIT);
    packet_platform_release_batch(wctx, pkts, num_pkts);
    return sent < 0 ? -1 : sent;
}

/*
 * Release RX frames back to kernel
 */
void packet_platform_release_batch(worker_ctx_t *wctx, const packet_t *pkts, int num_pkts)
{
    struct platform_ctx *pctx = wctx->pctx;

    /* Simple mode: nothing to release */
    if (!pctx->rx_ring) {
        return;
    }

    if (unlikely(num_pkts < 0 || num_pkts > BATCH_SIZE)) {
        reflector_log(LOG_ERROR, "Invalid num_pkts: %d (must be 0-%d)", num_pkts, BATCH_SIZE);
        return;
    }

    for (int i = 0; i < num_pkts; i++) {
        struct tpacket2_hdr *hdr = rx_frame(pctx, (uint32_t)pkts[i].addr);

        /* Return frame to kernel */
        hdr->tp_status = TP_STATUS_KERNEL;
    }
}

/* The kernel zeroes the socket's counters on every read; truncated frames
 * were dropped here rather than in the kernel, and are reported once too. */
static uint64_t packet_platform_take_kernel_drops(const worker_ctx_t *wctx)
{
    struct platform_ctx *pctx      = wctx->pctx;
    uint64_t             truncated = pctx->truncated;
    pctx->truncated                = 0;

    struct tpacket_stats st  = {0};
    socklen_t            len = sizeof(st);
    if (getsockopt(pctx->sock_fd, SOL_PACKET, PACKET_STATISTICS, &st, &len) < 0) {
        return truncated;
    }
    return truncated + st.tp_drops;
}

/* Platform operations structure */
static const platform_ops_t packet_platform_ops = {
    .name              = "Linux AF_PACKET (optimized)",
    .init              = packet_platform_init,
    .cleanup           = packet_platform_cleanup,
    .recv_batch        = packet_platform_recv_batch,
    .send_batch        = packet_platform_send_batch,
    .release_batch     = packet_platform_release_batch,
    .take_kernel_drops = packet_platform_take_kernel_drops,
};

const platform_ops_t *get_packet_platform_ops(void)
{
    return &packet_platform_ops;
}
