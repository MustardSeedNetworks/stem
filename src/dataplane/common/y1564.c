/**
 * @file y1564.c
 * @brief ITU-T Y.1564 (EtherSAM) Test Implementation
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 *
 * This file implements the ITU-T Y.1564 Ethernet Service Activation Methodology:
 * - Service Configuration Test (step test at 25%, 50%, 75%, 100% CIR)
 * - Service Performance Test (sustained traffic at CIR for extended duration)
 * - Multi-service simultaneous testing (up to 8 services)
 *
 * Y.1564 tests services against SLA parameters (CIR, FD, FDV, FLR)
 * rather than raw throughput like RFC 2544.
 */

#include <errno.h>
#include <inttypes.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>

#include <pthread.h>

#include "platform_config.h"
#include "rfc2544.h"
#include "rfc2544_internal.h"

/* Internal packet structure (matches core.c) */
typedef struct {
    uint8_t *data;
    uint32_t len;
    uint64_t timestamp;
    uint32_t seq_num;
    void    *platform_data;
} packet_t;

/* Platform operations interface (matches core.c) */
struct platform_ops {
    const char *name;
    int (*init)(rfc2544_ctx_t *ctx, worker_ctx_t *wctx);
    void (*cleanup)(worker_ctx_t *wctx);
    int (*send_batch)(worker_ctx_t *wctx, packet_t *pkts, int count);
    int (*recv_batch)(worker_ctx_t *wctx, packet_t *pkts, int max_count);
    void (*release_batch)(worker_ctx_t *wctx, packet_t *pkts, int count);
    uint64_t (*get_tx_timestamp)(worker_ctx_t *wctx, packet_t *pkt);
    uint64_t (*get_rx_timestamp)(worker_ctx_t *wctx, packet_t *pkt);
    uint64_t (*take_kernel_drops)(worker_ctx_t *wctx);
};

/* Y.1564 payload structure (matches packet.c) */
typedef struct __attribute__((packed)) {
    uint8_t  signature[Y1564_SIG_LEN];
    uint32_t seq_num;
    uint64_t timestamp;
    uint32_t service_id;
    uint8_t  flags;
} y1564_payload_t;

/* Forward declarations from packet.c */
y1564_payload_t *y1564_create_packet_template(uint8_t *buffer, uint32_t frame_size,
                                              const uint8_t *src_mac, const uint8_t *dst_mac,
                                              uint32_t src_ip, uint32_t dst_ip, uint16_t src_port,
                                              uint16_t dst_port, uint32_t service_id, uint8_t dscp);
void     y1564_stamp_packet(y1564_payload_t *payload, uint32_t seq_num, uint64_t timestamp_ns);
bool     y1564_is_valid_response(const uint8_t *data, uint32_t len);
uint32_t y1564_get_seq_num(const uint8_t *data, uint32_t len);
uint64_t y1564_get_tx_timestamp(const uint8_t *data, uint32_t len);
uint32_t y1564_get_service_id(const uint8_t *data, uint32_t len);

/* Forward declarations from pacing.c */
typedef struct pacing_ctx  pacing_ctx_t;
typedef struct trial_timer trial_timer_t;

pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct);
void          pacing_set_rate(pacing_ctx_t *ctx, double rate_pct);
bool          pacing_due(const pacing_ctx_t *ctx);
uint64_t      pacing_frames_made_up(const pacing_ctx_t *ctx);
uint32_t      pacing_wait(pacing_ctx_t *ctx, uint32_t max, uint64_t *now_ns);
void          pacing_record_tx(pacing_ctx_t *ctx, uint32_t packets, uint32_t bytes);
void          pacing_reset(pacing_ctx_t *ctx);
void          pacing_destroy(pacing_ctx_t *ctx);

trial_timer_t *trial_timer_create(uint32_t duration_sec, uint32_t warmup_sec);
void           trial_timer_start(trial_timer_t *timer);
bool           trial_timer_expired(trial_timer_t *timer);
bool           trial_timer_in_warmup(const trial_timer_t *timer);
double         trial_timer_elapsed(const trial_timer_t *timer);
void           trial_timer_destroy(trial_timer_t *timer);

/* External context access (defined in core.c) */
extern const platform_ops_t *rfc2544_get_platform(const rfc2544_ctx_t *ctx);
extern worker_ctx_t         *rfc2544_get_worker(rfc2544_ctx_t *ctx, int index);
extern uint64_t              rfc2544_get_line_rate_ctx(const rfc2544_ctx_t *ctx);
extern void rfc2544_get_macs(const rfc2544_ctx_t *ctx, uint8_t *src_mac, uint8_t *dst_mac);
extern void rfc2544_get_ips(const rfc2544_ctx_t *ctx, uint32_t *src_ip, uint32_t *dst_ip);

/* Logging (from core.c) */
extern void rfc2544_log_internal(int level, const char *fmt, ...);
#define y1564_log(level, ...) rfc2544_log_internal(level, "[Y.1564] " __VA_ARGS__)

/* ============================================================================
 * Utility Functions
 * ============================================================================ */

static uint64_t get_timestamp_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * NS_PER_SEC + ts.tv_nsec;
}

/**
 * Calculate packets per second for a given rate in Mbps
 */
static uint64_t __attribute__((unused)) rate_to_pps(double rate_mbps, uint32_t frame_size)
{
    /* Wire size includes preamble (8) + IFG (12) = 20 bytes */
    uint32_t wire_size       = frame_size + 20;
    uint64_t bits_per_packet = (uint64_t)wire_size * 8;
    uint64_t bits_per_sec    = (uint64_t)(rate_mbps * 1e6);
    return bits_per_sec / bits_per_packet;
}

/**
 * Information rate in Mbps of a number of frame bytes, FCS included
 */
static double calc_rate_mbps(uint64_t bytes, double elapsed_sec)
{
    if (elapsed_sec <= 0) {
        return 0.0;
    }
    return (bytes * 8.0) / (elapsed_sec * 1e6);
}

/* One Y.1564 template per entry of the service's stream: the IP and UDP
 * lengths and the IP checksum differ with the size. */
typedef struct {
    uint8_t         *buffers[IMIX_MAX_ENTRIES];
    y1564_payload_t *payloads[IMIX_MAX_ENTRIES];
} y1564_templates_t;

static void free_y1564_templates(y1564_templates_t *t)
{
    for (uint32_t i = 0; i < IMIX_MAX_ENTRIES; i++) {
        free(t->buffers[i]);
    }
}

static int build_y1564_templates(const rfc2544_ctx_t *ctx, const y1564_service_t *service,
                                 const imix_config_t *mix, y1564_templates_t *t)
{
    uint8_t  src_mac[6];
    uint8_t  dst_mac[6];
    uint32_t src_ip;
    uint32_t dst_ip;
    uint16_t source_port;
    uint16_t remote_port;
    rfc2544_get_macs(ctx, src_mac, dst_mac);
    rfc2544_get_ips(ctx, &src_ip, &dst_ip);
    rfc2544_get_ports(ctx, &source_port, &remote_port);

    memset(t, 0, sizeof(*t));
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        /* The NIC appends the FCS, so the buffer is four bytes shorter than
         * the frame size used for pacing and results. */
        const uint32_t packet_size = mix->entries[i].frame_size - RFC2544_FCS_SIZE;
        t->buffers[i]              = malloc(packet_size);
        if (!t->buffers[i]) {
            free_y1564_templates(t);
            return -ENOMEM;
        }
        t->payloads[i] =
            y1564_create_packet_template(t->buffers[i], packet_size, src_mac, dst_mac, src_ip,
                                         dst_ip, source_port, remote_port, service->service_id, 0);
        if (!t->payloads[i]) {
            free_y1564_templates(t);
            return -EINVAL;
        }
    }
    return 0;
}

/* ============================================================================
 * Default Configuration
 * ============================================================================ */

void y1564_default_sla(y1564_sla_t *sla)
{
    if (!sla) {
        return;
    }

    memset(sla, 0, sizeof(*sla));
    sla->cir_mbps          = 100.0; /* 100 Mbps default CIR */
    sla->fd_threshold_ms   = 10.0;  /* 10ms frame delay threshold */
    sla->fdv_threshold_ms  = 5.0;   /* 5ms delay variation threshold */
    sla->flr_threshold_pct = 0.01;  /* 0.01% frame loss threshold */
}

void y1564_default_config(y1564_config_t *config)
{
    if (!config) {
        return;
    }

    memset(config, 0, sizeof(*config));

    /* Default step percentages per ITU-T Y.1564 */
    config->config_steps[0] = 25.0;
    config->config_steps[1] = 50.0;
    config->config_steps[2] = 75.0;
    config->config_steps[3] = 100.0;

    /* Default durations */
    config->step_duration_sec = 60;      /* 1 minute per step */
    config->perf_duration_sec = 15 * 60; /* 15 minutes performance test */

    /* Default to running both tests */
    config->run_config_test = true;
    config->run_perf_test   = true;

    /* No services configured by default */
    config->service_count = 0;

    /* Initialize default SLA for all service slots */
    for (int i = 0; i < Y1564_MAX_SERVICES; i++) {
        config->services[i].service_id = i + 1;
        snprintf(config->services[i].service_name, sizeof(config->services[i].service_name),
                 "Service%d", i + 1);
        y1564_default_sla(&config->services[i].sla);
        config->services[i].frame_size = 512;
        config->services[i].enabled    = false;
    }
}

/* ============================================================================
 * Y.1564 Step Trial Execution
 * ============================================================================ */

/**
 * Y.1564 step trial result (internal)
 */
#define Y1564_STEP_WARMUP_SEC 2

typedef struct {
    uint64_t     frames_tx;
    uint64_t     frames_rx;
    double       elapsed_sec;
    double       target_mbps;
    double       offered_mbps;
    double       received_mbps;
    bool         generator_limited;
    double       flr_pct;
    double       fd_avg_ms;
    double       fd_min_ms;
    double       fd_max_ms;
    double       fdv_ms;
    uint64_t     frames_timed;
    uint64_t     frames_untimed;
    double       percentile_error_pct;
    host_delay_t host_delay;
    uint64_t     host_frames; /* As in trial_result_t */
} y1564_trial_t;

/**
 * Whether host stalls alone could push FD or FDV past its threshold, so a
 * delay failure may be the test host's rather than the path's (#1717).
 */
static bool y1564_host_limited(double host_ms, const y1564_sla_t *sla)
{
    return host_ms > fmin(sla->fd_threshold_ms, sla->fdv_threshold_ms);
}

/** Whether every limit a stream missed could be this computer's own doing. */
static bool y1564_host_explains(const y1564_trial_t *trial, const y1564_sla_t *sla)
{
    return trial->frames_timed > 0 && trial->frames_untimed == 0 &&
           host_explains(trial->flr_pct, sla->flr_threshold_pct,
                         host_loss_pct(trial->host_frames, trial->frames_tx)) &&
           host_explains_delay(trial->fd_avg_ms, trial->fd_min_ms, sla->fd_threshold_ms,
                               trial->host_delay.mean_ms, &trial->host_delay) &&
           host_explains(trial->fdv_ms, sla->fdv_threshold_ms, trial->host_delay.most_ms);
}

/**
 * Drain one receive batch, counting this service's frames sent inside the
 * measured window.
 *
 * A frame stamped during warmup, or by an earlier step, can come back after
 * the counters reset; it was never counted as sent, so counting it on receipt
 * hides real loss (#1457). The TX timestamp it carries tells them apart.
 *
 * @param warmup_last_tx_ns TX timestamp of the last frame stamped before the
 *                          measured window
 */
static void y1564_receive_measured(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *rx_pkts,
                                   uint32_t service_id, uint64_t warmup_last_tx_ns,
                                   frames_seen_t *seen, uint64_t *frames_rx, uint64_t *bytes_rx,
                                   latency_recorder_t *latency)
{
    const platform_ops_t *platform   = rfc2544_get_platform(ctx);
    int                   recv_count = platform->recv_batch(wctx, rx_pkts, 64);
    for (int i = 0; i < recv_count; i++) {
        const uint8_t *data = rx_pkts[i].data;
        uint32_t       len  = rx_pkts[i].len;
        if (!y1564_is_valid_response(data, len) || y1564_get_service_id(data, len) != service_id ||
            !rfc2544_between_peers(ctx, data, len)) {
            continue;
        }
        uint64_t tx_ts = y1564_get_tx_timestamp(data, len);
        if (tx_ts <= warmup_last_tx_ns) {
            continue;
        }
        /* Once however often it comes back, as in core.c (stem#2534). */
        if (!frames_seen_first(seen, y1564_get_seq_num(data, len))) {
            continue;
        }
        (*frames_rx)++;
        *bytes_rx += len + RFC2544_FCS_SIZE;
        latency_record(latency, tx_ts, rx_pkts[i].timestamp);
    }
    if (recv_count > 0) {
        platform->release_batch(wctx, rx_pkts, recv_count);
    }
}

/**
 * Run a single Y.1564 step trial
 *
 * @param ctx          Test context
 * @param service      Service configuration
 * @param rate_mbps    Target rate in Mbps
 * @param duration_sec Trial duration
 * @param warmup_sec   Warmup period
 * @param result       Output trial result
 * @return 0 on success, negative on error
 */
static int y1564_run_step(rfc2544_ctx_t *ctx, const y1564_service_t *service, double rate_mbps,
                          uint32_t duration_sec, uint32_t warmup_sec, y1564_trial_t *result)
{
    if (!ctx || !service || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    /* The daemon runs Y.1564 on a fresh context, which no RFC 2544 entry
     * point has prepared (#1411). */
    int prepare_ret = rfc2544_prepare_platform(ctx);
    if (prepare_ret < 0) {
        y1564_log(LOG_ERROR, "Failed to prepare a platform: %d", prepare_ret);
        return prepare_ret;
    }

    /* Get platform and worker */
    const platform_ops_t *platform = rfc2544_get_platform(ctx);
    worker_ctx_t         *wctx     = rfc2544_get_worker(ctx, 0);
    if (!platform || !wctx) {
        return -EINVAL;
    }

    uint64_t line_rate = rfc2544_get_line_rate_ctx(ctx);

    /* Validate line_rate to prevent division by zero */
    if (line_rate == 0) {
        y1564_log(LOG_ERROR, "Invalid line rate (0) - cannot calculate rate percentage");
        return -EINVAL;
    }

    /* A fixed frame size is the one-entry case of an EMIX stream. */
    const imix_config_t  fixed = {.entry_count = 1, .entries = {{service->frame_size, 1}}};
    const imix_config_t *mix   = service->emix.entry_count > 0 ? &service->emix : &fixed;
    if (imix_validate(mix, EXTENDED_MIN_FRAME_SIZE) < 0) {
        y1564_log(LOG_ERROR, "Service %u: frame sizes must be %d to %d bytes", service->service_id,
                  EXTENDED_MIN_FRAME_SIZE, IMIX_MAX_FRAME_SIZE);
        return -EINVAL;
    }

    y1564_templates_t templates;
    int               template_ret = build_y1564_templates(ctx, service, mix, &templates);
    if (template_ret < 0) {
        return template_ret;
    }

    /* The CIR is an information rate; what the line carries for it is more. */
    const double mean_size = imix_mean_frame_size(mix);
    const double rate_pct  = information_rate_load_pct(line_rate, mean_size, rate_mbps);
    if (rate_pct > 100.0 + LOAD_EPSILON_PCT) {
        y1564_log(LOG_ERROR, "%.2f Mbps with preamble and gap needs %.1f%% of the line", rate_mbps,
                  rate_pct);
        free_y1564_templates(&templates);
        return -ERANGE;
    }

    /* Create pacing context */
    pacing_ctx_t *pacer = pacing_create(line_rate, mean_size, rate_pct);
    if (!pacer) {
        free_y1564_templates(&templates);
        return -ENOMEM;
    }

    /* Create trial timer */
    trial_timer_t *timer = trial_timer_create(duration_sec, warmup_sec);
    if (!timer) {
        pacing_destroy(pacer);
        free_y1564_templates(&templates);
        return -ENOMEM;
    }

    latency_recorder_t *latency = latency_recorder_create();
    if (!latency) {
        trial_timer_destroy(timer);
        pacing_destroy(pacer);
        free_y1564_templates(&templates);
        return -ENOMEM;
    }

    /* One copy of a template per frame of a burst, as in run_trial_mix. */
    const uint32_t slot_size = IMIX_MAX_FRAME_SIZE - RFC2544_FCS_SIZE;
    uint8_t       *slots     = malloc((size_t)TX_BURST_MAX * slot_size);
    frames_seen_t *seen      = frames_seen_create();
    if (!slots || !seen) {
        free(seen);
        free(slots);
        free(latency);
        trial_timer_destroy(timer);
        pacing_destroy(pacer);
        free_y1564_templates(&templates);
        return -ENOMEM;
    }
    packet_t tx_pkts[TX_BURST_MAX];
    uint32_t tx_sizes[TX_BURST_MAX] = {0};

    imix_schedule_t schedule;
    imix_schedule_init(&schedule, mix);

    /* RX buffer */
    packet_t rx_pkts[64];
    memset(rx_pkts, 0, sizeof(rx_pkts));

    /* Start trial */
    uint32_t    seq_num           = 0;
    uint64_t    frames_tx         = 0;
    uint64_t    bytes_tx          = 0;
    uint64_t    frames_rx         = 0;
    uint64_t    bytes_rx          = 0;
    uint64_t    warmup_last_tx_ns = 0;
    poll_gaps_t gaps              = {0};
    bool        in_measurement    = false;

    trial_timer_start(timer);
    pacing_reset(pacer);

    y1564_log(LOG_DEBUG, "Step started: service=%u, rate=%.2f Mbps, duration=%us",
              service->service_id, rate_mbps, duration_sec);

    while (!trial_timer_expired(timer) && !rfc2544_is_cancelled(ctx)) {
        /* Check warmup completion */
        if (!in_measurement && !trial_timer_in_warmup(timer)) {
            in_measurement = true;
            seq_num        = 0;
            frames_tx      = 0;
            bytes_tx       = 0;
            frames_rx      = 0;
            bytes_rx       = 0;
            latency_recorder_reset(latency);
            gaps.last_ns = 0;
            imix_schedule_init(&schedule, mix);
            pacing_reset(pacer);
            if (platform->take_kernel_drops) {
                platform->take_kernel_drops(wctx);
            }
        }

        /* TX: send every frame the pacer says is due */
        uint64_t              tx_ts;
        const uint32_t        burst        = pacing_wait(pacer, TX_BURST_MAX, &tx_ts);
        const imix_schedule_t before_burst = schedule;
        for (uint32_t i = 0; i < burst; i++) {
            const uint32_t entry  = imix_schedule_next(&schedule);
            const size_t   offset = (uint8_t *)templates.payloads[entry] - templates.buffers[entry];
            uint8_t       *slot   = slots + (size_t)i * slot_size;
            tx_sizes[i]           = mix->entries[entry].frame_size;
            memcpy(slot, templates.buffers[entry], tx_sizes[i] - RFC2544_FCS_SIZE);
            y1564_stamp_packet((y1564_payload_t *)(slot + offset), seq_num + i, tx_ts);
            tx_pkts[i] = (packet_t){
                .data      = slot,
                .len       = tx_sizes[i] - RFC2544_FCS_SIZE,
                .timestamp = tx_ts,
                .seq_num   = seq_num + i,
            };
        }
        if (!in_measurement) {
            warmup_last_tx_ns = tx_ts;
        }

        int sent = platform->send_batch(wctx, tx_pkts, (int)burst);
        if (sent < (int)burst) {
            /* A frame that did not go out is the next one due, or the mix on the
             * wire drifts from its ratio. */
            imix_schedule_unsend(&schedule, &before_burst, sent > 0 ? (uint32_t)sent : 0);
        }
        if (sent > 0 && in_measurement) {
            note_sent(tx_ts, get_timestamp_ns(), (uint32_t)sent, &gaps);
            uint64_t burst_bytes = 0;
            for (int i = 0; i < sent; i++) {
                burst_bytes += tx_sizes[i];
            }
            frames_tx += (uint64_t)sent;
            bytes_tx += burst_bytes;
            seq_num += (uint32_t)sent;
            pacing_record_tx(pacer, (uint32_t)sent, (uint32_t)burst_bytes);
        }

        /* Receive until the next send slot comes, so a reply is timed as it
         * arrives rather than when the pacer next wakes (#1681). */
        do {
            if (in_measurement) {
                note_poll(get_timestamp_ns(), &gaps);
            }
            y1564_receive_measured(ctx, wctx, rx_pkts, service->service_id, warmup_last_tx_ns, seen,
                                   &frames_rx, &bytes_rx, latency);
        } while (!pacing_due(pacer) && !rfc2544_is_cancelled(ctx));
    }

    /* The wait for stragglers below sends nothing, so it is not part of the time
     * the rate is over. */
    const double elapsed = trial_timer_elapsed(timer);

    /* Collect the replies still in flight, polling rather than sleeping so a
     * late reply is timed as it arrives (#1681). */
    uint64_t drain_until = get_timestamp_ns() + STRAGGLER_WAIT_NS;
    while (frames_rx < frames_tx && !rfc2544_is_cancelled(ctx) &&
           get_timestamp_ns() < drain_until) {
        note_poll(get_timestamp_ns(), &gaps);
        y1564_receive_measured(ctx, wctx, rx_pkts, service->service_id, warmup_last_tx_ns, seen,
                               &frames_rx, &bytes_rx, latency);
    }
    /* The test master's own socket dropping frames reads as FLR (D-STEM-116). */
    uint64_t kernel_drops = platform->take_kernel_drops ? platform->take_kernel_drops(wctx) : 0;
    if (kernel_drops > 0) {
        y1564_log(LOG_WARN,
                  "The test master's receive socket dropped %lu frames; the step counts them as "
                  "loss",
                  kernel_drops);
    }

    /* Calculate results */
    result->frames_tx         = frames_tx;
    result->frames_rx         = frames_rx;
    result->elapsed_sec       = elapsed;
    result->target_mbps       = rate_mbps;
    result->offered_mbps      = calc_rate_mbps(bytes_tx, elapsed);
    result->received_mbps     = calc_rate_mbps(bytes_rx, elapsed);
    result->generator_limited = information_rate_short(frames_tx, mean_size, rate_mbps, elapsed);
    result->host_delay        = host_delay(&gaps);
    result->host_frames       = kernel_drops + pacing_frames_made_up(pacer);

    if (frames_tx > 0) {
        /* Guard against underflow when rx > tx */
        if (frames_rx >= frames_tx) {
            result->flr_pct = 0.0;
        } else {
            result->flr_pct = 100.0 * (frames_tx - frames_rx) / frames_tx;
        }
    }

    latency_stats_t delay;
    latency_recorder_stats(latency, &delay);
    result->fd_avg_ms            = delay.avg_ns / 1e6;
    result->fd_min_ms            = delay.min_ns / 1e6;
    result->fd_max_ms            = delay.max_ns / 1e6;
    result->frames_timed         = delay.count;
    result->frames_untimed       = delay.untimed;
    result->percentile_error_pct = delay.percentile_error_pct;
    /* FDV is an upper quantile of delay minus the minimum (Y.1541 / Y.1563
     * 2-point FDV, MEF 10.3 Frame Delay Range), not max - min: one late frame
     * must not set a service's verdict (#1681). Nearest-rank 99.9th
     * percentile; below 1000 frames that is the maximum. */
    result->fdv_ms = (delay.p999_ns - delay.min_ns) / 1e6;

    y1564_log(LOG_DEBUG, "Step complete: tx=%lu, rx=%lu, FLR=%.4f%%, FD=%.2fms, FDV=%.2fms",
              frames_tx, frames_rx, result->flr_pct, result->fd_avg_ms, result->fdv_ms);

    /* Cleanup */
    free(seen);
    free(slots);
    free(latency);
    trial_timer_destroy(timer);
    pacing_destroy(pacer);
    free_y1564_templates(&templates);

    return 0;
}

/* ============================================================================
 * Rates Above the CIR (clause 8, B.2 and C.2)
 * ============================================================================ */

/* The rate the policing test offers: CIR + 125 % EIR, or 125 % CIR + EIR when the
 * EIR is under a fifth of the CIR. */
double y1564_policing_rate_mbps(double cir_mbps, double eir_mbps)
{
    return eir_mbps < 0.2 * cir_mbps ? 1.25 * cir_mbps + eir_mbps : cir_mbps + 1.25 * eir_mbps;
}

static int y1564_check_rate_once(rfc2544_ctx_t *ctx, const y1564_service_t *service,
                                 const char *name, double rate_mbps, double highest_mbps,
                                 y1564_rate_check_t *check)
{
    y1564_trial_t trial;
    int           ret = y1564_run_step(ctx, service, rate_mbps, ctx->config.y1564.step_duration_sec,
                                       Y1564_STEP_WARMUP_SEC, &trial);
    if (ret < 0) {
        y1564_log(LOG_ERROR, "%s test failed: %d", name, ret);
        return ret;
    }
    *check = (y1564_rate_check_t){
        .ran                = true,
        .target_rate_mbps   = trial.target_mbps,
        .offered_rate_mbps  = trial.offered_mbps,
        .received_rate_mbps = trial.received_mbps,
        .lowest_passing_mbps =
            service->sla.cir_mbps * (1.0 - service->sla.flr_threshold_pct / 100.0),
        .highest_passing_mbps = highest_mbps,
        .frames_tx            = trial.frames_tx,
        .frames_rx            = trial.frames_rx,
        .flr_pct              = trial.flr_pct,
        .generator_limited    = trial.generator_limited,
        .host_stall_max_ms    = trial.host_delay.stall_ms,
    };
    /* The stream is whole frames, so its rate is known to one frame a step. */
    const double one_frame_mbps =
        trial.frames_tx > 0 ? trial.offered_mbps / (double)trial.frames_tx : 0.0;
    check->passed = trial.frames_tx > 0 &&
                    check->received_rate_mbps + one_frame_mbps >= check->lowest_passing_mbps &&
                    check->received_rate_mbps - one_frame_mbps <= check->highest_passing_mbps;
    /* Too much coming through is the service's doing alone. Too little may be what
     * this computer did not offer, or sent ahead of the rate for a policer to drop. */
    const double host_mbps = fmax(check->target_rate_mbps - check->offered_rate_mbps, 0) +
                             (double)(trial.host_frames + 1) * one_frame_mbps;
    check->host_explains = !check->passed && trial.frames_rx > 0 &&
                           check->received_rate_mbps < check->lowest_passing_mbps &&
                           check->received_rate_mbps + host_mbps >= check->lowest_passing_mbps;
    y1564_log(LOG_INFO, "  %s: offered %.3f Mbps, received %.3f, passes from %.3f to %.3f", name,
              check->offered_rate_mbps, check->received_rate_mbps, check->lowest_passing_mbps,
              check->highest_passing_mbps);
    return 0;
}

/* One stream above the CIR. It is repeated as a step is. */
static int y1564_check_rate(rfc2544_ctx_t *ctx, const y1564_service_t *service, const char *name,
                            double rate_mbps, double highest_mbps, y1564_rate_check_t *check)
{
    int ret = y1564_check_rate_once(ctx, service, name, rate_mbps, highest_mbps, check);
    if (ret < 0 || !check->passed || !check->generator_limited || rfc2544_is_cancelled(ctx)) {
        return ret;
    }
    const first_attempt_t first = {
        .ran                = true,
        .offered_rate_mbps  = check->offered_rate_mbps,
        .received_rate_mbps = check->received_rate_mbps,
        .frames_tx          = check->frames_tx,
        .frames_rx          = check->frames_rx,
        .flr_pct            = check->flr_pct,
    };
    y1564_log(LOG_INFO, "  %s: this computer sent too little, repeating it once", name);
    ret = y1564_check_rate_once(ctx, service, name, rate_mbps, highest_mbps, check);
    check->first_attempt = first;
    return ret;
}

/* The EIR test, then the policing test; each only once what it builds on passed. */
static int y1564_checks_above_cir(rfc2544_ctx_t *ctx, const y1564_service_t *service,
                                  y1564_config_result_t *result, bool *passed)
{
    const double cir     = service->sla.cir_mbps;
    const double eir     = service->sla.eir_mbps;
    const double profile = cir + eir;
    if (*passed && eir > 0 && !rfc2544_is_cancelled(ctx)) {
        /* What was sent is at most the target, give or take the last frame. */
        int ret = y1564_check_rate(ctx, service, "EIR", profile, profile, &result->excess);
        if (ret < 0) {
            return ret;
        }
        *passed = result->excess.passed;
    }
    if (*passed && service->policing && !rfc2544_is_cancelled(ctx)) {
        int ret =
            y1564_check_rate(ctx, service, "Traffic policing", y1564_policing_rate_mbps(cir, eir),
                             profile * (1.0 + Y1564_POLICING_MARGIN), &result->policing);
        if (ret < 0) {
            return ret;
        }
        *passed = result->policing.passed;
    }
    return 0;
}

/* ============================================================================
 * Service Configuration Test
 * ============================================================================ */

static int y1564_config_step_once(rfc2544_ctx_t *ctx, const y1564_service_t *service, int step,
                                  y1564_step_result_t *sr)
{
    const y1564_config_t *config    = &ctx->config.y1564;
    double                step_pct  = config->config_steps[step];
    double                step_rate = service->sla.cir_mbps * step_pct / 100.0;

    y1564_log(LOG_INFO, "  Step %d: %.0f%% CIR (%.2f Mbps)", step + 1, step_pct, step_rate);

    /* Run the step trial */
    y1564_trial_t trial;
    int           ret = y1564_run_step(ctx, service, step_rate, config->step_duration_sec,
                                       Y1564_STEP_WARMUP_SEC, &trial);

    if (ret < 0) {
        y1564_log(LOG_ERROR, "Step %d failed: %d", step + 1, ret);
        return ret;
    }

    /* Check for cancellation */
    if (rfc2544_is_cancelled(ctx)) {
        return -ECANCELED;
    }

    /* Store step result */
    sr->step               = step + 1;
    sr->offered_rate_pct   = step_pct;
    sr->target_rate_mbps   = trial.target_mbps;
    sr->offered_rate_mbps  = trial.offered_mbps;
    sr->received_rate_mbps = trial.received_mbps;
    sr->generator_limited  = trial.generator_limited;
    sr->frames_tx          = trial.frames_tx;
    sr->frames_rx          = trial.frames_rx;
    sr->flr_pct            = trial.flr_pct;
    sr->fd_avg_ms          = trial.fd_avg_ms;
    sr->fd_min_ms          = trial.fd_min_ms;
    sr->fd_max_ms          = trial.fd_max_ms;
    sr->fdv_ms             = trial.fdv_ms;
    sr->host_stall_max_ms  = trial.host_delay.stall_ms;

    /* A step that put nothing on the wire measured nothing: FLR, FD and FDV
     * keep their zero initial values, which every threshold accepts (#1482). */
    bool measured = trial.frames_tx > 0;
    if (!measured) {
        y1564_log(LOG_ERROR, "Step %d transmitted no frames (frame size %u)", step + 1,
                  service->frame_size);
    }
    /* With no frame back, FD and FDV are zero for want of a sample (#1732).
     * With a frame back that could not be timed, they do not cover the step. */
    sr->frames_timed         = trial.frames_timed;
    sr->frames_untimed       = trial.frames_untimed;
    sr->percentile_error_pct = trial.percentile_error_pct;
    sr->delay_measured       = trial.frames_timed > 0 && trial.frames_untimed == 0;
    sr->flr_pass             = measured && (trial.flr_pct <= service->sla.flr_threshold_pct);
    sr->fd_pass       = sr->delay_measured && (trial.fd_avg_ms <= service->sla.fd_threshold_ms);
    sr->fdv_pass      = sr->delay_measured && (trial.fdv_ms <= service->sla.fdv_threshold_ms);
    sr->step_pass     = sr->flr_pass && sr->fd_pass && sr->fdv_pass;
    sr->host_limited  = measured && y1564_host_limited(trial.host_delay.most_ms, &service->sla);
    sr->host_explains = !sr->step_pass && y1564_host_explains(&trial, &service->sla);

    y1564_log(LOG_INFO, "    Result: FLR=%.4f%%, FD=%.2fms, FDV=%.2fms of %llu frames timed%s",
              sr->flr_pct, sr->fd_avg_ms, sr->fdv_ms, (unsigned long long)sr->frames_timed,
              sr->host_limited ? " [host limited]" : "");
    return 0;
}

/* One step. When this computer sent too little of one that met every limit, the step
 * proved less than it was for, and is sent once more. One that missed a limit stands:
 * trying again could hide a loss. */
static int y1564_config_step(rfc2544_ctx_t *ctx, const y1564_service_t *service, int step,
                             y1564_step_result_t *sr)
{
    int ret = y1564_config_step_once(ctx, service, step, sr);
    if (ret < 0 || !sr->step_pass || !sr->generator_limited) {
        return ret;
    }
    const first_attempt_t first = {
        .ran                = true,
        .offered_rate_mbps  = sr->offered_rate_mbps,
        .received_rate_mbps = sr->received_rate_mbps,
        .frames_tx          = sr->frames_tx,
        .frames_rx          = sr->frames_rx,
        .flr_pct            = sr->flr_pct,
    };
    y1564_log(LOG_INFO, "  Step %d: this computer sent too little, repeating it once", step + 1);
    ret               = y1564_config_step_once(ctx, service, step, sr);
    sr->first_attempt = first;
    return ret;
}

int y1564_config_test(rfc2544_ctx_t *ctx, const y1564_service_t *service,
                      y1564_config_result_t *result)
{
    if (!ctx || !service || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    result->service_id = service->service_id;

    y1564_log(LOG_INFO, "Service Configuration Test: service=%u (%s), CIR=%.2f Mbps",
              service->service_id, service->service_name, service->sla.cir_mbps);

    bool all_steps_pass = true;

    /* Run each step */
    for (int step = 0; step < Y1564_CONFIG_STEPS; step++) {
        const int ret = y1564_config_step(ctx, service, step, &result->steps[step]);
        if (ret < 0) {
            return ret;
        }
        all_steps_pass = all_steps_pass && result->steps[step].step_pass;
    }

    int above_ret = y1564_checks_above_cir(ctx, service, result, &all_steps_pass);
    if (above_ret < 0) {
        return above_ret;
    }
    result->service_pass = all_steps_pass;

    y1564_log(LOG_INFO, "Service Configuration Test finished: service=%u (%s)", service->service_id,
              service->service_name);

    return 0;
}

/* ============================================================================
 * Service Performance Test
 * ============================================================================ */

int y1564_perf_test(rfc2544_ctx_t *ctx, const y1564_service_t *service, uint32_t duration_sec,
                    y1564_perf_result_t *result)
{
    if (!ctx || !service || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    result->service_id   = service->service_id;
    result->duration_sec = duration_sec;

    uint32_t warmup_sec = 5; /* 5 second warmup for performance test */

    y1564_log(LOG_INFO, "Service Performance Test: service=%u (%s), CIR=%.2f Mbps, duration=%um",
              service->service_id, service->service_name, service->sla.cir_mbps, duration_sec / 60);

    /* Run performance trial at full CIR */
    y1564_trial_t trial;
    int ret = y1564_run_step(ctx, service, service->sla.cir_mbps, duration_sec, warmup_sec, &trial);

    if (ret < 0) {
        y1564_log(LOG_ERROR, "Performance test failed: %d", ret);
        return ret;
    }

    if (rfc2544_is_cancelled(ctx)) {
        return -ECANCELED;
    }

    /* Store results */
    result->target_rate_mbps   = trial.target_mbps;
    result->offered_rate_mbps  = trial.offered_mbps;
    result->received_rate_mbps = trial.received_mbps;
    result->generator_limited  = trial.generator_limited;
    result->frames_tx          = trial.frames_tx;
    result->frames_rx          = trial.frames_rx;
    result->flr_pct            = trial.flr_pct;
    result->fd_avg_ms          = trial.fd_avg_ms;
    result->fd_min_ms          = trial.fd_min_ms;
    result->fd_max_ms          = trial.fd_max_ms;
    result->fdv_ms             = trial.fdv_ms;
    result->host_stall_max_ms  = trial.host_delay.stall_ms;

    /* As in the configuration test, nothing sent is nothing measured (#1482). */
    bool measured = trial.frames_tx > 0;
    if (!measured) {
        y1564_log(LOG_ERROR, "Performance test transmitted no frames (frame size %u)",
                  service->frame_size);
    }
    result->frames_timed         = trial.frames_timed;
    result->frames_untimed       = trial.frames_untimed;
    result->percentile_error_pct = trial.percentile_error_pct;
    result->delay_measured       = trial.frames_timed > 0 && trial.frames_untimed == 0;
    result->flr_pass             = measured && (trial.flr_pct <= service->sla.flr_threshold_pct);
    result->fd_pass  = result->delay_measured && (trial.fd_avg_ms <= service->sla.fd_threshold_ms);
    result->fdv_pass = result->delay_measured && (trial.fdv_ms <= service->sla.fdv_threshold_ms);
    result->service_pass  = result->flr_pass && result->fd_pass && result->fdv_pass;
    result->host_limited  = measured && y1564_host_limited(trial.host_delay.most_ms, &service->sla);
    result->host_explains = !result->service_pass && y1564_host_explains(&trial, &service->sla);

    y1564_log(LOG_INFO,
              "Service Performance Test finished: FLR=%.4f%%, FD=%.2fms, FDV=%.2fms of %llu "
              "frames timed%s",
              result->flr_pct, result->fd_avg_ms, result->fdv_ms,
              (unsigned long long)result->frames_timed,
              result->host_limited ? " [host limited]" : "");

    return 0;
}

/* ============================================================================
 * Multi-Service Test
 * ============================================================================ */

int y1564_multi_service_test(rfc2544_ctx_t *ctx, const y1564_service_t *services,
                             uint32_t service_count, y1564_config_result_t *config_results,
                             y1564_perf_result_t *perf_results)
{
    if (!ctx || !services || service_count == 0) {
        return -EINVAL;
    }

    if (service_count > Y1564_MAX_SERVICES) {
        y1564_log(LOG_ERROR, "Too many services: %u (max %d)", service_count, Y1564_MAX_SERVICES);
        return -EINVAL;
    }

    const y1564_config_t *y1564_cfg = &ctx->config.y1564;
    int                   ret       = 0;

    y1564_log(LOG_INFO, "=================================================================");
    y1564_log(LOG_INFO, "ITU-T Y.1564 Multi-Service Test");
    y1564_log(LOG_INFO, "=================================================================");
    y1564_log(LOG_INFO, "Services: %u", service_count);

    /* Phase 1: Service Configuration Tests */
    if (y1564_cfg->run_config_test && config_results) {
        y1564_log(LOG_INFO, "");
        y1564_log(LOG_INFO, "-----------------------------------------------------------------");
        y1564_log(LOG_INFO, "Phase 1: Service Configuration Tests");
        y1564_log(LOG_INFO, "-----------------------------------------------------------------");

        for (uint32_t i = 0; i < service_count && !rfc2544_is_cancelled(ctx); i++) {
            const y1564_service_t *svc = &services[i];
            if (!svc->enabled) {
                continue;
            }

            ret = y1564_config_test(ctx, svc, &config_results[i]);
            if (ret < 0 && ret != -ECANCELED) {
                y1564_log(LOG_ERROR, "Config test failed for service %u: %d", svc->service_id, ret);
                return ret;
            }
        }
    }

    /* Phase 2: Service Performance Tests */
    if (y1564_cfg->run_perf_test && perf_results && !rfc2544_is_cancelled(ctx)) {
        y1564_log(LOG_INFO, "");
        y1564_log(LOG_INFO, "-----------------------------------------------------------------");
        y1564_log(LOG_INFO, "Phase 2: Service Performance Tests");
        y1564_log(LOG_INFO, "-----------------------------------------------------------------");

        uint32_t perf_duration = y1564_cfg->perf_duration_sec;

        for (uint32_t i = 0; i < service_count && !rfc2544_is_cancelled(ctx); i++) {
            const y1564_service_t *svc = &services[i];
            if (!svc->enabled) {
                continue;
            }

            ret = y1564_perf_test(ctx, svc, perf_duration, &perf_results[i]);
            if (ret < 0 && ret != -ECANCELED) {
                y1564_log(LOG_ERROR, "Perf test failed for service %u: %d", svc->service_id, ret);
                return ret;
            }
        }
    }

    if (rfc2544_is_cancelled(ctx)) {
        y1564_log(LOG_WARN, "Test cancelled by user");
        return -ECANCELED;
    }

    y1564_log(LOG_INFO, "");
    y1564_log(LOG_INFO, "=================================================================");
    y1564_log(LOG_INFO, "Y.1564 Test Complete");
    y1564_log(LOG_INFO, "=================================================================");

    return 0;
}

/* ============================================================================
 * Results Printing
 * ============================================================================ */

void y1564_print_results(const y1564_config_result_t *config_results,
                         const y1564_perf_result_t *perf_results, uint32_t service_count,
                         stats_format_t format)
{
    /* JSON format */
    if (format == STATS_FORMAT_JSON) {
        printf("{\"type\":\"y1564\",\"service_count\":%u,\"config_results\":[", service_count);
        if (config_results) {
            for (uint32_t s = 0; s < service_count; s++) {
                const y1564_config_result_t *cr = &config_results[s];
                if (s > 0) {
                    printf(",");
                }
                printf("{\"service_id\":%u,\"service_pass\":%s,\"steps\":[", cr->service_id,
                       cr->service_pass ? "true" : "false");
                for (int i = 0; i < Y1564_CONFIG_STEPS; i++) {
                    const y1564_step_result_t *sr = &cr->steps[i];
                    if (i > 0) {
                        printf(",");
                    }
                    printf("{\"step\":%u,\"offered_rate_pct\":%.1f,\"received_rate_mbps\":%.2f,"
                           "\"frames_tx\":%" PRIu64 ",\"frames_rx\":%" PRIu64 ",\"flr_pct\":%.4f,"
                           "\"fd_avg_ms\":%.2f,\"fd_min_ms\":%.2f,\"fd_max_ms\":%.2f,"
                           "\"fdv_ms\":%.2f,\"host_stall_max_ms\":%.2f,\"host_limited\":%s,"
                           "\"delay_measured\":%s,\"flr_pass\":%s,\"fd_pass\":%s,\"fdv_pass\":%s,"
                           "\"step_pass\":%s}",
                           sr->step, sr->offered_rate_pct, sr->received_rate_mbps, sr->frames_tx,
                           sr->frames_rx, sr->flr_pct, sr->fd_avg_ms, sr->fd_min_ms, sr->fd_max_ms,
                           sr->fdv_ms, sr->host_stall_max_ms, sr->host_limited ? "true" : "false",
                           sr->delay_measured ? "true" : "false", sr->flr_pass ? "true" : "false",
                           sr->fd_pass ? "true" : "false", sr->fdv_pass ? "true" : "false",
                           sr->step_pass ? "true" : "false");
                }
                printf("]}");
            }
        }
        printf("],\"perf_results\":[");
        if (perf_results) {
            for (uint32_t s = 0; s < service_count; s++) {
                const y1564_perf_result_t *pr = &perf_results[s];
                if (s > 0) {
                    printf(",");
                }
                printf("{\"service_id\":%u,\"duration_sec\":%u,\"frames_tx\":%" PRIu64 ","
                       "\"frames_rx\":%" PRIu64 ",\"flr_pct\":%.4f,\"fd_avg_ms\":%.2f,"
                       "\"fd_min_ms\":%.2f,\"fd_max_ms\":%.2f,\"fdv_ms\":%.2f,"
                       "\"host_stall_max_ms\":%.2f,\"host_limited\":%s,\"delay_measured\":%s,"
                       "\"flr_pass\":%s,\"fd_pass\":%s,\"fdv_pass\":%s,\"service_pass\":%s}",
                       pr->service_id, pr->duration_sec, pr->frames_tx, pr->frames_rx, pr->flr_pct,
                       pr->fd_avg_ms, pr->fd_min_ms, pr->fd_max_ms, pr->fdv_ms,
                       pr->host_stall_max_ms, pr->host_limited ? "true" : "false",
                       pr->delay_measured ? "true" : "false", pr->flr_pass ? "true" : "false",
                       pr->fd_pass ? "true" : "false", pr->fdv_pass ? "true" : "false",
                       pr->service_pass ? "true" : "false");
            }
        }
        printf("]}\n");
        return;
    }

    /* CSV format */
    if (format == STATS_FORMAT_CSV) {
        printf(
            "service_id,test_phase,step,offered_pct,received_mbps,flr_pct,fd_ms,fdv_ms,result\n");
        if (config_results) {
            for (uint32_t s = 0; s < service_count; s++) {
                const y1564_config_result_t *cr = &config_results[s];
                for (int i = 0; i < Y1564_CONFIG_STEPS; i++) {
                    const y1564_step_result_t *sr = &cr->steps[i];
                    printf("%u,config,%u,%.0f,%.2f,%.4f,%.2f,%.2f,%s\n", cr->service_id, sr->step,
                           sr->offered_rate_pct, sr->received_rate_mbps, sr->flr_pct, sr->fd_avg_ms,
                           sr->fdv_ms, sr->step_pass ? "PASS" : "FAIL");
                }
            }
        }
        if (perf_results) {
            for (uint32_t s = 0; s < service_count; s++) {
                const y1564_perf_result_t *pr = &perf_results[s];
                double                     rate_mbps =
                    pr->duration_sec > 0 ? (double)pr->frames_tx * 8 / pr->duration_sec / 1e6 : 0.0;
                printf("%u,perf,0,100,%.2f,%.4f,%.2f,%.2f,%s\n", pr->service_id, rate_mbps,
                       pr->flr_pct, pr->fd_avg_ms, pr->fdv_ms, pr->service_pass ? "PASS" : "FAIL");
            }
        }
        return;
    }

    /* Default: TEXT format */
    printf("\n");
    printf("=================================================================\n");
    printf("ITU-T Y.1564 Test Results\n");
    printf("=================================================================\n");

    /* Service Configuration Test Results */
    if (config_results) {
        printf("\nService Configuration Test Results\n");
        printf("-----------------------------------------------------------------\n");

        for (uint32_t s = 0; s < service_count; s++) {
            const y1564_config_result_t *cr = &config_results[s];

            printf("\nService %u: %s\n", cr->service_id, cr->service_pass ? "PASS" : "FAIL");
            printf("%-6s %8s %12s %15s %12s %10s %10s %10s %8s\n", "Step", "% CIR", "Rate (Mbps)",
                   "Frames TX", "FLR (%)", "FD (ms)", "FDV (ms)", "Status", "Result");
            printf("-----------------------------------------------------------------\n");

            for (int i = 0; i < Y1564_CONFIG_STEPS; i++) {
                const y1564_step_result_t *sr = &cr->steps[i];
                printf("%-6u %7.0f%% %12.2f %15" PRIu64 " %11.4f%% %10.2f %10.2f %10s %8s%s\n",
                       sr->step, sr->offered_rate_pct, sr->received_rate_mbps, sr->frames_tx,
                       sr->flr_pct, sr->fd_avg_ms, sr->fdv_ms, sr->step_pass ? "PASS" : "FAIL",
                       (sr->flr_pass && sr->fd_pass && sr->fdv_pass) ? "OK" : "FAIL",
                       sr->host_limited ? "  HOST LIMITED" : "");
            }
        }
    }

    /* Service Performance Test Results */
    if (perf_results) {
        printf("\nService Performance Test Results\n");
        printf("-----------------------------------------------------------------\n");
        printf("%-10s %12s %15s %12s %10s %10s %8s\n", "Service", "Duration", "Frames TX",
               "FLR (%)", "FD (ms)", "FDV (ms)", "Result");
        printf("-----------------------------------------------------------------\n");

        for (uint32_t s = 0; s < service_count; s++) {
            const y1564_perf_result_t *pr = &perf_results[s];
            printf("%-10u %10um %15" PRIu64 " %11.4f%% %10.2f %10.2f %8s%s\n", pr->service_id,
                   pr->duration_sec / 60, pr->frames_tx, pr->flr_pct, pr->fd_avg_ms, pr->fdv_ms,
                   pr->service_pass ? "PASS" : "FAIL", pr->host_limited ? "  HOST LIMITED" : "");
        }
    }

    printf("\n");
    printf("=================================================================\n");

    /* Summary */
    bool all_pass = true;
    if (config_results) {
        for (uint32_t s = 0; s < service_count; s++) {
            if (!config_results[s].service_pass) {
                all_pass = false;
                break;
            }
        }
    }
    if (perf_results && all_pass) {
        for (uint32_t s = 0; s < service_count; s++) {
            if (!perf_results[s].service_pass) {
                all_pass = false;
                break;
            }
        }
    }

    printf("Overall Result: %s\n",
           all_pass ? "ALL SERVICES PASSED" : "ONE OR MORE SERVICES FAILED");
    printf("=================================================================\n");
}
