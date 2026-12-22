/*
 * test_mef_delay_range.c - MEF is judged on frame delay range, not max - min
 * (D-STEM-139)
 *
 * MEF 48.1 takes the frame delay range as a percentile of delay minus the
 * minimum; Stem uses the 99.9th. A path that is late with fewer than one frame
 * in a thousand meets the limit, one that is late with more does not, and the
 * late frames show in the maximum delay either way.
 */

#include "fake_platform.h"

#define ON_TIME_NS 100000ULL
#define LATE_NS    50000000ULL
#define LIMIT_US   10000.0

static uint32_t late_every;

static int skewed_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    for (int i = 0; i < count && fake_echoed_count < FAKE_ECHO_DEPTH; i++) {
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        const bool late = pkts[i].seq_num % late_every == late_every / 2;
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data      = copy,
                       .len       = pkts[i].len,
                       .timestamp = pkts[i].timestamp + (late ? LATE_NS : ON_TIME_NS)};
    }
    return count;
}

static const struct platform_ops skewed_ops = {
    .name             = "skewed",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = skewed_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static int run(uint32_t one_in, bool want)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform = &skewed_ops;
    late_every    = one_in;

    mef_config_t config;
    mef_default_config(&config);
    config.bw_profile.cir_kbps    = 100000;
    config.perf_test_duration_sec = 1;
    config.sla.mfd_threshold_us   = LIMIT_US;
    config.sla.fdr_threshold_us   = LIMIT_US;
    config.sla.flr_threshold_pct  = 100.0;
    config.sla.availability_pct   = 0.0;

    mef_perf_result_t result;
    const int         ret = mef_perf_test(ctx, &config, &result);
    fprintf(stderr, "one frame in %u late: %llu timed, FDR %.1f us, max %.1f us, passed=%d\n",
            one_in, (unsigned long long)result.frames_timed, result.fdr_us, result.fd_max_us,
            result.overall_passed);
    rfc2544_cleanup(ctx);

    if (ret < 0 || result.frames_timed < one_in || result.fd_max_us < LATE_NS / 1000.0) {
        fprintf(stderr, "FAIL: the run did not time a late frame\n");
        return 1;
    }
    if (result.fdr_passed != want || result.overall_passed != want) {
        fprintf(stderr, "FAIL: one frame in %u late: want passed=%d\n", one_in, want);
        return 1;
    }
    return 0;
}

int main(void)
{
    const int failures = run(2000, true) + run(200, false);
    return failures > 0 ? 1 : 0;
}
