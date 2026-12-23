/*
 * test_xdp_platform_init.c - the test master's AF_XDP init refuses a jumbo MTU
 * (D-STEM-108)
 *
 * RFC 2544 sends 9000-byte frames and a UMEM frame is one page, so a jumbo
 * trial over AF_XDP copied each frame past its UMEM frame and counted as sent
 * frames that never left. On a link whose MTU does not fit one frame the init
 * must stop before anything is loaded, name the MTU step, and the ladder must
 * reach AF_PACKET, whose 64 KiB receive buffer holds a jumbo frame. Loopback's
 * 65536-byte MTU is such a link.
 *
 * Reaching the MTU step needs the AF_XDP capabilities, and AF_PACKET needs
 * CAP_NET_RAW, so an unprivileged run checks the MTU read only; `sudo make
 * c-test` runs the ladder too.
 */

#include <errno.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"
#include "stem_netif.h"
#include "stem_xdp_caps.h"
#include "test_framework.h"

TEST(interface_mtu_reads_the_link)
{
    ASSERT_TRUE(stem_interface_mtu("lo") > 0);
    ASSERT_EQ(-ENODEV, stem_interface_mtu("stemnosuch0"));
}

TEST(jumbo_mtu_falls_back_to_af_packet)
{
    int mtu = stem_interface_mtu("lo");
    printf("  lo MTU %d\n", mtu);
    ASSERT_TRUE(!stem_xdp_mtu_fits(4096, mtu));

    rfc2544_ctx_t *ctx = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    rfc2544_config_t config;
    rfc2544_default_config(&config);
    snprintf(config.interface, sizeof(config.interface), "lo");
    config.frame_size = FRAME_SIZE_9000;
    /* The driver of lo reports no speed, and nothing is paced against a guess. */
    ASSERT_EQ(-EINVAL, rfc2544_configure(ctx, &config));
    config.line_rate = 10000000000ULL;

    const uint8_t mac[6] = {0};
    const uint8_t ip[4]  = {127, 0, 0, 1};
    int           ret    = rfc2544_configure(ctx, &config);
    if (ret == 0) {
        /* AF_XDP needs a source port to steer the replies by. */
        ret = rfc2544_set_peer(ctx, mac, ip, ip, 49152, 3842);
    }
    if (ret == 0) {
        ret = rfc2544_prepare_platform(ctx);
    }
    stem_packet_path_t path;
    rfc2544_get_packet_path(ctx, &path);
    rfc2544_cleanup(ctx);

    ASSERT_EQ(0, ret);
    ASSERT_EQ(STEM_PATH_AF_PACKET, path.path);
    ASSERT_EQ(STEM_XDP_STAGE_MTU, path.xdp_failure.stage);
    ASSERT_EQ(EMSGSIZE, path.xdp_failure.err);
}

int main(void)
{
    TEST_SUITE("Test master AF_XDP init (D-STEM-108)");
    RUN_TEST(interface_mtu_reads_the_link);
    if (stem_xdp_caps_check() == 0) {
        RUN_TEST(jumbo_mtu_falls_back_to_af_packet);
    } else {
        printf("not root: checking the MTU read only\n");
    }
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
