/*
 * xdp_platform.c - AF_XDP platform implementation for RFC2544 Test Master
 *
 * High-performance packet I/O using AF_XDP (eXpress Data Path).
 * Requires Linux kernel 5.9+ (XDP BPF links).
 *
 * Performance target: 10-40 Gbps
 */

#include "platform_config.h"
#include "rfc2544.h"
#include "rfc2544_internal.h"

#if HAVE_AF_XDP

#include <errno.h>
#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>
#include <linux/if_ether.h>
#include <linux/if_link.h>
#include <linux/if_xdp.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/socket.h>

#include <bpf/bpf.h>
#include <bpf/libbpf.h>
#include <dirent.h>
#include <net/if.h>
#include <poll.h>
#include <pthread.h>
#include <unistd.h>
#include <xdp/xsk.h>

#include "stem_errno.h"
#include "stem_netif.h"
#include "stem_promiscuous.h"
#include "stem_xdp_caps.h"
#include "stem_xsk_lib.h"
#include "stem_xsk_prog.h"

/* worker_ctx_t and rfc2544_ctx_t are defined in rfc2544_internal.h */

/* XDP configuration. NUM_FRAMES is the UMEM share of one receive queue. */
#define NUM_FRAMES 4096
#define FRAME_SIZE XSK_UMEM__DEFAULT_FRAME_SIZE
#define BATCH_SIZE 64

/* Free UMEM frames, as a stack: each frame is in it at most once, so it never
 * holds more than the UMEM has. */
typedef struct {
    uint64_t *frames;
    uint32_t  count;
    uint32_t  low; /* fewest free since the last drop report */
} frame_allocator_t;

/* One socket per receive queue. All share the UMEM; each has its own fill and
 * completion rings, as the kernel requires for a queue of its own. */
typedef struct {
    struct xsk_socket   *xsk;
    struct xsk_ring_prod fill_ring;
    struct xsk_ring_cons comp_ring;
    struct xsk_ring_cons rx_ring;
    int                  fd;

    /* XDP_STATISTICS as last reported; the kernel's are cumulative. */
    struct xdp_statistics reported;
} queue_socket_t;

struct rfc2544_kept_program {
    atomic_uint     holders;
    stem_xsk_prog_t prog;
    int             if_index;
    uint32_t        queues;
    uint16_t        udp_port;
    uint64_t        closed_ns; /* when a test last closed its sockets, 0 for never */
};

/* How long the kernel may take to free the queues of sockets that were closed. */
#define QUEUES_FREE_NS  1000000000ULL
#define QUEUES_RETRY_US 10000

static uint64_t monotonic_ns(void)
{
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return (uint64_t)now.tv_sec * 1000000000ULL + (uint64_t)now.tv_nsec;
}

/* Platform context */
typedef struct {
    struct xsk_umem  *umem;
    void             *umem_area;
    size_t            umem_size;
    frame_allocator_t frame_alloc;

    /* Queue 0's socket also transmits; the others only receive. */
    queue_socket_t      *queues;
    int                  num_queues;
    int                  next_rx_queue;
    struct xsk_ring_prod tx_ring;
    uint16_t            *tx_len;     /* Of the frame in each UMEM frame that was sent */
    uint64_t             tx_waiting; /* Wire bytes the card has not sent yet */

    stem_xsk_prog_t         xsk_prog;
    rfc2544_kept_program_t *kept; /* the owner of xsk_prog, held; NULL when that is this test */

    /* Interface info */
    int     if_index;
    uint8_t if_mac[6];
    int     promiscuous_fd; /* -1 without */

    /* Statistics */
    uint64_t tx_wakeups;
    uint64_t rx_wakeups;

} platform_ctx_t;

/* ============================================================================
 * Frame Allocator
 * ============================================================================ */

static int frame_alloc_init(frame_allocator_t *alloc, uint32_t num_frames)
{
    alloc->frames = calloc(num_frames, sizeof(uint64_t));
    if (!alloc->frames) {
        return -ENOMEM;
    }

    /* Hand out low addresses first */
    for (uint32_t i = 0; i < num_frames; i++) {
        alloc->frames[i] = (uint64_t)(num_frames - 1 - i) * FRAME_SIZE;
    }
    alloc->count = num_frames;
    alloc->low   = num_frames;

    return 0;
}

static void frame_alloc_cleanup(frame_allocator_t *alloc)
{
    free(alloc->frames);
    alloc->frames = NULL;
    alloc->count  = 0;
}

/* Callers size their requests to alloc->count. */
static uint64_t frame_alloc_get(frame_allocator_t *alloc)
{
    uint64_t frame = alloc->frames[--alloc->count];
    if (alloc->count < alloc->low) {
        alloc->low = alloc->count;
    }
    return frame;
}

static void frame_alloc_put(frame_allocator_t *alloc, uint64_t frame)
{
    alloc->frames[alloc->count++] = frame;
}

/* ============================================================================
 * XDP Platform Operations
 * ============================================================================ */

static int is_rx_queue(const struct dirent *entry)
{
    return strncmp(entry->d_name, "rx-", 3) == 0;
}

static int rx_queue_count(const char *interface)
{
    char path[128];
    snprintf(path, sizeof(path), "/sys/class/net/%s/queues", interface);
    struct dirent **queues = NULL;
    int             count  = scandir(path, &queues, is_rx_queue, NULL);
    if (count < 0) {
        return -errno;
    }
    for (int i = 0; i < count; i++) {
        free(queues[i]);
    }
    free(queues);
    return count;
}

static void xdp_cleanup(worker_ctx_t *wctx)
{
    if (!wctx || !wctx->pctx) {
        return;
    }

    platform_ctx_t *pctx = wctx->pctx;

    if (!pctx->kept) {
        stem_xsk_prog_detach(&pctx->xsk_prog);
    }
    /* The UMEM can go only once no socket uses it. A socket that closes leaves the
     * program's map by itself. */
    for (int q = pctx->num_queues - 1; q >= 0; q--) {
        if (pctx->queues[q].xsk) {
            stem_xsk_lib()->socket_delete(pctx->queues[q].xsk);
            if (pctx->kept) {
                pctx->kept->closed_ns = monotonic_ns();
            }
        }
    }
    rfc2544_kept_program_release(pctx->kept);
    free(pctx->queues);
    free(pctx->tx_len);
    if (pctx->umem) {
        stem_xsk_lib()->umem_delete(pctx->umem);
    }
    if (pctx->umem_area) {
        munmap(pctx->umem_area, pctx->umem_size);
    }

    if (pctx->promiscuous_fd >= 0) {
        close(pctx->promiscuous_fd);
    }
    frame_alloc_cleanup(&pctx->frame_alloc);
    free(pctx);
    wctx->pctx = NULL;
}

static int fill_queue(platform_ctx_t *pctx, queue_socket_t *qs, uint32_t frames)
{
    uint32_t idx;
    if (xsk_ring_prod__reserve(&qs->fill_ring, frames, &idx) != frames) {
        return -ENOSPC;
    }
    for (uint32_t i = 0; i < frames; i++) {
        *xsk_ring_prod__fill_addr(&qs->fill_ring, idx++) = frame_alloc_get(&pctx->frame_alloc);
    }
    xsk_ring_prod__submit(&qs->fill_ring, frames);
    return 0;
}

/* Tops the fill ring up to full from the free frames. It refills what is
 * missing, not what was just received: a refill cut short while TX held every
 * free frame would otherwise leave the ring lower for good, until it ran dry
 * and the kernel dropped every frame (D-STEM-114). */
static void refill_queue(platform_ctx_t *pctx, queue_socket_t *qs)
{
    uint32_t want = xsk_prod_nb_free(&qs->fill_ring, NUM_FRAMES / 2);
    if (want > pctx->frame_alloc.count) {
        want = pctx->frame_alloc.count;
    }
    if (want == 0) {
        return;
    }
    uint32_t     idx;
    unsigned int slots = xsk_ring_prod__reserve(&qs->fill_ring, want, &idx);
    for (unsigned int i = 0; i < slots; i++) {
        *xsk_ring_prod__fill_addr(&qs->fill_ring, idx++) = frame_alloc_get(&pctx->frame_alloc);
    }
    xsk_ring_prod__submit(&qs->fill_ring, slots);
}

/* A driver that ran out of buffers sleeps until it is told that the fill ring has some. */
static void wake_receiver(platform_ctx_t *pctx, queue_socket_t *qs)
{
    if (xsk_ring_prod__needs_wakeup(&qs->fill_ring)) {
        struct pollfd fds = {.fd = qs->fd, .events = POLLIN};
        poll(&fds, 1, 0); /* Non-blocking poll */
        pctx->rx_wakeups++;
    }
}

/* Returns every frame the kernel has finished sending to the free frames. */
static void reclaim_tx(platform_ctx_t *pctx)
{
    struct xsk_ring_cons *comp = &pctx->queues[0].comp_ring;
    uint32_t              idx;
    unsigned int          done;
    while ((done = xsk_ring_cons__peek(comp, BATCH_SIZE, &idx)) > 0) {
        for (unsigned int i = 0; i < done; i++) {
            const uint64_t addr = *xsk_ring_cons__comp_addr(comp, idx++);
            pctx->tx_waiting -= pctx->tx_len[addr / FRAME_SIZE] + WIRE_OVERHEAD;
            frame_alloc_put(&pctx->frame_alloc, addr);
        }
        xsk_ring_cons__release(comp, done);
    }
}

/* Record the XDP step that failed for the run's packet path. */
static int xdp_fail(rfc2544_ctx_t *ctx, stem_xdp_stage_t stage, int ret)
{
    ctx->packet_path.xdp_failure = (stem_xdp_failure_t){.stage = stage, .err = -ret};
    return ret;
}

/* Whether the program is still on the port: root can take it off from outside. */
static bool is_attached(const stem_xsk_prog_t *prog, int if_index)
{
    struct bpf_link_info info = {0};
    uint32_t             len  = sizeof(info);
    return bpf_obj_get_info_by_fd(prog->link_fd, &info, &len) == 0 &&
           info.type == BPF_LINK_TYPE_XDP && info.xdp.ifindex == (uint32_t)if_index;
}

/* Whether the program is still on the port and serves this test. */
static bool kept_program_fits(const rfc2544_kept_program_t *kept, int if_index, uint32_t queues,
                              uint16_t udp_port)
{
    return kept->prog.link_fd >= 0 && kept->if_index == if_index && kept->queues == queues &&
           kept->udp_port == udp_port && is_attached(&kept->prog, if_index);
}

static int place_program(rfc2544_ctx_t *ctx, platform_ctx_t *pctx, uint32_t queues)
{
    rfc2544_kept_program_t *kept = ctx->kept_program;
    if (kept && kept_program_fits(kept, pctx->if_index, queues, ctx->source_port)) {
        pctx->kept                   = rfc2544_kept_program_hold(kept);
        pctx->xsk_prog               = kept->prog;
        ctx->packet_path.xdp_failure = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_NONE, .err = 0};
        return 0;
    }
    if (kept) {
        stem_xsk_prog_detach(&kept->prog);
    }
    int ret = stem_xsk_prog_attach(&pctx->xsk_prog, pctx->if_index, queues, ctx->source_port, NULL,
                                   &ctx->packet_path.xdp_failure);
    if (ret == 0 && kept) {
        kept->prog     = pctx->xsk_prog;
        kept->if_index = pctx->if_index;
        kept->queues   = queues;
        kept->udp_port = ctx->source_port;
        pctx->kept     = rfc2544_kept_program_hold(kept);
    }
    return ret;
}

static int open_sockets(rfc2544_ctx_t *ctx, worker_ctx_t *wctx)
{
    /* The XDP program redirects only the replies to the test's source port;
     * with any port it would take the host's ARP, SSH and DHCP for as long as
     * the platform stays up (stem#1767). */
    if (ctx->source_port == 0) {
        fprintf(stderr, "[xdp] AF_XDP requires a source port to leave the host's own traffic "
                        "alone\n");
        return -EINVAL;
    }

    /* RSS spreads the reflected stream over every receive queue, so a socket
     * on queue 0 alone would count the rest as loss (stem#1533). */
    int num_queues = rx_queue_count(ctx->config.interface);
    if (num_queues < 0) {
        fprintf(stderr, "[xdp] Failed to count receive queues on %s: %s\n", ctx->config.interface,
                stem_strerror(-num_queues));
        return num_queues;
    }
    if (num_queues == 0) {
        fprintf(stderr, "[xdp] %s reports no receive queues\n", ctx->config.interface);
        return -ENODEV;
    }

    platform_ctx_t *pctx = calloc(1, sizeof(platform_ctx_t));
    if (!pctx) {
        return -ENOMEM;
    }
    wctx->pctx           = pctx;
    pctx->xsk_prog       = STEM_XSK_PROG_NONE;
    pctx->promiscuous_fd = -1;

    int ret;

    pctx->if_index = if_nametoindex(ctx->config.interface);
    if (pctx->if_index == 0) {
        fprintf(stderr, "[xdp] Failed to get interface index for %s\n", ctx->config.interface);
        xdp_cleanup(wctx);
        return -ENODEV;
    }

    pctx->queues = calloc((size_t)num_queues, sizeof(queue_socket_t));
    if (!pctx->queues) {
        xdp_cleanup(wctx);
        return -ENOMEM;
    }
    pctx->num_queues = num_queues;

    /* Raise RLIMIT_MEMLOCK as far as the hard limit allows; the precheck
     * reports what is still short. */
    struct rlimit rlim;
    if (getrlimit(RLIMIT_MEMLOCK, &rlim) == 0 && rlim.rlim_cur != rlim.rlim_max) {
        rlim.rlim_cur = rlim.rlim_max;
        (void)setrlimit(RLIMIT_MEMLOCK, &rlim);
    }

    uint32_t total_frames = NUM_FRAMES * (uint32_t)num_queues;
    pctx->umem_size       = (size_t)total_frames * FRAME_SIZE;

    ret = stem_xdp_precheck(pctx->umem_size, &ctx->packet_path.xdp_failure);
    if (ret < 0) {
        xdp_cleanup(wctx);
        return ret;
    }

    /* RFC 2544 sends 9000-byte frames, which neither a UMEM frame's receive
     * room nor its transmit copy holds. Jumbo trials take AF_PACKET, whose
     * buffer holds any frame (D-STEM-108). */
    int mtu = stem_interface_mtu(ctx->config.interface);
    if (mtu < 0) {
        fprintf(stderr, "[xdp] Failed to read the MTU of %s: %s\n", ctx->config.interface,
                stem_strerror(-mtu));
        xdp_cleanup(wctx);
        return mtu;
    }
    if (!stem_xdp_mtu_fits(FRAME_SIZE, mtu)) {
        fprintf(stderr, "[xdp] MTU %d of %s does not fit a %d-byte XDP frame\n", mtu,
                ctx->config.interface, FRAME_SIZE);
        xdp_cleanup(wctx);
        return xdp_fail(ctx, STEM_XDP_STAGE_MTU, -EMSGSIZE);
    }
    if (!stem_xsk_lib()) {
        xdp_cleanup(wctx);
        return xdp_fail(ctx, STEM_XDP_STAGE_LIBRARY, -ELIBACC);
    }
    void *area = mmap(NULL, pctx->umem_size, PROT_READ | PROT_WRITE,
                      MAP_PRIVATE | MAP_ANONYMOUS | MAP_HUGETLB, -1, 0);
    if (area == MAP_FAILED) {
        /* Fall back to regular pages */
        area =
            mmap(NULL, pctx->umem_size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (area == MAP_FAILED) {
            xdp_cleanup(wctx);
            return xdp_fail(ctx, STEM_XDP_STAGE_UMEM, -ENOMEM);
        }
    }
    pctx->umem_area = area;

    ret = frame_alloc_init(&pctx->frame_alloc, total_frames);
    if (ret < 0) {
        xdp_cleanup(wctx);
        return ret;
    }
    pctx->tx_len = calloc(total_frames, sizeof(*pctx->tx_len));
    if (!pctx->tx_len) {
        xdp_cleanup(wctx);
        return -ENOMEM;
    }

    struct xsk_umem_config umem_cfg = {
        .fill_size      = NUM_FRAMES / 2,
        .comp_size      = NUM_FRAMES / 2,
        .frame_size     = FRAME_SIZE,
        .frame_headroom = XSK_UMEM__DEFAULT_FRAME_HEADROOM,
        .flags          = 0,
    };

    ret = stem_xsk_lib()->umem_create(&pctx->umem, pctx->umem_area, pctx->umem_size,
                                      &pctx->queues[0].fill_ring, &pctx->queues[0].comp_ring,
                                      &umem_cfg);
    if (ret) {
        pctx->umem = NULL;
        xdp_cleanup(wctx);
        return xdp_fail(ctx, STEM_XDP_STAGE_UMEM, ret);
    }

    /* Without a program nothing reaches an RX ring (stem#1328). Ours is
     * attached before any socket binds, and each socket joins its map under
     * its queue, so every queue's replies reach the socket bound to it. */
    ret = place_program(ctx, pctx, (uint32_t)num_queues);
    if (ret) {
        xdp_cleanup(wctx);
        return ret;
    }

    /* As the AF_PACKET platform does; the answers of a VLAN without an interface here
     * may need it, and every other test runs without. */
    pctx->promiscuous_fd = stem_open_promiscuous(pctx->if_index);
    if (pctx->promiscuous_fd < 0) {
        fprintf(stderr, "[xdp] %s could not be made promiscuous: %s\n", ctx->config.interface,
                stem_strerror(errno));
    }

    struct xsk_socket_config xsk_cfg = {
        .rx_size      = NUM_FRAMES / 2,
        .tx_size      = NUM_FRAMES / 2,
        .libxdp_flags = XSK_LIBXDP_FLAGS__INHIBIT_PROG_LOAD,
        .bind_flags   = XDP_USE_NEED_WAKEUP,
    };

    for (int q = 0; q < num_queues; q++) {
        queue_socket_t *qs = &pctx->queues[q];
        if (q == 0) {
            ret = stem_xsk_lib()->socket_create(&qs->xsk, ctx->config.interface, 0, pctx->umem,
                                                &qs->rx_ring, &pctx->tx_ring, &xsk_cfg);
        } else {
            ret = stem_xsk_lib()->socket_create_shared(&qs->xsk, ctx->config.interface, (uint32_t)q,
                                                       pctx->umem, &qs->rx_ring, NULL,
                                                       &qs->fill_ring, &qs->comp_ring, &xsk_cfg);
        }
        if (ret) {
            qs->xsk = NULL;
            xdp_cleanup(wctx);
            return xdp_fail(ctx, STEM_XDP_STAGE_BIND, ret);
        }
        qs->fd = stem_xsk_lib()->socket_fd(qs->xsk);

        ret = stem_xsk_prog_add(&pctx->xsk_prog, (uint32_t)q, qs->fd);
        if (ret) {
            xdp_cleanup(wctx);
            return xdp_fail(ctx, STEM_XDP_STAGE_BIND, ret);
        }

        ret = fill_queue(pctx, qs, NUM_FRAMES / 2);
        if (ret < 0) {
            fprintf(stderr, "[xdp] Failed to populate the fill ring of queue %d\n", q);
            xdp_cleanup(wctx);
            return ret;
        }
        /* The bind found the ring empty. Nothing would come in until the test receives, not
         * even the answer to the search for the device's address. */
        wake_receiver(pctx, qs);
    }

    /* Get interface MAC */
    int sock = socket(AF_INET, SOCK_DGRAM, 0);
    if (sock >= 0) {
        struct ifreq ifr;
        memset(&ifr, 0, sizeof(ifr));
        memcpy(ifr.ifr_name, ctx->config.interface,
               strnlen(ctx->config.interface, sizeof(ifr.ifr_name) - 1));
        if (ioctl(sock, SIOCGIFHWADDR, &ifr) == 0) {
            memcpy(pctx->if_mac, ifr.ifr_hwaddr.sa_data, 6);
            memcpy(ctx->local_mac, pctx->if_mac, 6);
        }
        close(sock);
    }

    /* Every queue shares one UMEM and one bind mode, so queue 0 speaks for all. */
    struct xdp_options opts     = {0};
    socklen_t          opts_len = sizeof(opts);
    bool zero_copy = getsockopt(pctx->queues[0].fd, SOL_XDP, XDP_OPTIONS, &opts, &opts_len) == 0 &&
                     (opts.flags & XDP_OPTIONS_ZEROCOPY);
    ctx->packet_path.xdp_attach = pctx->xsk_prog.attach;
    ctx->packet_path.zero_copy  = zero_copy;
    ctx->packet_path.queues     = num_queues;

    fprintf(stderr, "[xdp] Initialized on %s, %d receive queue(s), %s attach, %s mode\n",
            ctx->config.interface, num_queues,
            pctx->xsk_prog.attach == STEM_XDP_ATTACH_NATIVE ? "native" : "generic",
            zero_copy ? "zero-copy" : "copy");

    return 0;
}

static int xdp_init(rfc2544_ctx_t *ctx, worker_ctx_t *wctx)
{
    const rfc2544_kept_program_t *kept = ctx->kept_program;
    /* The kernel frees the queues of the last test's sockets some time after they are
     * closed, and until then they are busy. Those of another program stay so. */
    const uint64_t free_by = kept && kept->closed_ns ? kept->closed_ns + QUEUES_FREE_NS : 0;

    int ret = open_sockets(ctx, wctx);
    while (ret == -EBUSY && ctx->packet_path.xdp_failure.stage == STEM_XDP_STAGE_BIND &&
           monotonic_ns() < free_by) {
        usleep(QUEUES_RETRY_US);
        ret = open_sockets(ctx, wctx);
    }
    /* A kept program stays on the port when its queues are somebody else's and this test takes
     * AF_PACKET: without sockets it hands every frame on, and taking it off would have some
     * cards restart their link for each test again. */
    return ret;
}

/* Frames the kernel dropped since the last call on every queue: rx_dropped
 * counts a frame it could not place, which includes the fill ring being empty
 * (rx_fill_ring_empty_descs counts those again), rx_ring_full one that found
 * the RX ring full. A kernel older than 5.9 returns only the first fields, so
 * the rest stay zero. Each queue that dropped logs every counter, with the
 * fewest free frames since the last call, so the cause is in the log. */
static uint64_t xdp_take_kernel_drops(worker_ctx_t *wctx)
{
    platform_ctx_t *pctx  = wctx->pctx;
    uint64_t        total = 0;
    bool            known = true;
    for (int q = 0; q < pctx->num_queues; q++) {
        queue_socket_t       *qs  = &pctx->queues[q];
        struct xdp_statistics st  = {0};
        socklen_t             len = sizeof(st);
        if (getsockopt(qs->fd, SOL_XDP, XDP_STATISTICS, &st, &len) != 0) {
            known = false;
            continue;
        }
        const struct xdp_statistics *old = &qs->reported;
        uint64_t                     dropped =
            (st.rx_dropped - old->rx_dropped) + (st.rx_ring_full - old->rx_ring_full);
        if (dropped > 0) {
            fprintf(stderr,
                    "[xdp] queue %d dropped %" PRIu64 ": rx_dropped %" PRIu64
                    ", rx_ring_full %" PRIu64 ", rx_fill_ring_empty_descs %" PRIu64
                    ", rx_invalid_descs %" PRIu64 ", tx_invalid_descs %" PRIu64
                    ", tx_ring_empty_descs %" PRIu64 "; fewest free frames %u of %u\n",
                    q, dropped, (uint64_t)(st.rx_dropped - old->rx_dropped),
                    (uint64_t)(st.rx_ring_full - old->rx_ring_full),
                    (uint64_t)(st.rx_fill_ring_empty_descs - old->rx_fill_ring_empty_descs),
                    (uint64_t)(st.rx_invalid_descs - old->rx_invalid_descs),
                    (uint64_t)(st.tx_invalid_descs - old->tx_invalid_descs),
                    (uint64_t)(st.tx_ring_empty_descs - old->tx_ring_empty_descs),
                    pctx->frame_alloc.low, NUM_FRAMES * (uint32_t)pctx->num_queues);
        }
        total += dropped;
        qs->reported = st;
    }
    pctx->frame_alloc.low = pctx->frame_alloc.count;
    return known ? total : KERNEL_DROPS_UNKNOWN;
}

static int xdp_send_batch(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    if (!wctx || !wctx->pctx || !pkts || count <= 0) {
        return -EINVAL;
    }

    platform_ctx_t *pctx = wctx->pctx;
    queue_socket_t *txq  = &pctx->queues[0];
    int             sent = 0;

    reclaim_tx(pctx);

    /* A packet longer than a UMEM frame would overrun it; it is counted as a
     * send error, as AF_PACKET's sendto refuses one longer than the MTU. The
     * caller learns only how many were sent, so the batch stops there and
     * what was sent is always its first frames. */
    uint32_t fits = 0;
    while ((int)fits < count && pkts[fits].len <= FRAME_SIZE) {
        fits++;
    }
    if ((int)fits < count) {
        wctx->tx_errors++;
    }
    if (fits == 0) {
        return 0;
    }

    /* Reserve no more TX slots than there are free frames: a reserved slot
     * cannot be handed back, and the next submit would publish it unwritten. */
    uint32_t     want = fits < pctx->frame_alloc.count ? fits : pctx->frame_alloc.count;
    uint32_t     idx_tx;
    unsigned int reserved = xsk_ring_prod__reserve(&pctx->tx_ring, want, &idx_tx);
    if (reserved == 0) {
        /* TX ring full, need wakeup */
        if (xsk_ring_prod__needs_wakeup(&pctx->tx_ring)) {
            sendto(txq->fd, NULL, 0, MSG_DONTWAIT, NULL, 0);
            pctx->tx_wakeups++;
        }
        return 0;
    }

    /* Copy packets to UMEM and fill TX descriptors */
    for (unsigned int i = 0; i < reserved; i++) {
        uint64_t addr = frame_alloc_get(&pctx->frame_alloc);

        /* Copy packet data to UMEM frame */
        uint8_t *frame = (uint8_t *)pctx->umem_area + addr;
        memcpy(frame, pkts[i].data, pkts[i].len);

        /* Fill TX descriptor */
        struct xdp_desc *desc = xsk_ring_prod__tx_desc(&pctx->tx_ring, idx_tx++);
        desc->addr            = addr;
        desc->len             = pkts[i].len;

        pctx->tx_len[addr / FRAME_SIZE] = (uint16_t)pkts[i].len;
        pctx->tx_waiting += pkts[i].len + WIRE_OVERHEAD;

        sent++;
        wctx->tx_packets++;
        wctx->tx_bytes += pkts[i].len;
    }

    xsk_ring_prod__submit(&pctx->tx_ring, sent);

    /* Kick TX if needed */
    if (xsk_ring_prod__needs_wakeup(&pctx->tx_ring)) {
        sendto(txq->fd, NULL, 0, MSG_DONTWAIT, NULL, 0);
        pctx->tx_wakeups++;
    }

    return sent;
}

static uint64_t xdp_tx_waiting(worker_ctx_t *wctx)
{
    platform_ctx_t *pctx = wctx->pctx;
    reclaim_tx(pctx);
    return pctx->tx_waiting;
}

/* Copies up to max_count frames from one queue's RX ring into pkts, gives
 * their UMEM frames straight back, and tops up that queue's fill ring. */
static int recv_queue(worker_ctx_t *wctx, queue_socket_t *qs, packet_t *pkts, int max_count)
{
    platform_ctx_t *pctx     = wctx->pctx;
    int             received = 0;

    uint32_t     idx_rx;
    unsigned int rcvd = xsk_ring_cons__peek(&qs->rx_ring, (uint32_t)max_count, &idx_rx);
    if (rcvd > 0) {
        struct timespec ts;
        clock_gettime(CLOCK_MONOTONIC, &ts);
        uint64_t now_ns = ts.tv_sec * 1000000000ULL + ts.tv_nsec;

        for (unsigned int i = 0; i < rcvd; i++) {
            const struct xdp_desc *desc = xsk_ring_cons__rx_desc(&qs->rx_ring, idx_rx++);
            uint8_t               *data = malloc(desc->len);
            if (data) {
                memcpy(data, (uint8_t *)pctx->umem_area + desc->addr, desc->len);
                pkts[received] = (packet_t){
                    .data      = data,
                    .len       = desc->len,
                    .timestamp = now_ns,
                };
                received++;
                wctx->rx_packets++;
                wctx->rx_bytes += desc->len;
            }
            frame_alloc_put(&pctx->frame_alloc, desc->addr);
        }
        xsk_ring_cons__release(&qs->rx_ring, rcvd);
    }

    refill_queue(pctx, qs);
    wake_receiver(pctx, qs);

    return received;
}

static int xdp_recv_batch(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    if (!wctx || !wctx->pctx || !pkts || max_count <= 0) {
        return -EINVAL;
    }

    platform_ctx_t *pctx     = wctx->pctx;
    int             received = 0;

    /* Frames TX has finished with can refill the fill rings while TX is idle */
    reclaim_tx(pctx);

    /* Start each batch at the next queue so a busy one cannot starve the rest */
    int first           = pctx->next_rx_queue;
    pctx->next_rx_queue = (first + 1) % pctx->num_queues;
    for (int i = 0; i < pctx->num_queues && received < max_count; i++) {
        queue_socket_t *qs = &pctx->queues[(first + i) % pctx->num_queues];
        received += recv_queue(wctx, qs, pkts + received, max_count - received);
    }

    return received;
}

static void xdp_release_batch(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    if (!wctx || !wctx->pctx) {
        return;
    }

    for (int i = 0; i < count; i++) {
        free(pkts[i].data);
        pkts[i].data = NULL;
    }
}

static uint64_t xdp_get_timestamp(worker_ctx_t *wctx, packet_t *pkt)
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
} xdp_ops = {
    .name              = "AF_XDP",
    .init              = xdp_init,
    .cleanup           = xdp_cleanup,
    .send_batch        = xdp_send_batch,
    .recv_batch        = xdp_recv_batch,
    .release_batch     = xdp_release_batch,
    .get_tx_timestamp  = xdp_get_timestamp,
    .get_rx_timestamp  = xdp_get_timestamp,
    .take_kernel_drops = xdp_take_kernel_drops,
    .tx_waiting        = xdp_tx_waiting,
};

const void *get_dataplane_xdp_platform_ops(void)
{
    return &xdp_ops;
}

bool rfc2544_program_removed(const rfc2544_ctx_t *ctx)
{
    if (!ctx->workers || (const void *)ctx->platform != &xdp_ops) {
        return false;
    }
    const platform_ctx_t *pctx = ctx->workers[0].pctx;
    return !is_attached(&pctx->xsk_prog, pctx->if_index);
}

rfc2544_kept_program_t *rfc2544_kept_program_new(void)
{
    rfc2544_kept_program_t *kept = calloc(1, sizeof(*kept));
    if (kept) {
        kept->prog = STEM_XSK_PROG_NONE;
        atomic_init(&kept->holders, 1);
    }
    return kept;
}

rfc2544_kept_program_t *rfc2544_kept_program_hold(rfc2544_kept_program_t *kept)
{
    if (kept) {
        atomic_fetch_add(&kept->holders, 1);
    }
    return kept;
}

void rfc2544_kept_program_release(rfc2544_kept_program_t *kept)
{
    if (kept && atomic_fetch_sub(&kept->holders, 1) == 1) {
        stem_xsk_prog_detach(&kept->prog);
        free(kept);
    }
}

#else

rfc2544_kept_program_t *rfc2544_kept_program_new(void)
{
    return NULL;
}

rfc2544_kept_program_t *rfc2544_kept_program_hold(rfc2544_kept_program_t *kept)
{
    return kept;
}

void rfc2544_kept_program_release(rfc2544_kept_program_t *kept)
{
    (void)kept;
}

bool rfc2544_program_removed(const rfc2544_ctx_t *ctx)
{
    (void)ctx;
    return false;
}

#endif /* HAVE_AF_XDP */
