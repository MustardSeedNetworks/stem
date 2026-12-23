/*
 * probe.c - round-trip delay and loss of UDP probes at a steady interval
 *
 * These are UDP frames that Stem's reflector returns. They are not Ethernet OAM
 * (ITU-T G.8013/Y.1731): nothing here can talk to a MEP (D-STEM-147).
 */

#include <errno.h>
#include <inttypes.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define PROBE_STREAM_ID 1

void probe_default_config(probe_config_t *config)
{
    if (!config) {
        return;
    }
    *config = (probe_config_t){.frame_size = 128, .count = 10, .interval_ms = 100};
}

int probe_test(rfc2544_ctx_t *ctx, const probe_config_t *config, probe_result_t *result)
{
    if (!ctx || !config || !result || config->interval_ms == 0 ||
        config->frame_size < EXTENDED_MIN_FRAME_SIZE) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    rfc2544_log(LOG_INFO,
                "=== UDP Probe: %u frames of %u bytes, one every %u ms ===", config->count,
                config->frame_size, config->interval_ms);

    ctx->config.measure_latency = true;

    trial_result_t trial;
    int ret = run_probe_trial(ctx, config->frame_size, config->count, config->interval_ms,
                              Y1731_SIGNATURE, PROBE_STREAM_ID, &trial);
    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Probe trial failed: %d", ret);
        return ret;
    }

    result->frames_sent     = trial.packets_sent;
    result->frames_received = trial.packets_recv;
    result->loss_pct        = trial.loss_pct;
    result->rtt_samples     = trial.latency.count;
    result->untimed         = trial.latency.untimed;
    result->rtt_min_us      = trial.latency.min_ns / 1000.0;
    result->rtt_avg_us      = trial.latency.avg_ns / 1000.0;
    result->rtt_max_us      = trial.latency.max_ns / 1000.0;

    rfc2544_log(LOG_INFO,
                "%" PRIu64 " of %" PRIu64 " returned; RTT min=%.1f, avg=%.1f, max=%.1f us",
                result->frames_received, result->frames_sent, result->rtt_min_us,
                result->rtt_avg_us, result->rtt_max_us);
    return 0;
}
