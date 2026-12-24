/*
 * pathcheck.c - path checks with UDP frames the size of a TCP segment
 *
 * These borrow formulas from RFC 6349 but are not its test, which needs a
 * stateful TCP stack at both ends (section 3). They measure what the path does
 * with the frames and judge that against the operator's limits (D-STEM-133).
 */

#include <errno.h>
#include <math.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define PATHCHECK_RATE_WARMUP_SEC  2
#define PATHCHECK_RTT_DURATION_SEC 5
#define PATHCHECK_RTT_WARMUP_SEC   1
/* Light enough not to queue behind itself, so the RTT is the path's own. */
#define PATHCHECK_RTT_LOAD_SHARE 0.1

#define TCPIP_HEADER_LEN 40 /* IPv4 and TCP, no options */
#define ETH_OVERHEAD_LEN 18 /* Ethernet header and FCS */
#define ETH_GAP_LEN      20 /* Preamble, SFD and inter-frame gap */

void pathcheck_default_config(pathcheck_config_t *config)
{
    if (!config) {
        return;
    }

    *config = (pathcheck_config_t){
        .target_rate_mbps  = 100.0,
        .min_rtt_ms        = 0.0,
        .max_rtt_ms        = 100.0,
        .rwnd_size         = 65535,
        .test_duration_sec = 30,
        .parallel_streams  = 1,
        .mss               = 1460,
    };
}

static uint32_t segment_frame_size(const pathcheck_config_t *config)
{
    return config->mss + TCPIP_HEADER_LEN + ETH_OVERHEAD_LEN;
}

/* Segment payload the line carries flat out (RFC 6349 section 4.1.1). */
static double line_payload_mbps(const rfc2544_ctx_t *ctx, const pathcheck_config_t *config)
{
    const double wire_bytes = segment_frame_size(config) + ETH_GAP_LEN;
    return (double)ctx->line_rate / 1e6 * config->mss / wire_bytes;
}

/* The payload rate to reach: the operator's, or what the line carries for 0. */
static double target_mbps(const rfc2544_ctx_t *ctx, const pathcheck_config_t *config)
{
    return config->target_rate_mbps > 0.0 ? config->target_rate_mbps
                                          : line_payload_mbps(ctx, config);
}

/* The load, in percent of line rate, that offers a share of the target. */
static double load_pct(const rfc2544_ctx_t *ctx, const pathcheck_config_t *config, double share)
{
    const double pct = 100.0 * share * target_mbps(ctx, config) / line_payload_mbps(ctx, config);
    return pct < 100.0 ? pct : 100.0;
}

int pathcheck_rtt_test(rfc2544_ctx_t *ctx, const pathcheck_config_t *config, pathcheck_rtt_t *path)
{
    if (!ctx || !config || !path || config->mss == 0 || ctx->line_rate == 0) {
        return -EINVAL;
    }

    memset(path, 0, sizeof(*path));

    rfc2544_log(LOG_INFO, "=== Path RTT Check (UDP) ===");

    ctx->config.measure_latency = true;

    trial_result_t trial;
    int            ret =
        run_trial(ctx, segment_frame_size(config), load_pct(ctx, config, PATHCHECK_RTT_LOAD_SHARE),
                  PATHCHECK_RTT_DURATION_SEC, PATHCHECK_RTT_WARMUP_SEC, &trial);
    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "RTT trial failed: %d", ret);
        return ret;
    }

    path->frames_tx   = trial.packets_sent;
    path->rtt_samples = trial.latency.count;
    path->untimed     = trial.latency.untimed;
    if (path->rtt_samples == 0) {
        rfc2544_log(LOG_ERROR, "No frame came back: the path RTT was not measured");
        return 0;
    }

    path->packet_bytes = config->mss + TCPIP_HEADER_LEN;
    path->rtt_min_ms   = trial.latency.min_ns / 1e6;
    path->rtt_avg_ms   = trial.latency.avg_ns / 1e6;
    path->rtt_max_ms   = trial.latency.max_ns / 1e6;

    /* The minimum is the baseline RTT (section 3.2.1), and the window that fills
     * the path is the target rate for that long (section 3.3.1). */
    path->bdp_bytes = (uint64_t)(target_mbps(ctx, config) * 1e6 * path->rtt_min_ms / 1e3 / 8.0);
    path->min_rtt_passed = path->untimed == 0 && path->rtt_min_ms >= config->min_rtt_ms;
    path->max_rtt_passed = path->untimed == 0 && path->rtt_min_ms <= config->max_rtt_ms;
    path->rtt_passed     = path->min_rtt_passed && path->max_rtt_passed;

    rfc2544_log(LOG_INFO, "RTT: min=%.3f, avg=%.3f, max=%.3f ms - %s", path->rtt_min_ms,
                path->rtt_avg_ms, path->rtt_max_ms, path->rtt_passed ? "PASS" : "FAIL");
    return 0;
}

int pathcheck_throughput_test(rfc2544_ctx_t *ctx, const pathcheck_config_t *config,
                              pathcheck_result_t *result)
{
    if (!ctx || !config || !result || config->rwnd_size == 0 || config->parallel_streams == 0) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    int ret = pathcheck_rtt_test(ctx, config, &result->path);
    if (ret < 0 || result->path.rtt_samples == 0) {
        return ret;
    }

    rfc2544_log(LOG_INFO, "=== Path Throughput Check (UDP) ===");

    trial_result_t trial;
    ret = run_trial(ctx, segment_frame_size(config), load_pct(ctx, config, 1.0),
                    config->test_duration_sec, PATHCHECK_RATE_WARMUP_SEC, &trial);
    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Rate trial failed: %d", ret);
        return ret;
    }

    const double payload_bits = config->mss * 8.0;
    const double enough       = PATHCHECK_MIN_THROUGHPUT_PCT / 100.0;
    const double baseline_ms  = result->path.rtt_min_ms;

    result->target_rate_mbps = target_mbps(ctx, config);
    result->frames_tx        = trial.packets_sent;
    result->frames_rx        = trial.packets_recv;
    result->delivery_pct     = trial.packets_sent > 0 ? 100.0 - trial.loss_pct : 0.0;
    result->test_duration_ms = (uint32_t)(trial.elapsed_sec * 1000);
    if (trial.elapsed_sec > 0) {
        const double mbps_per_frame = payload_bits / trial.elapsed_sec / 1e6;
        result->offered_rate_mbps   = (double)trial.packets_sent * mbps_per_frame;
        result->delivered_rate_mbps = (double)trial.packets_recv * mbps_per_frame;
    }

    /* A sender may have one window per connection in flight for each round trip
     * (section 3.3.1). A path too fast to time sets no limit. */
    if (baseline_ms > 0) {
        result->window_limit_mbps =
            (double)config->rwnd_size * config->parallel_streams * 8.0 / (baseline_ms / 1e3) / 1e6;
        if (trial.latency.count > 0) {
            result->loaded_rtt_avg_ms = trial.latency.avg_ns / 1e6;
            result->rtt_rise_pct = 100.0 * (result->loaded_rtt_avg_ms - baseline_ms) / baseline_ms;
        }
    }
    result->path.rtt_samples += trial.latency.count;
    result->path.untimed += trial.latency.untimed;

    /* The test master could not offer what the path is judged against. */
    result->generator_limited = result->offered_rate_mbps < result->target_rate_mbps * enough;

    result->rate_passed = result->delivered_rate_mbps >= result->target_rate_mbps * enough;
    result->window_passed =
        baseline_ms <= 0 || result->window_limit_mbps >= result->target_rate_mbps * enough;
    result->delivery_passed = result->delivery_pct >= PATHCHECK_MIN_DELIVERY_PCT;
    result->passed = result->path.rtt_passed && result->path.untimed == 0 && result->rate_passed &&
                     result->window_passed && result->delivery_passed;
    const double host_pct = host_loss_pct(trial.host_frames, trial.packets_sent);
    result->host_explains =
        !result->passed && result->path.rtt_passed && result->path.untimed == 0 &&
        result->window_passed && trial.packets_recv > 0 &&
        result->delivery_pct + host_pct >= PATHCHECK_MIN_DELIVERY_PCT &&
        result->delivered_rate_mbps + result->offered_rate_mbps * host_pct / 100.0 +
                fmax(result->target_rate_mbps - result->offered_rate_mbps, 0) >=
            result->target_rate_mbps * enough;

    rfc2544_log(LOG_INFO, "Delivered %.2f of %.2f Mbps (offered %.2f): %s",
                result->delivered_rate_mbps, result->target_rate_mbps, result->offered_rate_mbps,
                result->rate_passed ? "PASS" : "FAIL");
    rfc2544_log(LOG_INFO, "Window allows %.2f Mbps: %s", result->window_limit_mbps,
                result->window_passed ? "PASS" : "FAIL");
    rfc2544_log(LOG_INFO, "Frames delivered: %.2f%%: %s", result->delivery_pct,
                result->delivery_passed ? "PASS" : "FAIL");
    rfc2544_log(LOG_INFO, "Result: %s", result->passed ? "PASS" : "FAIL");

    return 0;
}
