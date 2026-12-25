/*
 * test_packet_platform_init.c - the AF_PACKET worker init and its failure exits.
 *
 * On 2026-09-12 a double free in `packet_platform_init`'s failure-exit paths
 * reached CT307: the function published `pctx` on `wctx->pctx` and then, on a
 * failure, called `free(pctx)` without clearing the field, so `reflector_stop`'s
 * cleanup loop (`core.c`: `if (workers[i].pctx) ops->cleanup(&workers[i])`)
 * freed it a second time. The gate could not see it because ADR 0008 scoped
 * ASAN to `src/dataplane/common/packet.c`. ADR 0008's 2026-09-14 amendment
 * widened that scope; this is its unit half (stem#1228, plan row STM-22).
 *
 * The contract every exit must hold: after `packet_platform_init` returns < 0,
 * `wctx->pctx` is NULL, and running the cleanup loop afterwards is a no-op.
 * Each case asserts that and then runs the loop, so the regression fails twice
 * over — on the assertion without a sanitizer, and as a use-after-free read
 * plus a double free under ASAN.
 *
 * The syscalls the init path makes are wrapped (`-Wl,--wrap=socket,--wrap=bind,
 * --wrap=setsockopt`) rather than issued for real. That is not convenience:
 * AF_PACKET needs CAP_NET_RAW, which the CI runner does not have and a local
 * container does, so an unwrapped test would exercise a different exit in each
 * place and none of them on demand. `mmap` is deliberately NOT wrapped — the
 * ASAN runtime uses it — so the ring mapping fails against the substitute fd
 * and the init takes its documented simple-mode path.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <errno.h>
#include <string.h>

#include <linux/if_packet.h>
#include <sys/socket.h>

#include "reflector.h"
#include "test_framework.h"

int  packet_platform_init(const reflector_ctx_t *rctx, worker_ctx_t *wctx);
int  packet_platform_recv_batch(worker_ctx_t *wctx, packet_t *pkts, int max_pkts);
void packet_platform_cleanup(worker_ctx_t *wctx);

/* ============================================================================
 * Syscall injection
 * ============================================================================ */

typedef enum {
    FAIL_NONE = 0,
    FAIL_PACKET_SOCKET,   /* socket(AF_PACKET, ...) */
    FAIL_IGNORE_OUTGOING, /* setsockopt(PACKET_IGNORE_OUTGOING) */
    FAIL_TPACKET_RING,    /* setsockopt(PACKET_RX_RING) */
    FAIL_PACKET_BIND,     /* bind() of the AF_PACKET socket */
    FAIL_UDP_GUARD,       /* the guard socket's SO_BINDTODEVICE */
} fail_point_t;

static fail_point_t g_fail = FAIL_NONE;

/* Every TPACKET version the init path asked for, in order. */
static int g_versions[4];
static int g_version_count;

/* The last RX ring the init path asked for. */
static struct tpacket_req g_ring;

/* What the kernel says beside the next received frame. */
static struct tpacket_auxdata g_aux;

int __real_socket(int domain, int type, int protocol);
int __real_setsockopt(int fd, int level, int optname, const void *val, socklen_t len);
int __real_bind(int fd, const struct sockaddr *addr, socklen_t len);

/*
 * AF_PACKET is answered with a real but harmless UDP socket: the init path
 * closes it, maps against it and hands it to setsockopt, so it must be a live
 * descriptor rather than a number.
 */
int __wrap_socket(int domain, int type, int protocol)
{
    if (domain == AF_PACKET) {
        if (g_fail == FAIL_PACKET_SOCKET) {
            errno = EPERM;
            return -1;
        }
        return __real_socket(AF_INET, SOCK_DGRAM, 0);
    }
    return __real_socket(domain, type, protocol);
}

int __wrap_setsockopt(int fd, int level, int optname, const void *val, socklen_t len)
{
    if (level == SOL_PACKET) {
        if (optname == PACKET_IGNORE_OUTGOING && g_fail == FAIL_IGNORE_OUTGOING) {
            errno = ENOPROTOOPT;
            return -1;
        }
        if (optname == PACKET_RX_RING && g_fail == FAIL_TPACKET_RING) {
            errno = EINVAL;
            return -1;
        }
        if (optname == PACKET_RX_RING) {
            g_ring = *(const struct tpacket_req *)val;
        }
        if (optname == PACKET_VERSION && g_version_count < 4) {
            g_versions[g_version_count++] = *(const int *)val;
        }
        return 0; /* PACKET_VERSION, QDISC_BYPASS, FANOUT: accepted */
    }
    if (level == SOL_SOCKET && optname == SO_BINDTODEVICE) {
        if (g_fail == FAIL_UDP_GUARD) {
            errno = EPERM;
            return -1;
        }
        return 0;
    }
    if (level == SOL_SOCKET && optname == SO_ATTACH_FILTER) {
        return 0;
    }
    return __real_setsockopt(fd, level, optname, val, len);
}

/* One 64-byte frame whose bytes count up, with g_aux beside it. */
ssize_t __wrap_recvmsg(int fd, struct msghdr *msg, int flags)
{
    (void)fd;
    (void)flags;
    uint8_t *frame = msg->msg_iov->iov_base;
    for (uint8_t i = 0; i < 64; i++) {
        frame[i] = i;
    }
    struct cmsghdr *c = CMSG_FIRSTHDR(msg);
    c->cmsg_level     = SOL_PACKET;
    c->cmsg_type      = PACKET_AUXDATA;
    c->cmsg_len       = CMSG_LEN(sizeof(g_aux));
    memcpy(CMSG_DATA(c), &g_aux, sizeof(g_aux));
    return 64;
}

int __wrap_bind(int fd, const struct sockaddr *addr, socklen_t len)
{
    if (addr->sa_family == AF_PACKET) {
        if (g_fail == FAIL_PACKET_BIND) {
            errno = ENODEV;
            return -1;
        }
        return 0;
    }
    if (addr->sa_family == AF_INET) {
        return 0; /* the UDP guard, bound to a port the test does not own */
    }
    return __real_bind(fd, addr, len);
}

/* ============================================================================
 * Fixtures
 * ============================================================================ */

static reflector_config_t g_config;
static reflector_ctx_t    g_rctx;
static worker_ctx_t       g_wctx;

static void fixture_reset(void)
{
    memset(&g_config, 0, sizeof(g_config));
    memset(&g_rctx, 0, sizeof(g_rctx));
    memset(&g_wctx, 0, sizeof(g_wctx));
    g_version_count = 0;
    memset(&g_ring, 0, sizeof(g_ring));

    snprintf(g_config.ifname, sizeof(g_config.ifname), "lo");
    g_config.ifindex    = 1;
    g_config.ito_port   = 3842;
    g_config.sig_filter = SIG_FILTER_ALL;

    g_rctx.config      = g_config;
    g_rctx.num_workers = 1;
    g_wctx.config      = &g_rctx.config;
}

/*
 * What `reflector_stop` does with a worker after a failed start. On the
 * contract this is a no-op; on the CT307 regression it is a use-after-free
 * read followed by a second free.
 */
static void run_reflector_stop_cleanup_loop(void)
{
    if (g_wctx.pctx) {
        packet_platform_cleanup(&g_wctx);
    }
}

static void assert_failure_exit_is_clean(fail_point_t where, const char *what)
{
    fixture_reset();
    g_fail = where;

    int rc = packet_platform_init(&g_rctx, &g_wctx);
    g_fail = FAIL_NONE;

    printf("  %s\n", what);

    /*
     * Order matters. The cleanup loop runs before the assertion so that the
     * regression is caught by ASAN as well as by the assertion: an assertion
     * that returned first would leave the second free unexecuted, and the
     * sanitizer half of this gate would prove nothing.
     */
    const void *published = g_wctx.pctx;
    run_reflector_stop_cleanup_loop();

    ASSERT_TRUE(rc < 0);
    /* The CT307 double free: a failed init that leaves pctx published. */
    ASSERT_NULL(published);
}

/* ============================================================================
 * Tests
 * ============================================================================ */

TEST(init_failure_exits_leave_no_dangling_context)
{
    assert_failure_exit_is_clean(FAIL_PACKET_SOCKET, "socket(AF_PACKET) refused");
    assert_failure_exit_is_clean(FAIL_IGNORE_OUTGOING, "PACKET_IGNORE_OUTGOING refused");
    assert_failure_exit_is_clean(FAIL_TPACKET_RING, "no TPACKET_V2 ring available");
    assert_failure_exit_is_clean(FAIL_PACKET_BIND, "bind to the interface refused");
    assert_failure_exit_is_clean(FAIL_UDP_GUARD, "UDP guard port unavailable");
}

/*
 * A failed init reports which syscall refused and why, as a negative errno, so
 * the daemon can tell an operator "the raw socket needs CAP_NET_RAW" instead of
 * a bare 500 (stem#1231). The errno must be saved before the cleanup, whose
 * close() would otherwise overwrite it.
 */
static void assert_failure_reports_errno(fail_point_t where, int want, const char *what)
{
    fixture_reset();
    g_fail = where;

    int rc = packet_platform_init(&g_rctx, &g_wctx);
    g_fail = FAIL_NONE;

    printf("  %s\n", what);
    run_reflector_stop_cleanup_loop();

    ASSERT_EQ(-want, rc);
}

TEST(init_failure_exits_report_the_syscall_errno)
{
    assert_failure_reports_errno(FAIL_PACKET_SOCKET, EPERM, "socket(AF_PACKET) refused");
    assert_failure_reports_errno(FAIL_IGNORE_OUTGOING, ENOPROTOOPT,
                                 "PACKET_IGNORE_OUTGOING refused");
    assert_failure_reports_errno(FAIL_TPACKET_RING, EINVAL, "no TPACKET_V2 ring available");
    assert_failure_reports_errno(FAIL_PACKET_BIND, ENODEV, "bind to the interface refused");
}

/*
 * The guard socket is only opened for worker 0 under a signature filter that
 * reflects UDP, and an unset port there is a configuration error, not a
 * syscall failure — so it is the one exit reached with no injection at all.
 */
TEST(missing_guard_port_is_a_clean_failure)
{
    fixture_reset();
    g_config.ito_port      = 0;
    g_rctx.config.ito_port = 0;

    int rc = packet_platform_init(&g_rctx, &g_wctx);

    const void *published = g_wctx.pctx;
    run_reflector_stop_cleanup_loop();

    ASSERT_TRUE(rc < 0);
    ASSERT_NULL(published);
}

TEST(successful_init_publishes_a_context_that_cleanup_releases)
{
    fixture_reset();

    int rc = packet_platform_init(&g_rctx, &g_wctx);

    ASSERT_EQ(0, rc);
    ASSERT_NOT_NULL(g_wctx.pctx);

    packet_platform_cleanup(&g_wctx);
    ASSERT_NULL(g_wctx.pctx);

    /* Idempotent: the same loop runs again on a reflector that already stopped. */
    run_reflector_stop_cleanup_loop();
}

/*
 * The RX ring is TPACKET_V2, which hands each frame over as it lands. A V3
 * block waits for its retire timer at test rates, and every frame reflected
 * through it carried that wait into the delay the test master measured
 * (stem#1681).
 */
TEST(rx_ring_publishes_each_frame_as_it_lands)
{
    fixture_reset();

    int rc = packet_platform_init(&g_rctx, &g_wctx);
    packet_platform_cleanup(&g_wctx);

    ASSERT_EQ(0, rc);
    ASSERT_EQ(1, g_version_count);
    ASSERT_EQ(TPACKET_V2, g_versions[0]);
}

/*
 * The kernel truncates a packet longer than its ring frame, and the reflector
 * then had nothing whole to reflect: a 9000-byte MTU link got no replies at all
 * (D-STEM-106). The frame holds the TPACKET2 header, the MAC header with two
 * VLAN tags and the MTU; whole frames fill each page-aligned block, and the
 * kernel requires tp_frame_nr to equal frames per block times blocks.
 */
static void assert_ring_holds_mtu(int mtu, uint32_t want_frame)
{
    fixture_reset();
    g_rctx.config.mtu = mtu;

    int rc = packet_platform_init(&g_rctx, &g_wctx);
    packet_platform_cleanup(&g_wctx);

    printf("  MTU %d\n", mtu);
    ASSERT_EQ(0, rc);
    ASSERT_EQ(want_frame, g_ring.tp_frame_size);
    ASSERT_TRUE(g_ring.tp_frame_size >=
                TPACKET_ALIGN(TPACKET2_HDRLEN + 14 + 8) + (uint32_t)(mtu > 0 ? mtu : 1500));
    ASSERT_EQ(0u, g_ring.tp_frame_size % TPACKET_ALIGNMENT);
    ASSERT_EQ(0u, g_ring.tp_block_size % 4096);
    ASSERT_TRUE(g_ring.tp_block_size >= g_ring.tp_frame_size);
    ASSERT_EQ((g_ring.tp_block_size / g_ring.tp_frame_size) * g_ring.tp_block_nr,
              g_ring.tp_frame_nr);
}

TEST(rx_ring_frames_hold_the_interface_mtu)
{
    /* A standard MTU keeps the ring the D-STEM-103 lab runs measured. */
    assert_ring_holds_mtu(0, 2048);
    assert_ring_holds_mtu(1500, 2048);
    ASSERT_EQ(4096u, g_ring.tp_frame_nr);
    ASSERT_EQ(262144u, g_ring.tp_block_size);

    assert_ring_holds_mtu(9000, 9088);
    assert_ring_holds_mtu(9216, 9296);
    /* Loopback, the largest MTU Linux allows. */
    assert_ring_holds_mtu(65536, 65616);
}

/* The kernel hands over a received frame without its VLAN tag, which it says beside
 * it. The reflector puts it back, or its answer would leave the VLAN. */
TEST(a_received_vlan_tag_is_put_back)
{
    static const struct {
        struct tpacket_auxdata aux;
        uint32_t               len;
        uint8_t                tag[4];
    } cases[] = {
        {{.tp_status = TP_STATUS_USER}, 64, {0}},
        /* Priority 0 in VLAN 0 is a tag too. */
        {{.tp_status = TP_STATUS_VLAN_VALID}, 68, {0x81, 0x00, 0x00, 0x00}},
        {{.tp_status    = TP_STATUS_VLAN_VALID | TP_STATUS_VLAN_TPID_VALID,
          .tp_vlan_tci  = 0xa064,
          .tp_vlan_tpid = 0x88a8},
         68,
         {0x88, 0xa8, 0xa0, 0x64}},
    };
    fixture_reset();
    ASSERT_EQ(0, packet_platform_init(&g_rctx, &g_wctx));
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        packet_t pkt = {0};
        g_aux        = cases[i].aux;
        ASSERT_EQ(1, packet_platform_recv_batch(&g_wctx, &pkt, BATCH_SIZE));
        ASSERT_EQ(cases[i].len, pkt.len);
        const uint32_t added = cases[i].len - 64;
        ASSERT_MEM_EQ(cases[i].tag, pkt.data + 12, added);
        for (uint8_t b = 0; b < 64; b++) {
            ASSERT_EQ(b, pkt.data[b < 12 ? b : b + added]);
        }
    }
    packet_platform_cleanup(&g_wctx);
}

int main(void)
{
    TEST_SUITE("AF_PACKET worker init (stem#1228)");
    RUN_TEST(a_received_vlan_tag_is_put_back);
    RUN_TEST(init_failure_exits_leave_no_dangling_context);
    RUN_TEST(init_failure_exits_report_the_syscall_errno);
    RUN_TEST(missing_guard_port_is_a_clean_failure);
    RUN_TEST(successful_init_publishes_a_context_that_cleanup_releases);
    RUN_TEST(rx_ring_publishes_each_frame_as_it_lands);
    RUN_TEST(rx_ring_frames_hold_the_interface_mtu);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
