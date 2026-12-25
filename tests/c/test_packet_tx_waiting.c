/*
 * test_packet_tx_waiting.c - what the AF_PACKET sender learns of the frames its card
 * still has, and what asking costs (stem#2726)
 *
 * The kernel says how many bytes it holds for the socket, in its own buffer sizes, so the
 * sender looks before and after its first frames. Some drivers, veth among them, let go
 * of a frame at once: nothing is ever held, and looking at every frame halved the highest
 * rate. The kernel's answers are the test's own; AF_PACKET itself needs CAP_NET_RAW.
 */

#include <errno.h>
#include <stdarg.h>

#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/socket.h>

#include "fake_platform.h"
#include "test_framework.h"

#define FRAMES         10000U
#define KERNEL_CHARGE  768U /* What the kernel counts for one small frame */
#define FRAME_LEN      60U
#define ON_WIRE        84U  /* With the check sequence, the preamble and the gap */
#define MOST_QUESTIONS 128U

static bool     holds; /* The card keeps what it is sent */
static uint32_t held, questions;

int     __real_socket(int domain, int type, int protocol);
int     __wrap_socket(int domain, int type, int protocol);
int     __wrap_bind(int fd, const struct sockaddr *addr, socklen_t len);
int     __wrap_setsockopt(int fd, int level, int name, const void *val, socklen_t len);
int     __wrap_ioctl(int fd, unsigned long request, ...);
ssize_t __wrap_sendto(int fd, const void *buf, size_t len, int flags, const struct sockaddr *to,
                      socklen_t to_len);

int __wrap_socket(int domain, int type, int protocol)
{
    (void)domain;
    (void)type;
    (void)protocol;
    return __real_socket(AF_INET, SOCK_DGRAM, 0);
}

int __wrap_bind(int fd, const struct sockaddr *addr, socklen_t len)
{
    (void)fd;
    (void)addr;
    (void)len;
    return 0;
}

int __wrap_setsockopt(int fd, int level, int name, const void *val, socklen_t len)
{
    (void)fd;
    (void)level;
    (void)name;
    (void)val;
    (void)len;
    return 0;
}

int __wrap_ioctl(int fd, unsigned long request, ...)
{
    (void)fd;
    if (request == SIOCOUTQ) {
        va_list args;
        va_start(args, request);
        *va_arg(args, int *) = (int)held;
        va_end(args);
        questions++;
    }
    return 0;
}

ssize_t __wrap_sendto(int fd, const void *buf, size_t len, int flags, const struct sockaddr *to,
                      socklen_t to_len)
{
    (void)fd;
    (void)buf;
    (void)flags;
    (void)to;
    (void)to_len;
    held += holds ? KERNEL_CHARGE : 0;
    return (ssize_t)len;
}

const void *get_dataplane_packet_platform_ops(void);

static rfc2544_ctx_t *open_sender(const struct platform_ops *ops, bool card_holds)
{
    rfc2544_ctx_t *ctx = fake_context(false);
    if (!ctx || ops->init(ctx, &ctx->workers[0]) < 0) {
        abort();
    }
    holds     = card_holds;
    held      = 0;
    questions = 0;
    return ctx;
}

static void close_sender(const struct platform_ops *ops, rfc2544_ctx_t *ctx)
{
    ops->cleanup(&ctx->workers[0]);
    rfc2544_cleanup(ctx);
}

static uint32_t send_frames(const struct platform_ops *ops, rfc2544_ctx_t *ctx, uint32_t count)
{
    uint8_t  data[FRAME_LEN] = {0};
    packet_t pkt             = {.data = data, .len = sizeof(data)};
    uint32_t sent            = 0;
    while (sent < count && ops->send_batch(&ctx->workers[0], &pkt, 1) == 1) {
        sent++;
    }
    return sent;
}

TEST(a_driver_that_lets_go_at_once_is_not_asked_forever)
{
    const struct platform_ops *ops = get_dataplane_packet_platform_ops();
    rfc2544_ctx_t             *ctx = open_sender(ops, false);
    ASSERT_EQ(FRAMES, send_frames(ops, ctx, FRAMES));
    ASSERT_LE(questions, MOST_QUESTIONS);
    ASSERT_EQ(0, ops->tx_waiting(&ctx->workers[0]));
    close_sender(ops, ctx);
}

TEST(frames_the_card_still_has_are_counted)
{
    const struct platform_ops *ops = get_dataplane_packet_platform_ops();
    rfc2544_ctx_t             *ctx = open_sender(ops, true);
    ASSERT_EQ(100, send_frames(ops, ctx, 100));
    ASSERT_LE(questions, MOST_QUESTIONS);
    ASSERT_EQ(100ULL * ON_WIRE, ops->tx_waiting(&ctx->workers[0]));
    held = 7 * KERNEL_CHARGE;
    ASSERT_EQ(7ULL * ON_WIRE, ops->tx_waiting(&ctx->workers[0]));
    held = 0;
    ASSERT_EQ(0, ops->tx_waiting(&ctx->workers[0]));
    close_sender(ops, ctx);
}

/* A card that is quick at first shows its frames only later, within the tries. */
TEST(a_card_that_fills_up_later_is_still_measured)
{
    const struct platform_ops *ops = get_dataplane_packet_platform_ops();
    rfc2544_ctx_t             *ctx = open_sender(ops, false);
    ASSERT_EQ(40, send_frames(ops, ctx, 40));
    holds = true;
    ASSERT_EQ(5, send_frames(ops, ctx, 5));
    ASSERT_EQ(5ULL * ON_WIRE, ops->tx_waiting(&ctx->workers[0]));
    close_sender(ops, ctx);
}

/* Its first frames were all gone at once, so the tries are used up when frames begin to stay. */
TEST(a_card_that_shows_frames_after_the_tries_is_measured_too)
{
    const struct platform_ops *ops = get_dataplane_packet_platform_ops();
    rfc2544_ctx_t             *ctx = open_sender(ops, false);
    ASSERT_EQ(FRAMES, send_frames(ops, ctx, FRAMES));
    holds = true;
    ASSERT_EQ(192, send_frames(ops, ctx, 192));
    (void)ops->tx_waiting(&ctx->workers[0]); /* Sees frames of a size it does not know */
    ASSERT_EQ(8, send_frames(ops, ctx, 8));
    ASSERT_EQ(200ULL * ON_WIRE, ops->tx_waiting(&ctx->workers[0]));
    close_sender(ops, ctx);
}

int main(void)
{
    TEST_SUITE("AF_PACKET frames waiting at the card (stem#2726)");
    RUN_TEST(a_driver_that_lets_go_at_once_is_not_asked_forever);
    RUN_TEST(frames_the_card_still_has_are_counted);
    RUN_TEST(a_card_that_fills_up_later_is_still_measured);
    RUN_TEST(a_card_that_shows_frames_after_the_tries_is_measured_too);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
