/*
 * test_link_speed.c - a test needs the speed of its link (D-STEM-166)
 *
 * Where a driver reported no speed, the test master took 10 Gbps, and a slower
 * link was offered several times what it carries. The driver of lo reports none.
 */

#include <errno.h>
#include <stdarg.h>

#include <linux/ethtool.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/syscall.h>

#include <net/if.h>
#include <unistd.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"
#include "test_framework.h"

static bool link_is_down;
static int  closed_twice;

/* A driver answers for a link that is down, but knows no speed. */
int ioctl(int fd, unsigned long request, ...)
{
    va_list args;
    va_start(args, request);
    void *argument = va_arg(args, void *);
    va_end(args);
    if (link_is_down && request == SIOCETHTOOL) {
        struct ethtool_cmd *cmd = (void *)((struct ifreq *)argument)->ifr_data;
        ethtool_cmd_speed_set(cmd, (uint32_t)SPEED_UNKNOWN);
        return 0;
    }
    return (int)syscall(SYS_ioctl, fd, request, argument);
}

int close(int fd)
{
    const int ret = (int)syscall(SYS_close, fd);
    closed_twice += ret != 0 && errno == EBADF;
    return ret;
}

static int configure(rfc2544_ctx_t *ctx, uint64_t line_rate)
{
    rfc2544_config_t config;
    rfc2544_default_config(&config);
    snprintf(config.interface, sizeof(config.interface), "lo");
    config.line_rate = line_rate;
    return rfc2544_configure(ctx, &config);
}

TEST(an_unknown_speed_is_refused)
{
    ASSERT_EQ(0, rfc2544_get_line_rate("lo"));

    rfc2544_ctx_t *ctx = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    const int      ret  = configure(ctx, 0);
    const uint64_t rate = ctx->line_rate;
    rfc2544_cleanup(ctx);

    ASSERT_EQ(-EINVAL, ret);
    ASSERT_EQ(0, rate);
}

TEST(a_given_speed_is_the_one_used)
{
    rfc2544_ctx_t *ctx = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    const int      ret  = configure(ctx, 50000000);
    const uint64_t rate = ctx->line_rate;
    rfc2544_cleanup(ctx);

    ASSERT_EQ(0, ret);
    ASSERT_EQ(50000000, rate);
}

/* Another thread may have opened the same descriptor by the second close (D-STEM-205). */
TEST(a_link_that_is_down_closes_its_socket_once)
{
    link_is_down        = true;
    closed_twice        = 0;
    const uint64_t rate = rfc2544_get_line_rate("lo");
    link_is_down        = false;

    ASSERT_EQ(0, rate);
    ASSERT_EQ(0, closed_twice);
}

int main(void)
{
    TEST_SUITE("Link speed (D-STEM-166)");
    RUN_TEST(an_unknown_speed_is_refused);
    RUN_TEST(a_given_speed_is_the_one_used);
    RUN_TEST(a_link_that_is_down_closes_its_socket_once);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
