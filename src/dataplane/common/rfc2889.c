/*
 * rfc2889.c - RFC 2889 throughput and forwarding rates between two switch ports
 *
 * The test master is on one port and the reflector on the other, so each frame
 * crosses the switch twice and a loss may be on either pass. A broadcast frame
 * (section 5.10) crosses it once to every port; the paired reflector answers it
 * with a unicast frame. RFC 2889's address
 * caching (section 5.7), address learning (5.8) and congestion control (5.5)
 * tests need three or four ports and are not here (D-STEM-134).
 */

#include <errno.h>
#include <inttypes.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define RFC2889_DEFAULT_DURATION_SEC 60
#define RFC2889_DEFAULT_WARMUP_SEC   2
#define RFC2889_RESOLUTION_PCT       1.0
#define RFC2889_LATENCY_FRAMES       10
#define RFC2889_LATENCY_INTERVAL_MS  100

void rfc2889_default_config(rfc2889_config_t *config)
{
    if (!config) {
        return;
    }

    *config = (rfc2889_config_t){
        .frame_size          = 64,
        .trial_duration_sec  = RFC2889_DEFAULT_DURATION_SEC,
        .warmup_sec          = RFC2889_DEFAULT_WARMUP_SEC,
        .acceptable_loss_pct = 0.0,
    };
}

/* Run one trial, count its frames, and keep it if its forwarding rate, the rate
 * frames came back at, is the highest yet (section 5.1.4.2). */
static int forwarding_trial(rfc2544_ctx_t *ctx, const rfc2889_config_t *config, double rate_pct,
                            trial_result_t *trial, rfc2889_fwd_result_t *result)
{
    int ret = config->broadcast
                  ? run_trial_custom(ctx, config->frame_size, rate_pct, config->trial_duration_sec,
                                     config->warmup_sec, BROADCAST_SIGNATURE, 0, trial)
                  : run_trial(ctx, config->frame_size, rate_pct, config->trial_duration_sec,
                              config->warmup_sec, trial);
    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Trial failed: %d", ret);
        return ret;
    }

    result->frames_tx += trial->packets_sent;
    result->frames_rx += trial->packets_recv;

    const double forwarded_fps =
        trial->elapsed_sec > 0 ? (double)trial->packets_recv / trial->elapsed_sec : 0.0;
    if (forwarded_fps > result->max_forwarding_fps) {
        result->max_forwarding_fps         = forwarded_fps;
        result->max_forwarding_offered_fps = trial->achieved_pps;
    }
    return 0;
}

/* A forwarding trial, run again while this computer could have caused its loss, and once
 * when it left out some of the rate. */
static int settled_trial(rfc2544_ctx_t *ctx, const rfc2889_config_t *config, double rate_pct,
                         uint32_t *repeats, trial_result_t *trial, rfc2889_fwd_result_t *result)
{
    for (uint32_t here = 0;; here++) {
        const int ret = forwarding_trial(ctx, config, rate_pct, trial, result);
        if (ret < 0 || ctx->cancel_requested || *repeats == SPOILED_REPEATS_PER_SEARCH) {
            return ret;
        }
        const bool left_out = here == 0 && trial_paused(trial, config->acceptable_loss_pct);
        const bool spoiled =
            trial_spoiled(trial, config->acceptable_loss_pct) && here < SPOILED_REPEATS_PER_RATE;
        if (!left_out && !spoiled) {
            return ret;
        }
        (*repeats)++;
        rfc2544_log(LOG_WARN,
                    "%.4f%% lost and %" PRIu64 " frames not sent at %.2f%%, which this computer "
                    "could have caused itself; running the trial again",
                    trial->loss_pct, trial->frames_not_sent, rate_pct);
    }
}

/* Section 5.10.3 has one frame for latency. Ten, far apart, show whether it was
 * typical. */
static int broadcast_latency(rfc2544_ctx_t *ctx, const rfc2889_config_t *config,
                             rfc2889_fwd_result_t *result)
{
    trial_result_t trial;
    ctx->config.measure_latency = true;
    int ret                     = run_probe_trial(ctx, config->frame_size, RFC2889_LATENCY_FRAMES,
                                                  RFC2889_LATENCY_INTERVAL_MS, BROADCAST_SIGNATURE, 0, &trial);
    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Latency frames failed: %d", ret);
        return ret;
    }
    result->latency_frames = (uint32_t)trial.latency.count;
    if (trial.latency.count > 0) {
        result->latency_min_us = trial.latency.min_ns / 1e3;
        result->latency_avg_us = trial.latency.avg_ns / 1e3;
        result->latency_max_us = trial.latency.max_ns / 1e3;
    }
    return 0;
}

int rfc2889_forwarding_test(rfc2544_ctx_t *ctx, const rfc2889_config_t *config,
                            rfc2889_fwd_result_t *result)
{
    if (!ctx || !config || !result || config->frame_size == 0) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    result->frame_size = config->frame_size;
    ctx->broadcast_key = stem_broadcast_key(config->session_key);

    rfc2544_log(LOG_INFO, "=== RFC 2889 Two-Port %s Test: %u bytes ===",
                config->broadcast ? "Broadcast" : "Forwarding", config->frame_size);

    const double max_pps = (double)calc_max_pps(ctx->line_rate, config->frame_size);
    double       low     = 0.0;
    double       high    = 100.0;
    /* Whether the lowest rate that lost frames did so by this computer's doing. */
    bool     high_unsettled = false;
    bool     best_short     = false; /* The best trial left out some of its rate */
    uint32_t repeats        = 0;

    /* Throughput (section 5.1.4.1): the highest load without loss. */
    while ((high - low) > RFC2889_RESOLUTION_PCT && !ctx->cancel_requested) {
        const double   rate_pct = (low + high) / 2.0;
        trial_result_t trial;
        int            ret = settled_trial(ctx, config, rate_pct, &repeats, &trial, result);
        if (ret < 0) {
            return ret;
        }

        /* Loss first: a trial that lost frames is not a throughput, however far
         * short of its offered load the generator fell (#1446). */
        if (trial.loss_pct > config->acceptable_loss_pct) {
            high           = rate_pct;
            high_unsettled = trial_spoiled(&trial, config->acceptable_loss_pct);
            continue;
        }

        /* The rate is what the trial sent, not the rate the search asked for. A
         * generator that fell short measured nothing about the higher load, so
         * the search stops there (#1242). */
        low                      = rate_pct;
        result->offered_rate_pct = trial.offered_rate_pct;
        result->throughput_fps   = trial.achieved_pps;
        best_short               = trial_short(&trial);
        if (trial.achieved_pps < max_pps * rate_pct / 100.0 * (1.0 - RFC2544_GENERATOR_TOLERANCE)) {
            result->generator_limited = true;
            rfc2544_log(LOG_WARN, "Generator limited at %.2f%%: sent %.0f fps; stopping the search",
                        rate_pct, trial.achieved_pps);
            break;
        }
    }

    /* A search that this computer stopped, either way, found a lower bound. */
    result->generator_limited = result->generator_limited || high_unsettled || best_short;

    if (max_pps > 0) {
        result->throughput_pct = result->throughput_fps / max_pps * 100.0;
    }
    /* On the wire: 20 bytes of preamble and inter-frame gap a frame. */
    result->throughput_mbps = result->throughput_fps * (config->frame_size + 20) * 8.0 / 1e6;

    /* Forwarding rate at maximum offered load, reported with the load that was
     * offered (section 5.1.4.2). */
    if (!ctx->cancel_requested) {
        trial_result_t trial;
        int            ret = settled_trial(ctx, config, 100.0, &repeats, &trial, result);
        if (ret < 0) {
            return ret;
        }
        result->generator_limited =
            result->generator_limited || trial_spoiled(&trial, config->acceptable_loss_pct);
        if (trial.elapsed_sec > 0) {
            result->frmol_fps = (double)trial.packets_recv / trial.elapsed_sec;
        }
        result->frmol_offered_fps = trial.achieved_pps;
    }

    if (config->broadcast && !ctx->cancel_requested) {
        int ret = broadcast_latency(ctx, config, result);
        if (ret < 0) {
            return ret;
        }
    }

    rfc2544_log(LOG_INFO,
                "Throughput %.0f fps (%.2f%% of line rate)%s; forwarding rate %.0f fps at a "
                "maximum offered load of %.0f fps",
                result->throughput_fps, result->throughput_pct,
                result->generator_limited ? " [generator limited]" : "", result->frmol_fps,
                result->frmol_offered_fps);
    return 0;
}
