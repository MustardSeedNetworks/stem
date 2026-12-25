/*
 * test_rfc2889_forwarding_rates.c - throughput is the rate without loss, a
 * forwarding rate is the rate frames come back at (stem#2521)
 *
 * RFC 2889 section 5.1.4 has three figures: throughput, the highest forwarding
 * rate, and the forwarding rate at maximum offered load. The test reported the
 * first under the name of the second and never ran the third. This switch drops
 * one frame in every drop_every, at any load.
 */

#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

static uint32_t drop_every; /* 0: none */

static int switch_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count; i++) {
        if (drop_every > 0 && pkts[i].seq_num % drop_every == 0) {
            continue;
        }
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp + 1000};
    }
    return count;
}

static const struct platform_ops switch_ops = {
    .name             = "switch",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = switch_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static int run(const char *name, uint32_t drop, double forwarded_share, bool has_throughput)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &switch_ops;
    ctx->line_rate = 10000000ULL;
    drop_every     = drop;

    rfc2889_config_t config;
    rfc2889_default_config(&config);
    config.frame_size         = 512;
    config.trial_duration_sec = 1;
    config.warmup_sec         = 0;

    rfc2889_fwd_result_t r;
    const int            ret = rfc2889_forwarding_test(ctx, &config, &r);
    rfc2544_cleanup(ctx);

    fprintf(stderr,
            "%-20s throughput %.0f fps, highest %.0f of %.0f offered, full load %.0f of %.0f "
            "offered\n",
            name, r.throughput_fps, r.max_forwarding_fps, r.max_forwarding_offered_fps, r.frmol_fps,
            r.frmol_offered_fps);

    if (ret < 0 || r.frmol_offered_fps <= 0 || r.max_forwarding_offered_fps <= 0) {
        fprintf(stderr, "FAIL: %s did not measure both forwarding rates\n", name);
        return 1;
    }
    if (fabs(r.frmol_fps / r.frmol_offered_fps - forwarded_share) > 0.02 ||
        fabs(r.max_forwarding_fps / r.max_forwarding_offered_fps - forwarded_share) > 0.02) {
        fprintf(stderr, "FAIL: %s: a forwarding rate is not what came back\n", name);
        return 1;
    }
    if ((r.throughput_fps > 0) != has_throughput) {
        fprintf(stderr, "FAIL: %s: wrong throughput\n", name);
        return 1;
    }
    return 0;
}

int main(void)
{
    return run("lossless switch", 0, 1.0, true) + run("drops one in four", 4, 0.75, false) > 0 ? 1
                                                                                               : 0;
}
