/*
 * test_latency_one_clock.c - latency is the difference of two CLOCK_MONOTONIC
 * readings, whatever clock the NIC or the kernel stamps frames with
 * (D-STEM-131)
 *
 * The AF_PACKET receive path once took its receive time from SO_TIMESTAMPING.
 * That is the NIC's own clock on a NIC that timestamps every frame, and the
 * wall clock on one that accepts the request but does not, while the generator
 * stamps each frame from CLOCK_MONOTONIC. No NIC in CI accepts the request, so
 * the syscalls are wrapped: ioctl() accepts it, sendto() keeps each frame and
 * recvmsg()/recvfrom() hand it back, recvmsg() with the timestamps such a NIC
 * produces.
 */

#include <errno.h>
#include <inttypes.h>
#include <stdarg.h>
#include <time.h>

#include <linux/if_packet.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <sys/uio.h>

#include "fake_platform.h"

const struct platform_ops *get_dataplane_packet_platform_ops(void);

typedef enum {
    NIC_REFUSES,     /* no hardware timestamping: SIOCSHWTSTAMP fails */
    NIC_STAMPS_ALL,  /* every frame carries the NIC clock's time */
    NIC_STAMPS_NONE, /* accepted, but only the kernel's wall-clock stamp comes back */
} nic_t;

static const char *const nic_names[] = {"refuses timestamping", "stamps every frame",
                                        "stamps no test frame"};

static nic_t nic;
static bool  nic_reconfigured;

#define RING_FRAMES 4096
static uint8_t  ring[RING_FRAMES][128];
static size_t   ring_len[RING_FRAMES];
static uint32_t ring_head, ring_tail;

int     __real_socket(int domain, int type, int protocol);
int     __real_setsockopt(int fd, int level, int optname, const void *val, socklen_t len);
int     __real_bind(int fd, const struct sockaddr *addr, socklen_t len);
int     __real_ioctl(int fd, unsigned long request, void *arg);
ssize_t __real_sendto(int fd, const void *buf, size_t len, int flags, const struct sockaddr *to,
                      socklen_t to_len);

/* AF_PACKET takes CAP_NET_RAW, which a CI runner does not have. */
int __wrap_socket(int domain, int type, int protocol)
{
    if (domain == AF_PACKET) {
        return __real_socket(AF_INET, SOCK_DGRAM, 0);
    }
    return __real_socket(domain, type, protocol);
}

int __wrap_bind(int fd, const struct sockaddr *addr, socklen_t len)
{
    return addr->sa_family == AF_PACKET ? 0 : __real_bind(fd, addr, len);
}

int __wrap_setsockopt(int fd, int level, int optname, const void *val, socklen_t len)
{
    return level == SOL_PACKET ? 0 : __real_setsockopt(fd, level, optname, val, len);
}

int __wrap_ioctl(int fd, unsigned long request, ...)
{
    va_list args;
    va_start(args, request);
    void *arg = va_arg(args, void *);
    va_end(args);

    if (request == SIOCSHWTSTAMP) {
        nic_reconfigured = true;
        if (nic == NIC_REFUSES) {
            errno = EOPNOTSUPP;
            return -1;
        }
        return 0;
    }
    return __real_ioctl(fd, request, arg);
}

ssize_t __wrap_sendto(int fd, const void *buf, size_t len, int flags, const struct sockaddr *to,
                      socklen_t to_len)
{
    if (!to || to->sa_family != AF_PACKET) {
        return __real_sendto(fd, buf, len, flags, to, to_len);
    }
    if (len <= sizeof(ring[0]) && ring_head - ring_tail < RING_FRAMES) {
        const uint32_t slot = ring_head++ % RING_FRAMES;
        memcpy(ring[slot], buf, len);
        ring_len[slot] = len;
    }
    return (ssize_t)len;
}

static ssize_t take_frame(void *buf, size_t size, struct sockaddr_ll *from)
{
    if (ring_tail == ring_head) {
        errno = EAGAIN;
        return -1;
    }
    const uint32_t slot = ring_tail++ % RING_FRAMES;
    const size_t   len  = ring_len[slot] < size ? ring_len[slot] : size;
    memcpy(buf, ring[slot], len);
    *from = (struct sockaddr_ll){.sll_family = AF_PACKET, .sll_pkttype = PACKET_HOST};
    return (ssize_t)len;
}

ssize_t __wrap_recvfrom(int fd, void *buf, size_t size, int flags, struct sockaddr *from,
                        socklen_t *from_len)
{
    (void)fd;
    (void)flags;
    (void)from_len;
    return take_frame(buf, size, (struct sockaddr_ll *)from);
}

ssize_t __wrap_recvmsg(int fd, struct msghdr *msg, int flags)
{
    (void)fd;
    (void)flags;
    const ssize_t len =
        take_frame(msg->msg_iov[0].iov_base, msg->msg_iov[0].iov_len, msg->msg_name);
    if (len < 0) {
        return len;
    }

    /* [0] is the kernel's wall-clock stamp, [2] the NIC's own. */
    struct timespec stamps[3] = {0};
    clock_gettime(CLOCK_REALTIME, &stamps[0]);
    if (nic == NIC_STAMPS_ALL) {
        clock_gettime(CLOCK_REALTIME, &stamps[2]);
        stamps[2].tv_sec += 37; /* a PTP clock keeps TAI */
    }
    struct cmsghdr *cmsg = CMSG_FIRSTHDR(msg);
    cmsg->cmsg_level     = SOL_SOCKET;
    cmsg->cmsg_type      = SO_TIMESTAMPING;
    cmsg->cmsg_len       = CMSG_LEN(sizeof(stamps));
    memcpy(CMSG_DATA(cmsg), stamps, sizeof(stamps));
    msg->msg_controllen = CMSG_SPACE(sizeof(stamps));
    return len;
}

/* Every frame comes straight back, so its latency is far below a second. */
static int check_latency(nic_t which)
{
    nic              = which;
    nic_reconfigured = false;
    ring_head        = 0;
    ring_tail        = 0;

    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        fprintf(stderr, "FAIL: fake context\n");
        return 1;
    }
    const struct platform_ops *ops = get_dataplane_packet_platform_ops();
    ctx->platform                  = ops;
    ctx->config.measure_latency    = true;
    if (ops->init(ctx, &ctx->workers[0]) < 0) {
        fprintf(stderr, "FAIL: AF_PACKET init\n");
        rfc2544_cleanup(ctx);
        return 1;
    }

    int            failures = 0;
    trial_result_t trial;
    const int      ret = run_trial(ctx, 64, 0.01, 1, 0, &trial);
    fprintf(stderr, "NIC that %-21s: %" PRIu64 " frames timed, latency max %.0f ns\n",
            nic_names[which], trial.latency.count, trial.latency.max_ns);
    if (ret < 0 || trial.latency.count == 0 || trial.latency.max_ns >= 1e9) {
        fprintf(stderr, "FAIL: a NIC that %s: latency is not a round trip\n", nic_names[which]);
        failures++;
    }
    /* The setting is the whole NIC's, so changing it stops a PTP daemon's. */
    if (nic_reconfigured) {
        fprintf(stderr, "FAIL: the test changed the NIC's timestamping configuration\n");
        failures++;
    }
    rfc2544_cleanup(ctx);
    return failures;
}

int main(void)
{
    int failures = 0;
    for (nic_t which = NIC_REFUSES; which <= NIC_STAMPS_NONE; which++) {
        failures += check_latency(which);
    }
    return failures > 0 ? 1 : 0;
}
