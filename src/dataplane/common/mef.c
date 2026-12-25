/**
 * @file mef.c
 * @brief MEF 48/49 Carrier Ethernet Performance Testing
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 *
 * MEF 48: Carrier Ethernet Service Activation Testing (CESA)
 *
 * Round-trip configuration and performance tests at the CIR, with UDP frames.
 * No EIR, burst, policing or class-of-service test (D-STEM-136).
 */

#include <errno.h>
#include <inttypes.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

/* MEF constants */
#define MEF_DEFAULT_DURATION_SEC 60
#define MEF_DEFAULT_WARMUP_SEC   2
#define MEF_MAX_STEPS            4
/* MEF_SIGNATURE is defined in rfc2544.h */

/* Information rate of the frames that came back, over the time spent sending. */
static double received_mbps(const trial_result_t *trial, uint32_t frame_size)
{
    return trial->elapsed_sec > 0
               ? (double)trial->packets_recv * frame_size * 8.0 / (trial->elapsed_sec * 1e6)
               : 0.0;
}

/**
 * Initialize default SLA parameters
 */
void mef_default_sla(mef_sla_t *sla)
{
    if (!sla) {
        return;
    }

    memset(sla, 0, sizeof(*sla));

    sla->mfd_threshold_us  = 10000; /* 10ms max delay (in us) */
    sla->fdr_threshold_us  = 5000;  /* 5ms max delay range (in us) */
    sla->flr_threshold_pct = 0.1;   /* 0.1% max loss */
}

/**
 * Initialize default MEF test configuration
 */
void mef_default_config(mef_config_t *config)
{
    if (!config) {
        return;
    }

    memset(config, 0, sizeof(*config));

    strncpy(config->service_id, "DEFAULT", sizeof(config->service_id) - 1);
    config->cir_kbps = 100000;
    mef_default_sla(&config->sla);

    config->frame_size = 1518;

    config->config_test_duration_sec = 60;
    config->perf_test_duration_sec   = 15 * 60; /* 15 minutes per MEF */
}

/* Whether every limit a trial missed could be this computer's own doing. */
static bool mef_host_explains(const trial_result_t *trial, double mfd_us, double fdr_us,
                              const mef_sla_t *sla)
{
    const host_delay_t *host = &trial->host_delay;
    return trial->latency.count > 0 && trial->latency.untimed == 0 &&
           host_explains(trial->loss_pct, sla->flr_threshold_pct,
                         host_loss_pct(trial->host_frames, trial->packets_sent)) &&
           host_explains_delay(mfd_us / 1e3, trial->latency.min_ns / 1e6,
                               sla->mfd_threshold_us / 1e3, host->mean_ms, host) &&
           host_explains(fdr_us / 1e3, sla->fdr_threshold_us / 1e3, host->most_ms);
}

/* ============================================================================
 * Service Configuration Test (MEF 48 SC Test)
 *
 * Step test at 25%, 50%, 75%, 100% of CIR
 * ============================================================================ */

static int mef_config_step_once(rfc2544_ctx_t *ctx, const mef_config_t *config, uint32_t s,
                                uint32_t step_pct, mef_step_result_t *step)
{
    const double step_mbps = config->cir_kbps / 1000.0 * step_pct / 100.0;

    rfc2544_log(LOG_INFO, "Step %u: Testing at %u%% CIR (%.3f Mbps)", s + 1, step_pct, step_mbps);

    step->step_pct = step_pct;

    const double rate_pct =
        information_rate_load_pct(ctx->line_rate, config->frame_size, step_mbps);
    if (rate_pct > 100.0 + LOAD_EPSILON_PCT) {
        rfc2544_log(LOG_ERROR, "%.3f Mbps with preamble and gap needs %.1f%% of the line",
                    step_mbps, rate_pct);
        return -ERANGE;
    }

    /* Enable latency measurement */
    ctx->config.measure_latency = true;

    /* Run trial at this step */
    trial_result_t trial;
    int ret = run_trial_custom(ctx, config->frame_size, rate_pct, config->config_test_duration_sec,
                               MEF_DEFAULT_WARMUP_SEC, MEF_SIGNATURE, s + 1, &trial);

    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Step %u trial failed: %d", s + 1, ret);
        return ret;
    }

    /* Record results */
    step->target_rate_mbps   = step_mbps;
    step->offered_rate_mbps  = trial.achieved_mbps;
    step->received_rate_mbps = received_mbps(&trial, config->frame_size);
    step->generator_limited  = information_rate_short(trial.packets_sent, config->frame_size,
                                                      step_mbps, trial.elapsed_sec);
    step->frames_tx          = trial.packets_sent;
    step->frames_rx          = trial.packets_recv;

    /* Calculate metrics (latency in microseconds) */
    step->mfd_us         = trial.latency.avg_ns / 1000.0;
    step->fd_min_us      = trial.latency.min_ns / 1000.0;
    step->fd_max_us      = trial.latency.max_ns / 1000.0;
    step->fdr_us         = (trial.latency.p999_ns - trial.latency.min_ns) / 1000.0;
    step->flr_pct        = trial.loss_pct;
    step->frames_timed   = trial.latency.count;
    step->frames_untimed = trial.latency.untimed;

    step->host_stall_max_ms = trial.host_delay.stall_ms;

    /* Check against SLA thresholds. A step with nothing sent or nothing back
     * has zero delay for want of a sample, which every threshold accepts
     * (#2494, as #1482 and #1732 for Y.1564). */
    const bool delay_measured =
        step->frames_tx > 0 && step->frames_timed > 0 && step->frames_untimed == 0;
    step->mfd_passed = delay_measured && step->mfd_us <= config->sla.mfd_threshold_us;
    step->fdr_passed = delay_measured && step->fdr_us <= config->sla.fdr_threshold_us;
    step->flr_passed = step->frames_tx > 0 && step->flr_pct <= config->sla.flr_threshold_pct;
    step->passed     = step->mfd_passed && step->fdr_passed && step->flr_passed;
    step->host_explains =
        !step->passed && mef_host_explains(&trial, step->mfd_us, step->fdr_us, &config->sla);

    rfc2544_log(LOG_INFO, "  Received: %u kbps, MFD: %.1f us, FDR: %.1f us, FLR: %.4f%%",
                (uint32_t)(step->received_rate_mbps * 1000), step->mfd_us, step->fdr_us,
                step->flr_pct);
    return 0;
}

/* One step. When this computer sent too little of one that met every limit, it is sent
 * once more, as in Y.1564. One that missed a limit stands. */
static int mef_config_step(rfc2544_ctx_t *ctx, const mef_config_t *config, uint32_t s,
                           uint32_t step_pct, mef_step_result_t *step)
{
    int ret = mef_config_step_once(ctx, config, s, step_pct, step);
    if (ret < 0 || !step->passed || !step->generator_limited || ctx->cancel_requested) {
        return ret;
    }
    const first_attempt_t first = {
        .ran                = true,
        .offered_rate_mbps  = step->offered_rate_mbps,
        .received_rate_mbps = step->received_rate_mbps,
        .frames_tx          = step->frames_tx,
        .frames_rx          = step->frames_rx,
        .flr_pct            = step->flr_pct,
    };
    rfc2544_log(LOG_INFO, "  Step %u: this computer sent too little, repeating it once", s + 1);
    ret                 = mef_config_step_once(ctx, config, s, step_pct, step);
    step->first_attempt = first;
    return ret;
}

int mef_config_test(rfc2544_ctx_t *ctx, const mef_config_t *config, mef_config_result_t *result)
{
    if (!ctx || !config || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    snprintf(result->service_id, sizeof(result->service_id), "%s", config->service_id);

    rfc2544_log(LOG_INFO, "=== MEF 48 Service Configuration Test ===");
    rfc2544_log(LOG_INFO, "Service: %s, CIR: %u kbps", config->service_id, config->cir_kbps);

    /* Test at each step (25%, 50%, 75%, 100% of CIR) */
    uint32_t steps[]    = {25, 50, 75, 100};
    uint32_t num_steps  = sizeof(steps) / sizeof(steps[0]);
    bool     all_passed = true;

    /* Validate line_rate to prevent division by zero */
    if (ctx->line_rate == 0) {
        rfc2544_log(LOG_ERROR, "Invalid line rate (0) - cannot calculate rate percentage");
        return -EINVAL;
    }

    for (uint32_t s = 0; s < num_steps && !ctx->cancel_requested; s++) {
        const int ret = mef_config_step(ctx, config, s, steps[s], &result->steps[s]);
        if (ret < 0) {
            return ret;
        }
        all_passed = all_passed && result->steps[s].passed;
    }

    result->num_steps      = num_steps;
    result->overall_passed = all_passed;

    return 0;
}

/* ============================================================================
 * Service Performance Test (MEF 48 SP Test)
 *
 * Long-duration test at CIR (typically 15+ minutes)
 * ============================================================================ */

int mef_perf_test(rfc2544_ctx_t *ctx, const mef_config_t *config, mef_perf_result_t *result)
{
    if (!ctx || !config || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    snprintf(result->service_id, sizeof(result->service_id), "%s", config->service_id);

    uint32_t duration_sec = config->perf_test_duration_sec;
    result->duration_sec  = duration_sec;

    rfc2544_log(LOG_INFO, "=== MEF 48 Service Performance Test ===");
    rfc2544_log(LOG_INFO, "Service: %s, Duration: %u sec", config->service_id, duration_sec);

    /* Validate line_rate to prevent division by zero */
    if (ctx->line_rate == 0) {
        rfc2544_log(LOG_ERROR, "Invalid line rate (0) - cannot calculate rate percentage");
        return -EINVAL;
    }

    const double cir_mbps = config->cir_kbps / 1000.0;
    const double rate_pct = information_rate_load_pct(ctx->line_rate, config->frame_size, cir_mbps);
    if (rate_pct > 100.0 + LOAD_EPSILON_PCT) {
        rfc2544_log(LOG_ERROR, "%.3f Mbps with preamble and gap needs %.1f%% of the line", cir_mbps,
                    rate_pct);
        return -ERANGE;
    }

    /* Enable latency measurement */
    ctx->config.measure_latency = true;

    /* Run long-duration trial */
    trial_result_t trial;
    int            ret = run_trial_custom(ctx, config->frame_size, rate_pct, duration_sec,
                                          MEF_DEFAULT_WARMUP_SEC, MEF_SIGNATURE, 0, &trial);

    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Performance trial failed: %d", ret);
        return ret;
    }

    /* Record results */
    result->frames_tx          = trial.packets_sent;
    result->frames_rx          = trial.packets_recv;
    result->target_rate_mbps   = cir_mbps;
    result->offered_rate_mbps  = trial.achieved_mbps;
    result->received_rate_mbps = received_mbps(&trial, config->frame_size);
    result->host_stall_max_ms  = trial.host_delay.stall_ms;
    result->generator_limited =
        information_rate_short(trial.packets_sent, config->frame_size, cir_mbps, trial.elapsed_sec);

    /* Delay in microseconds */
    result->mfd_us         = trial.latency.avg_ns / 1000.0;
    result->fd_min_us      = trial.latency.min_ns / 1000.0;
    result->fd_max_us      = trial.latency.max_ns / 1000.0;
    result->fdr_us         = (trial.latency.p999_ns - trial.latency.min_ns) / 1000.0;
    result->flr_pct        = trial.loss_pct;
    result->frames_timed   = trial.latency.count;
    result->frames_untimed = trial.latency.untimed;

    /* Check SLA compliance for each parameter */
    bool measured       = result->frames_tx > 0 && result->frames_rx > 0;
    bool delay_measured = result->frames_timed > 0 && result->frames_untimed == 0;
    result->mfd_passed  = delay_measured && (result->mfd_us <= config->sla.mfd_threshold_us);
    result->fdr_passed  = delay_measured && (result->fdr_us <= config->sla.fdr_threshold_us);
    result->flr_passed  = measured && (result->flr_pct <= config->sla.flr_threshold_pct);

    /* Overall pass requires all SLA parameters to be met */
    result->overall_passed = result->mfd_passed && result->fdr_passed && result->flr_passed;
    result->host_explains  = !result->overall_passed &&
                            mef_host_explains(&trial, result->mfd_us, result->fdr_us, &config->sla);

    rfc2544_log(LOG_INFO, "Performance Results:");
    rfc2544_log(LOG_INFO, "  Received: %.3f Mbps", result->received_rate_mbps);
    rfc2544_log(LOG_INFO, "  FD: avg=%.1f, min=%.1f, max=%.1f us", result->mfd_us,
                result->fd_min_us, result->fd_max_us);
    rfc2544_log(LOG_INFO, "  FDR: %.1f us, FLR: %.4f%%", result->fdr_us, result->flr_pct);
    return 0;
}

/* ============================================================================
 * Full MEF Test (Configuration + Performance)
 * ============================================================================ */

int mef_full_test(rfc2544_ctx_t *ctx, const mef_config_t *config,
                  mef_config_result_t *config_result, mef_perf_result_t *perf_result)
{
    if (!ctx || !config || !config_result || !perf_result) {
        return -EINVAL;
    }

    /* Run configuration test first */
    int ret = mef_config_test(ctx, config, config_result);
    if (ret < 0) {
        return ret;
    }

    /* Only run performance test if configuration test passed */
    if (!config_result->overall_passed) {
        rfc2544_log(LOG_WARN, "Configuration test failed - skipping performance test");
        return 0;
    }

    /* Run performance test */
    return mef_perf_test(ctx, config, perf_result);
}
