/*
 * test_link_speed.c - a test needs the speed of its link (D-STEM-166)
 *
 * Where a driver reported no speed, the test master took 10 Gbps, and a slower
 * link was offered several times what it carries. The driver of lo reports none.
 */

#include <errno.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"
#include "test_framework.h"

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

int main(void)
{
    TEST_SUITE("Link speed (D-STEM-166)");
    RUN_TEST(an_unknown_speed_is_refused);
    RUN_TEST(a_given_speed_is_the_one_used);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
