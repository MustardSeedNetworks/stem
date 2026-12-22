/**
 * @file tsn.c
 * @brief Round-trip latency, mean deviation and frame loss against TSN limits
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 *
 * Gate times and clock synchronization are not measured here (D-STEM-135):
 * a round trip through a reflector shows neither.
 */

#include <errno.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define TSN_DEFAULT_DURATION_SEC 30
#define TSN_DEFAULT_WARMUP_SEC   2
#define TSN_OFFERED_LOAD_PCT     50.0

void tsn_default_config(tsn_config_t *config)
{
    if (!config) {
        return;
    }

    *config = (tsn_config_t){
        .duration_sec    = TSN_DEFAULT_DURATION_SEC,
        .warmup_sec      = TSN_DEFAULT_WARMUP_SEC,
        .frame_size      = 128,
        .max_latency_ns  = 1000000, /* 1 ms */
        .max_mean_dev_ns = 100000,  /* 100 us */
        .max_loss_pct    = 0.0,
    };
}

int tsn_latency_test(rfc2544_ctx_t *ctx, const tsn_config_t *config, tsn_latency_result_t *result)
{
    if (!ctx || !config || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    rfc2544_log(LOG_INFO, "=== TSN Round-Trip Latency Test ===");

    ctx->config.measure_latency = true;

    trial_result_t trial;
    int ret = run_trial_custom(ctx, config->frame_size, TSN_OFFERED_LOAD_PCT, config->duration_sec,
                               config->warmup_sec, TSN_SIGNATURE, 0, &trial);

    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Latency trial failed: %d", ret);
        return ret;
    }

    result->samples              = trial.latency.count;
    result->untimed              = trial.latency.untimed;
    result->percentile_error_pct = trial.latency.percentile_error_pct;
    result->latency_min_ns       = trial.latency.min_ns;
    result->latency_avg_ns       = trial.latency.avg_ns;
    result->latency_max_ns       = trial.latency.max_ns;
    result->latency_99_ns        = trial.latency.p99_ns;
    result->latency_999_ns       = trial.latency.p999_ns;
    result->mean_dev_ns          = trial.latency.mean_dev_ns;

    /* Latency at a lower load says nothing about latency at this one. */
    const double max_pps     = (double)calc_max_pps(ctx->line_rate, config->frame_size);
    result->target_load_pct  = TSN_OFFERED_LOAD_PCT;
    result->offered_load_pct = max_pps > 0 ? 100.0 * trial.achieved_pps / max_pps : 0.0;
    result->generator_limited =
        result->offered_load_pct < TSN_OFFERED_LOAD_PCT * (1.0 - SERVICE_RATE_TOLERANCE);

    result->frames_tx = trial.packets_sent;
    result->frames_rx = trial.packets_recv;
    result->loss_pct  = trial.loss_pct;

    /* Check against thresholds, which zero latency for want of a sample would
     * meet (#2494) */
    bool measured           = result->samples > 0 && result->untimed == 0;
    result->latency_passed  = measured && result->latency_max_ns <= config->max_latency_ns;
    result->mean_dev_passed = measured && result->mean_dev_ns <= config->max_mean_dev_ns;
    /* The delay limits cover only the frames that came back (stem#2519). */
    result->loss_passed = result->frames_tx > 0 && result->loss_pct <= config->max_loss_pct;
    result->overall_passed =
        result->latency_passed && result->mean_dev_passed && result->loss_passed;
    const host_delay_t *host = &trial.host_delay;
    result->host_explains =
        !result->overall_passed && measured &&
        host_explains_delay(result->latency_max_ns / 1e6, trial.latency.min_ns / 1e6,
                            config->max_latency_ns / 1e6, host->most_ms, host) &&
        /* The mean moves too, so a deviation from it can grow by twice as much. */
        host_explains(result->mean_dev_ns / 1e6, config->max_mean_dev_ns / 1e6,
                      2 * host->mean_ms) &&
        host_explains(result->loss_pct, config->max_loss_pct,
                      host_loss_pct(trial.host_frames, trial.packets_sent));

    rfc2544_log(LOG_INFO, "Latency: min=%.1f, avg=%.1f, max=%.1f, p99=%.1f ns",
                result->latency_min_ns, result->latency_avg_ns, result->latency_max_ns,
                result->latency_99_ns);
    rfc2544_log(LOG_INFO, "Mean deviation: %.1f ns", result->mean_dev_ns);
    rfc2544_log(LOG_INFO, "Loss: %.4f%% (%lu of %lu frames came back)", result->loss_pct,
                result->frames_rx, result->frames_tx);
    rfc2544_log(LOG_INFO, "Latency: %s, Mean deviation: %s, Loss: %s",
                result->latency_passed ? "PASS" : "FAIL", result->mean_dev_passed ? "PASS" : "FAIL",
                result->loss_passed ? "PASS" : "FAIL");

    return 0;
}
