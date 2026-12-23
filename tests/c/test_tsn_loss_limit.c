/*
 * test_tsn_loss_limit.c - a TSN latency test that loses frames fails (stem#2519)
 *
 * Latency and jitter cover only the frames that came back, so a path that drops
 * most of them met every limit. This peer returns every frame, or drops one in
 * every drop_every; the latency and jitter limits are ones no run can miss.
 */

#include "fake_platform.h"

static uint32_t drop_every; /* 0: none */

static int dropping_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    for (int i = 0; i < count; i++) {
        if (drop_every > 0 && pkts[i].seq_num % drop_every == 0) {
            continue;
        }
        /* A full echo buffer would be loss this test did not ask for. */
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp};
    }
    return count;
}

static const struct platform_ops dropping_ops = {
    .name             = "dropping",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = dropping_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

int main(void)
{
    static const struct {
        const char *name;
        uint32_t    drop_every;
        double      max_loss_pct; /* Below 0: the default */
        bool        passes;
    } cases[] = {
        {"no loss, default limit", 0, -1, true},
        {"one frame in 1000 lost, default limit", 1000, -1, false},
        {"half lost, default limit", 2, -1, false},
        {"half lost, 40 % limit", 2, 40, false},
        {"half lost, 60 % limit", 2, 60, true},
    };

    int failures = 0;
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        rfc2544_ctx_t *ctx = fake_context(true);
        if (!ctx) {
            abort();
        }
        ctx->platform = &dropping_ops;
        drop_every    = cases[i].drop_every;

        tsn_config_t config;
        tsn_default_config(&config);
        config.duration_sec    = 1;
        config.warmup_sec      = 0;
        config.max_latency_ns  = UINT32_MAX;
        config.max_mean_dev_ns = UINT32_MAX;
        if (cases[i].max_loss_pct >= 0) {
            config.max_loss_pct = cases[i].max_loss_pct;
        }

        tsn_latency_result_t result;
        const int            ret = tsn_latency_test(ctx, &config, &result);
        fprintf(stderr, "%-38s loss=%.4f%% latency=%d jitter=%d loss=%d overall=%d\n",
                cases[i].name, result.loss_pct, result.latency_passed, result.mean_dev_passed,
                result.loss_passed, result.overall_passed);
        if (ret < 0 || !result.latency_passed || !result.mean_dev_passed ||
            result.loss_passed != cases[i].passes || result.overall_passed != cases[i].passes) {
            fprintf(stderr, "FAIL: %s: want passed=%d\n", cases[i].name, cases[i].passes);
            failures++;
        }
        rfc2544_cleanup(ctx);
    }
    return failures > 0 ? 1 : 0;
}
