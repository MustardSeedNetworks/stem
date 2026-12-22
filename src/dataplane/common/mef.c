/**
 * @file mef.c
 * @brief MEF 48/49 Carrier Ethernet Performance Testing
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 *
 * MEF 48: Carrier Ethernet Service Activation Testing (CESA)
 * MEF 49: Performance Objectives (EPO)
 *
 * Implements Service OAM (SOAM) testing for:
 * - Service Configuration (SC) tests
 * - Service Performance (SP) tests
 * - SLA validation against MEF performance objectives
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

/**
 * Initialize default bandwidth profile
 */
void mef_default_bandwidth_profile(mef_bandwidth_profile_t *profile)
{
    if (!profile) {
        return;
    }

    memset(profile, 0, sizeof(*profile));

    profile->cir_kbps      = 100000; /* 100 Mbps CIR */
    profile->cbs_bytes     = 12000;  /* 12KB CBS (8 frames) */
    profile->eir_kbps      = 0;      /* No EIR by default */
    profile->ebs_bytes     = 0;
    profile->color_mode    = false;  /* Color-blind */
    profile->coupling_flag = false;
}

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
    sla->availability_pct  = 99.99; /* 99.99% availability */
    sla->mttr_minutes      = 60;    /* 1 hour MTTR */
    sla->mtbf_hours        = 8760;  /* 1 year MTBF */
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

    config->service_type = MEF_EPL;
    config->cos          = MEF_COS_HIGH;
    strncpy(config->service_id, "DEFAULT", sizeof(config->service_id) - 1);
    mef_default_bandwidth_profile(&config->bw_profile);
    mef_default_sla(&config->sla);

    config->frame_size = 1518;

    config->config_test_duration_sec = 60;
    config->perf_test_duration_sec   = 15 * 60; /* 15 minutes per MEF */
}

/* ============================================================================
 * Service Configuration Test (MEF 48 SC Test)
 *
 * Step test at 25%, 50%, 75%, 100% of CIR
 * ============================================================================ */

int mef_config_test(rfc2544_ctx_t *ctx, const mef_config_t *config, mef_config_result_t *result)
{
    if (!ctx || !config || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    snprintf(result->service_id, sizeof(result->service_id), "%s", config->service_id);

    rfc2544_log(LOG_INFO, "=== MEF 48 Service Configuration Test ===");
    rfc2544_log(LOG_INFO, "Service: %s, CIR: %u kbps", config->service_id,
                config->bw_profile.cir_kbps);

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
        const double step_mbps = config->bw_profile.cir_kbps / 1000.0 * steps[s] / 100.0;

        rfc2544_log(LOG_INFO, "Step %u: Testing at %u%% CIR (%.3f Mbps)", s + 1, steps[s],
                    step_mbps);

        mef_step_result_t *step = &result->steps[s];
        step->step_pct          = steps[s];
        step->passed            = true;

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
        int            ret =
            run_trial_custom(ctx, config->frame_size, rate_pct, config->config_test_duration_sec,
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

        /* Check against SLA thresholds. A step with nothing sent or nothing back
         * has zero delay for want of a sample, which every threshold accepts
         * (#2494, as #1482 and #1732 for Y.1564). */
        if (step->frames_tx == 0 || step->frames_timed == 0 || step->frames_untimed > 0 ||
            step->mfd_us > config->sla.mfd_threshold_us ||
            step->fdr_us > config->sla.fdr_threshold_us ||
            step->flr_pct > config->sla.flr_threshold_pct) {
            step->passed = false;
            all_passed   = false;
        }

        rfc2544_log(LOG_INFO, "  Received: %u kbps, MFD: %.1f us, FDR: %.1f us, FLR: %.4f%% - %s",
                    (uint32_t)(step->received_rate_mbps * 1000), step->mfd_us, step->fdr_us,
                    step->flr_pct, step->passed ? "PASS" : "FAIL");
    }

    result->num_steps      = num_steps;
    result->overall_passed = all_passed;

    rfc2544_log(LOG_INFO, "Configuration Test: %s", result->overall_passed ? "PASS" : "FAIL");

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

    const double cir_mbps = config->bw_profile.cir_kbps / 1000.0;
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

    /* Calculate availability */
    /* Availability = time with service / total time * 100 */
    /* Approximate: if loss < threshold, service was available */
    bool measured = result->frames_tx > 0 && result->frames_rx > 0;
    if (!measured) {
        result->availability_pct = 0.0;
    } else if (trial.loss_pct <= config->sla.flr_threshold_pct) {
        result->availability_pct = 100.0;
    } else {
        result->availability_pct = 100.0 - trial.loss_pct;
    }

    /* Check SLA compliance for each parameter */
    bool delay_measured  = result->frames_timed > 0 && result->frames_untimed == 0;
    result->mfd_passed   = delay_measured && (result->mfd_us <= config->sla.mfd_threshold_us);
    result->fdr_passed   = delay_measured && (result->fdr_us <= config->sla.fdr_threshold_us);
    result->flr_passed   = measured && (result->flr_pct <= config->sla.flr_threshold_pct);
    result->avail_passed = measured && (result->availability_pct >= config->sla.availability_pct);

    /* Overall pass requires all SLA parameters to be met */
    result->overall_passed =
        result->mfd_passed && result->fdr_passed && result->flr_passed && result->avail_passed;

    rfc2544_log(LOG_INFO, "Performance Results:");
    rfc2544_log(LOG_INFO, "  Received: %.3f Mbps", result->received_rate_mbps);
    rfc2544_log(LOG_INFO, "  FD: avg=%.1f, min=%.1f, max=%.1f us", result->mfd_us,
                result->fd_min_us, result->fd_max_us);
    rfc2544_log(LOG_INFO, "  FDR: %.1f us, FLR: %.4f%%", result->fdr_us, result->flr_pct);
    rfc2544_log(LOG_INFO, "  Availability: %.4f%%", result->availability_pct);
    rfc2544_log(LOG_INFO, "Result: %s", result->overall_passed ? "PASS" : "FAIL");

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

/* ============================================================================
 * SLA Validation
 * ============================================================================ */

int mef_validate_sla(const mef_perf_result_t *result, const mef_sla_t *sla,
                     mef_sla_report_t *report)
{
    if (!result || !sla || !report) {
        return -EINVAL;
    }

    memset(report, 0, sizeof(*report));

    /* Record thresholds */
    report->mfd_threshold_us    = sla->mfd_threshold_us;
    report->fdr_threshold_us    = sla->fdr_threshold_us;
    report->flr_threshold_pct   = sla->flr_threshold_pct;
    report->avail_threshold_pct = sla->availability_pct;

    /* Record measured values */
    report->mfd_measured_us    = result->mfd_us;
    report->fdr_measured_us    = result->fdr_us;
    report->flr_measured_pct   = result->flr_pct;
    report->avail_measured_pct = result->availability_pct;

    /* Check each SLA parameter */
    report->mfd_compliant   = (result->mfd_us <= sla->mfd_threshold_us);
    report->fdr_compliant   = (result->fdr_us <= sla->fdr_threshold_us);
    report->flr_compliant   = (result->flr_pct <= sla->flr_threshold_pct);
    report->avail_compliant = (result->availability_pct >= sla->availability_pct);

    /* Record margins (in same units as thresholds) */
    report->mfd_margin_us    = sla->mfd_threshold_us - result->mfd_us;
    report->fdr_margin_us    = sla->fdr_threshold_us - result->fdr_us;
    report->flr_margin_pct   = sla->flr_threshold_pct - result->flr_pct;
    report->avail_margin_pct = result->availability_pct - sla->availability_pct;

    /* Overall compliance */
    report->overall_compliant = report->mfd_compliant && report->fdr_compliant &&
                                report->flr_compliant && report->avail_compliant;

    return 0;
}

/* ============================================================================
 * Print Functions
 * ============================================================================ */

void mef_print_config_results(const mef_config_result_t *result)
{
    if (!result) {
        return;
    }

    printf("\n=== MEF 48 Configuration Test Results ===\n");
    printf("Service ID: %s\n", result->service_id);
    printf("Overall: %s\n\n", result->overall_passed ? "PASS" : "FAIL");

    for (uint32_t i = 0; i < result->num_steps; i++) {
        const mef_step_result_t *step = &result->steps[i];
        printf("Step %u (%u%% CIR):\n", i + 1, step->step_pct);
        printf("  Offered:  %u kbps\n", (uint32_t)(step->offered_rate_mbps * 1000));
        printf("  Received: %u kbps\n", (uint32_t)(step->received_rate_mbps * 1000));
        printf("  FD:       %.1f us (min=%.1f, max=%.1f)\n", step->mfd_us, step->fd_min_us,
               step->fd_max_us);
        printf("  FDR:      %.1f us\n", step->fdr_us);
        printf("  FLR:      %.4f%%\n", step->flr_pct);
        printf("  Result:   %s\n\n", step->passed ? "PASS" : "FAIL");
    }
}

void mef_print_perf_results(const mef_perf_result_t *result)
{
    if (!result) {
        return;
    }

    printf("\n=== MEF 48 Performance Test Results ===\n");
    printf("Service ID: %s\n", result->service_id);
    printf("Duration: %u sec\n", result->duration_sec);
    printf("\nThroughput:\n");
    printf("  Received Rate:    %u kbps\n", (uint32_t)(result->received_rate_mbps * 1000));
    printf("  Frames TX/RX:     %" PRIu64 " / %" PRIu64 "\n", result->frames_tx, result->frames_rx);
    printf("\nLatency:\n");
    printf("  Frame Delay:      avg=%.1f, min=%.1f, max=%.1f us\n", result->mfd_us,
           result->fd_min_us, result->fd_max_us);
    printf("  Delay Range:      %.1f us\n", result->fdr_us);
    printf("\nLoss & Availability:\n");
    printf("  Frame Loss Ratio: %.4f%%\n", result->flr_pct);
    printf("  Availability:     %.4f%%\n", result->availability_pct);
    printf("\nSLA Checks:\n");
    printf("  MFD:   %s\n", result->mfd_passed ? "PASS" : "FAIL");
    printf("  FDR:   %s\n", result->fdr_passed ? "PASS" : "FAIL");
    printf("  FLR:   %s\n", result->flr_passed ? "PASS" : "FAIL");
    printf("  Avail: %s\n", result->avail_passed ? "PASS" : "FAIL");
    printf("\nOverall: %s\n", result->overall_passed ? "PASS" : "FAIL");
}

static void mef_print_json(const mef_config_result_t *config_result,
                           const mef_perf_result_t   *perf_result)
{
    printf("{\"type\":\"mef\",\"config\":");
    if (config_result) {
        printf("{\"service_id\":\"%s\",\"overall_passed\":%s,\"steps\":[",
               config_result->service_id, config_result->overall_passed ? "true" : "false");
        for (uint32_t i = 0; i < config_result->num_steps; i++) {
            const mef_step_result_t *step = &config_result->steps[i];
            if (i > 0) {
                printf(",");
            }
            printf("{\"step_pct\":%u,"
                   "\"offered_rate_kbps\":%u,"
                   "\"received_rate_kbps\":%u,"
                   "\"mfd_us\":%.1f,"
                   "\"fd_min_us\":%.1f,"
                   "\"fd_max_us\":%.1f,"
                   "\"fdr_us\":%.1f,"
                   "\"flr_pct\":%.4f,"
                   "\"passed\":%s}",
                   step->step_pct, (uint32_t)(step->offered_rate_mbps * 1000),
                   (uint32_t)(step->received_rate_mbps * 1000), step->mfd_us, step->fd_min_us,
                   step->fd_max_us, step->fdr_us, step->flr_pct, step->passed ? "true" : "false");
        }
        printf("]}");
    } else {
        printf("null");
    }
    printf(",\"perf\":");
    if (perf_result) {
        printf("{\"service_id\":\"%s\","
               "\"duration_sec\":%u,"
               "\"throughput_kbps\":%u,"
               "\"frames_tx\":%" PRIu64 ","
               "\"frames_rx\":%" PRIu64 ","
               "\"mfd_us\":%.1f,"
               "\"fd_min_us\":%.1f,"
               "\"fd_max_us\":%.1f,"
               "\"fdr_us\":%.1f,"
               "\"flr_pct\":%.4f,"
               "\"availability_pct\":%.4f,"
               "\"mfd_passed\":%s,"
               "\"fdr_passed\":%s,"
               "\"flr_passed\":%s,"
               "\"avail_passed\":%s,"
               "\"overall_passed\":%s}",
               perf_result->service_id, perf_result->duration_sec,
               (uint32_t)(perf_result->received_rate_mbps * 1000), perf_result->frames_tx,
               perf_result->frames_rx, perf_result->mfd_us, perf_result->fd_min_us,
               perf_result->fd_max_us, perf_result->fdr_us, perf_result->flr_pct,
               perf_result->availability_pct, perf_result->mfd_passed ? "true" : "false",
               perf_result->fdr_passed ? "true" : "false",
               perf_result->flr_passed ? "true" : "false",
               perf_result->avail_passed ? "true" : "false",
               perf_result->overall_passed ? "true" : "false");
    } else {
        printf("null");
    }
    printf("}\n");
}

static void mef_print_csv(const mef_config_result_t *config_result,
                          const mef_perf_result_t   *perf_result)
{
    if (config_result) {
        printf("test_phase,service_id,step_pct,offered_kbps,received_kbps,mfd_us,fdr_us,flr_pct,"
               "result\n");
        for (uint32_t i = 0; i < config_result->num_steps; i++) {
            const mef_step_result_t *step = &config_result->steps[i];
            printf("config,%s,%u,%u,%u,%.1f,%.1f,%.4f,%s\n", config_result->service_id,
                   step->step_pct, (uint32_t)(step->offered_rate_mbps * 1000),
                   (uint32_t)(step->received_rate_mbps * 1000), step->mfd_us, step->fdr_us,
                   step->flr_pct, step->passed ? "PASS" : "FAIL");
        }
    }
    if (perf_result) {
        if (!config_result) {
            printf("test_phase,service_id,duration_sec,throughput_kbps,frames_tx,frames_rx,"
                   "mfd_us,fdr_us,flr_pct,availability_pct,result\n");
        }
        printf("perf,%s,%u,%u,%" PRIu64 ",%" PRIu64 ",%.1f,%.1f,%.4f,%.4f,%s\n",
               perf_result->service_id, perf_result->duration_sec,
               (uint32_t)(perf_result->received_rate_mbps * 1000), perf_result->frames_tx,
               perf_result->frames_rx, perf_result->mfd_us, perf_result->fdr_us,
               perf_result->flr_pct, perf_result->availability_pct,
               perf_result->overall_passed ? "PASS" : "FAIL");
    }
}

void mef_print_results(const mef_config_result_t *config_result,
                       const mef_perf_result_t *perf_result, stats_format_t format)
{
    if (format == STATS_FORMAT_JSON) {
        mef_print_json(config_result, perf_result);
        return;
    }

    if (format == STATS_FORMAT_CSV) {
        mef_print_csv(config_result, perf_result);
        return;
    }

    /* Default: TEXT format */
    if (config_result) {
        mef_print_config_results(config_result);
    }

    if (perf_result) {
        mef_print_perf_results(perf_result);
    }
}

void mef_print_sla_report(const mef_sla_report_t *report)
{
    if (!report) {
        return;
    }

    printf("\n=== MEF SLA Compliance Report ===\n");
    printf("Frame Delay:     %s (threshold: %.1f us, measured: %.1f us, margin: %.1f us)\n",
           report->mfd_compliant ? "COMPLIANT" : "NON-COMPLIANT", report->mfd_threshold_us,
           report->mfd_measured_us, report->mfd_margin_us);
    printf("Delay Variation: %s (threshold: %.1f us, measured: %.1f us, margin: %.1f us)\n",
           report->fdr_compliant ? "COMPLIANT" : "NON-COMPLIANT", report->fdr_threshold_us,
           report->fdr_measured_us, report->fdr_margin_us);
    printf("Frame Loss:      %s (threshold: %.4f%%, measured: %.4f%%, margin: %.4f%%)\n",
           report->flr_compliant ? "COMPLIANT" : "NON-COMPLIANT", report->flr_threshold_pct,
           report->flr_measured_pct, report->flr_margin_pct);
    printf("Availability:    %s (threshold: %.4f%%, measured: %.4f%%, margin: %.4f%%)\n",
           report->avail_compliant ? "COMPLIANT" : "NON-COMPLIANT", report->avail_threshold_pct,
           report->avail_measured_pct, report->avail_margin_pct);
    printf("\nOverall SLA: %s\n", report->overall_compliant ? "COMPLIANT" : "NON-COMPLIANT");
}
