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
    uint64_t (*tx_waiting)(worker_ctx_t *wctx);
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
                                              uint16_t dst_port, uint32_t service_id, uint8_t dscp,
                                              vlan_tag_t tag);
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
uint64_t      pacing_host_frames(const pacing_ctx_t *ctx);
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
        t->payloads[i] = y1564_create_packet_template(
            t->buffers[i], packet_size, src_mac, dst_mac, src_ip, dst_ip, source_port, remote_port,
            service->service_id, ctx->dscp, ctx->vlan_tag);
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

    config->step_duration_sec = 60;
}

/* ============================================================================
 * Y.1564 Step Trial Execution
 * ============================================================================ */

/**
 * Y.1564 step trial result (internal)
 */
#define Y1564_STEP_WARMUP_SEC 2
#define Y1564_PERF_WARMUP_SEC 5

#define Y1564_SLOT_SIZE ((size_t)(IMIX_MAX_FRAME_SIZE - RFC2544_FCS_SIZE))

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

/* One service's part of a trial: what it sends and what came back of it. */
typedef struct {
    const y1564_service_t *service;
    double                 rate_mbps;
    imix_config_t          mix;
    double                 mean_size;
    double                 share; /* Of the frames of all services */
    y1564_templates_t      templates;
    uint32_t               seq_num;
    uint64_t               frames_tx;
    uint64_t               bytes_tx;
    uint64_t               frames_rx;
    uint64_t               bytes_rx;
    frames_seen_t         *seen;
    latency_recorder_t    *latency;
} y1564_stream_t;

/* Whose frame goes out in each slot of the one pacer that all services share, and of which
 * size. A pacer each would let frames fall due together, and the wait for the line would
 * count as the path's delay. */
typedef struct {
    uint64_t        slots;
    uint64_t        taken[Y1564_MAX_SERVICES];
    imix_schedule_t sizes[Y1564_MAX_SERVICES];
} y1564_schedule_t;

static void y1564_schedule_init(y1564_schedule_t *schedule, const y1564_stream_t *streams,
                                uint32_t count)
{
    memset(schedule, 0, sizeof(*schedule));
    for (uint32_t s = 0; s < count; s++) {
        imix_schedule_init(&schedule->sizes[s], &streams[s].mix);
    }
}

/* Of the services that have had less than their share, the one whose next frame is due
 * first. None is ever a whole frame away from its share (Tijdeman's schedule). */
static uint32_t y1564_schedule_next(y1564_schedule_t *schedule, const y1564_stream_t *streams,
                                    uint32_t count)
{
    uint32_t next     = 0;
    double   next_due = INFINITY;
    schedule->slots++;
    for (uint32_t s = 0; s < count; s++) {
        const double taken = (double)schedule->taken[s];
        const double due   = (taken + 1.0) / streams[s].share;
        if (streams[s].share * (double)schedule->slots > taken && due < next_due) {
            next     = s;
            next_due = due;
        }
    }
    schedule->taken[next]++;
    return next;
}

/* Frames due that the card did not take are the next ones due, or a service would lose
 * more than its share of them. */
static void y1564_schedule_unsend(y1564_schedule_t *schedule, const y1564_schedule_t *before,
                                  const y1564_stream_t *streams, uint32_t count, uint32_t sent)
{
    *schedule = *before;
    for (uint32_t i = 0; i < sent; i++) {
        imix_schedule_next(&schedule->sizes[y1564_schedule_next(schedule, streams, count)]);
    }
}

/**
 * Drain one receive batch, counting for each service its frames sent inside the
 * measured window.
 *
 * A frame stamped during warmup, or by an earlier step, can come back after
 * the counters reset; it was never counted as sent, so counting it on receipt
 * hides real loss (#1457). The TX timestamp it carries tells them apart.
 *
 * @param warmup_last_tx_ns TX timestamp of the last frame stamped before the
 *                          measured window
 */
static void y1564_receive_measured(rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *rx_pkts,
                                   y1564_stream_t *streams, uint32_t count,
                                   uint64_t warmup_last_tx_ns)
{
    int recv_count = ctx->platform->recv_batch(wctx, rx_pkts, 64);
    for (int i = 0; i < recv_count; i++) {
        uint32_t       len;
        vlan_tags_t    tags;
        const uint8_t *data = untagged_frame(ctx, &rx_pkts[i], &len, &tags);
        if (!y1564_is_valid_response(data, len)) {
            continue;
        }
        const uint32_t service_id = y1564_get_service_id(data, len);
        uint32_t       s          = 0;
        while (s < count && streams[s].service->service_id != service_id) {
            s++;
        }
        uint64_t tx_ts = y1564_get_tx_timestamp(data, len);
        if (s == count || tx_ts <= warmup_last_tx_ns) {
            continue;
        }
        y1564_stream_t *stream = &streams[s];
        /* Once however often it comes back, as in core.c (stem#2534). */
        if (!frames_seen_first(stream->seen, y1564_get_seq_num(data, len))) {
            continue;
        }
        stream->frames_rx++;
        note_marks(ctx, data, tags);
        /* As it was sent: a tag lost on the way is no lost rate. */
        stream->bytes_rx += len + (ctx->vlan_tag != 0 ? VLAN_HDR_LEN : 0) + RFC2544_FCS_SIZE;
        latency_record(stream->latency, tx_ts, rx_pkts[i].timestamp);
    }
    if (recv_count > 0) {
        ctx->platform->release_batch(wctx, rx_pkts, recv_count);
    }
}

static bool y1564_all_back(const y1564_stream_t *streams, uint32_t count)
{
    for (uint32_t s = 0; s < count; s++) {
        if (streams[s].frames_rx < streams[s].frames_tx) {
            return false;
        }
    }
    return true;
}

static int y1564_open_stream(const rfc2544_ctx_t *ctx, y1564_stream_t *stream,
                             const y1564_service_t *service, double rate_mbps)
{
    if (rate_mbps <= 0) {
        y1564_log(LOG_ERROR, "Service %u: the rate must be above 0", service->service_id);
        return -EINVAL;
    }
    /* A fixed frame size is the one-entry case of an EMIX stream. */
    const imix_config_t fixed = {.entry_count = 1, .entries = {{service->frame_size, 1}}};
    stream->service           = service;
    stream->rate_mbps         = rate_mbps;
    stream->mix               = service->emix.entry_count > 0 ? service->emix : fixed;
    if (imix_validate(&stream->mix, EXTENDED_MIN_FRAME_SIZE) < 0) {
        y1564_log(LOG_ERROR, "Service %u: frame sizes must be %d to %d bytes", service->service_id,
                  EXTENDED_MIN_FRAME_SIZE, IMIX_MAX_FRAME_SIZE);
        return -EINVAL;
    }
    stream->mean_size = imix_mean_frame_size(&stream->mix);
    stream->latency   = latency_recorder_create();
    stream->seen      = frames_seen_create();
    if (!stream->latency || !stream->seen) {
        return -ENOMEM;
    }
    return build_y1564_templates(ctx, service, &stream->mix, &stream->templates);
}

static void y1564_close_streams(y1564_stream_t *streams, uint32_t count)
{
    for (uint32_t s = 0; s < count; s++) {
        free(streams[s].seen);
        free(streams[s].latency);
        free_y1564_templates(&streams[s].templates);
    }
}

/* A pacer for the frames of all services, and each service's share of them. */
static pacing_ctx_t *y1564_create_pacer(uint64_t line_rate, y1564_stream_t *streams, uint32_t count,
                                        int *error)
{
    double load_pct   = 0;
    double frames     = 0; /* In a microsecond */
    double frame_bits = 0;
    for (uint32_t s = 0; s < count; s++) {
        /* The CIR is an information rate; what the line carries for it is more. */
        load_pct +=
            information_rate_load_pct(line_rate, streams[s].mean_size, streams[s].rate_mbps);
        streams[s].share = streams[s].rate_mbps / (streams[s].mean_size * 8.0);
        frames += streams[s].share;
        frame_bits += streams[s].rate_mbps;
    }
    if (load_pct > 100.0 + LOAD_EPSILON_PCT) {
        y1564_log(LOG_ERROR, "%.2f Mbps with preamble and gap needs %.1f%% of the line", frame_bits,
                  load_pct);
        *error = -ERANGE;
        return NULL;
    }
    for (uint32_t s = 0; s < count; s++) {
        streams[s].share /= frames;
    }
    *error = -ENOMEM;
    return pacing_create(line_rate, frame_bits / frames / 8.0, load_pct);
}

static void y1564_trial_result(const y1564_stream_t *stream, double elapsed_sec,
                               y1564_trial_t *result)
{
    result->frames_tx         = stream->frames_tx;
    result->frames_rx         = stream->frames_rx;
    result->elapsed_sec       = elapsed_sec;
    result->target_mbps       = stream->rate_mbps;
    result->offered_mbps      = calc_rate_mbps(stream->bytes_tx, elapsed_sec);
    result->received_mbps     = calc_rate_mbps(stream->bytes_rx, elapsed_sec);
    result->generator_limited = information_rate_short(stream->frames_tx, stream->mean_size,
                                                       stream->rate_mbps, elapsed_sec);
    if (stream->frames_rx < stream->frames_tx) {
        result->flr_pct =
            100.0 * (double)(stream->frames_tx - stream->frames_rx) / (double)stream->frames_tx;
    }

    latency_stats_t delay;
    latency_recorder_stats(stream->latency, &delay);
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

    y1564_log(LOG_DEBUG, "Service %u: tx=%lu, rx=%lu, FLR=%.4f%%, FD=%.2fms, FDV=%.2fms",
              stream->service->service_id, result->frames_tx, result->frames_rx, result->flr_pct,
              result->fd_avg_ms, result->fdv_ms);
}

/* Send the frames of all services on one line at once, and measure each for itself. */
static int y1564_run_streams(rfc2544_ctx_t *ctx, y1564_stream_t *streams, uint32_t count,
                             pacing_ctx_t *pacer, trial_timer_t *timer, uint8_t *slots,
                             y1564_trial_t *results)
{
    const platform_ops_t *platform = rfc2544_get_platform(ctx);
    worker_ctx_t         *wctx     = rfc2544_get_worker(ctx, 0);
    packet_t              tx_pkts[TX_BURST_MAX];
    uint32_t              tx_owner[TX_BURST_MAX] = {0};
    packet_t              rx_pkts[64];
    memset(rx_pkts, 0, sizeof(rx_pkts));

    uint64_t         warmup_last_tx_ns = 0;
    poll_gaps_t      gaps              = {0};
    bool             in_measurement    = false;
    y1564_schedule_t schedule;
    y1564_schedule_init(&schedule, streams, count);

    trial_timer_start(timer);
    pacing_reset(pacer);

    while (!trial_timer_expired(timer) && !rfc2544_is_cancelled(ctx)) {
        /* Check warmup completion */
        if (!in_measurement && !trial_timer_in_warmup(timer)) {
            in_measurement = true;
            for (uint32_t s = 0; s < count; s++) {
                streams[s].frames_rx = 0;
                streams[s].bytes_rx  = 0;
                latency_recorder_reset(streams[s].latency);
            }
            gaps.last_ns = 0;
            y1564_schedule_init(&schedule, streams, count);
            pacing_reset(pacer);
            if (platform->take_kernel_drops) {
                platform->take_kernel_drops(wctx);
            }
        }

        /* TX: send every frame the pacer says is due */
        uint64_t               tx_ts;
        const uint32_t         burst        = claim_burst(ctx, wctx, pacer, &tx_ts);
        const y1564_schedule_t before_burst = schedule;
        for (uint32_t i = 0; i < burst; i++) {
            const uint32_t  owner  = y1564_schedule_next(&schedule, streams, count);
            y1564_stream_t *stream = &streams[owner];
            const uint32_t  entry  = imix_schedule_next(&schedule.sizes[owner]);
            const uint8_t  *buffer = stream->templates.buffers[entry];
            const size_t    offset = (uint8_t *)stream->templates.payloads[entry] - buffer;
            uint8_t        *slot   = slots + (size_t)i * Y1564_SLOT_SIZE;
            const uint32_t  len    = stream->mix.entries[entry].frame_size - RFC2544_FCS_SIZE;
            memcpy(slot, buffer, len);
            y1564_stamp_packet((y1564_payload_t *)(slot + offset), stream->seq_num, tx_ts);
            tx_owner[i] = owner;
            tx_pkts[i]  = (packet_t){
                 .data = slot, .len = len, .timestamp = tx_ts, .seq_num = stream->seq_num};
            stream->seq_num++;
        }
        const int      ret  = send_burst(ctx, wctx, pacer, tx_pkts, burst);
        const uint32_t sent = ret > 0 ? (uint32_t)ret : 0;
        if (sent < burst) {
            y1564_schedule_unsend(&schedule, &before_burst, streams, count, sent);
            for (uint32_t i = sent; i < burst; i++) {
                streams[tx_owner[i]].seq_num--;
            }
        }
        if (!in_measurement) {
            /* The measured frames are numbered from 0. */
            warmup_last_tx_ns = tx_ts;
            for (uint32_t s = 0; s < count; s++) {
                streams[s].seq_num = 0;
            }
        } else if (sent > 0) {
            note_sent(tx_ts, get_timestamp_ns(), sent, &gaps);
            for (uint32_t i = 0; i < sent; i++) {
                streams[tx_owner[i]].frames_tx++;
                streams[tx_owner[i]].bytes_tx += tx_pkts[i].len + RFC2544_FCS_SIZE;
            }
        }

        /* Receive until the next send slot comes, so a reply is timed as it
         * arrives rather than when the pacer next wakes (#1681). */
        do {
            if (in_measurement) {
                note_poll(get_timestamp_ns(), &gaps);
            }
            y1564_receive_measured(ctx, wctx, rx_pkts, streams, count, warmup_last_tx_ns);
        } while (!pacing_due(pacer) && !rfc2544_is_cancelled(ctx));
    }

    /* The wait for stragglers below sends nothing, so it is not part of the time
     * the rate is over. */
    const double elapsed = trial_timer_elapsed(timer);

    /* Collect the replies still in flight, polling rather than sleeping so a
     * late reply is timed as it arrives (#1681). */
    uint64_t drain_until = get_timestamp_ns() + STRAGGLER_WAIT_NS;
    while (!y1564_all_back(streams, count) && !rfc2544_is_cancelled(ctx) &&
           get_timestamp_ns() < drain_until) {
        note_poll(get_timestamp_ns(), &gaps);
        y1564_receive_measured(ctx, wctx, rx_pkts, streams, count, warmup_last_tx_ns);
    }
    /* The test master's own socket dropping frames reads as FLR (D-STEM-116). */
    const uint64_t kernel_drops =
        platform->take_kernel_drops ? kernel_drops_or_none(platform->take_kernel_drops(wctx)) : 0;
    if (kernel_drops > 0) {
        y1564_log(LOG_WARN,
                  "The test master's receive socket dropped %lu frames; the step counts them as "
                  "loss",
                  kernel_drops);
    }

    const host_delay_t delay       = stream_host_delay(&gaps, pacer);
    const double       host_frames = (double)pacing_host_frames(pacer);
    for (uint32_t s = 0; s < count; s++) {
        y1564_trial_result(&streams[s], elapsed, &results[s]);
        results[s].host_delay = delay;
        /* Whose frames the socket dropped is not known: it can have been any service's. */
        results[s].host_frames = kernel_drops + (uint64_t)ceil(host_frames * streams[s].share);
    }
    return 0;
}

/**
 * Run one trial with every service at once
 *
 * @param ctx          Test context
 * @param services     Service configurations, each with its own service_id
 * @param rates_mbps   Target rate of each, in Mbps
 * @param count        How many, up to Y1564_MAX_SERVICES
 * @param duration_sec Trial duration
 * @param warmup_sec   Warmup period
 * @param results      Output trial result of each service
 * @return 0 on success, negative on error
 */
static int y1564_run_trial(rfc2544_ctx_t *ctx, const y1564_service_t *services,
                           const double *rates_mbps, uint32_t count, uint32_t duration_sec,
                           uint32_t warmup_sec, y1564_trial_t *results)
{
    memset(results, 0, count * sizeof(*results));

    /* The daemon runs Y.1564 on a fresh context, which no RFC 2544 entry
     * point has prepared (#1411). */
    int ret = rfc2544_prepare_platform(ctx);
    if (ret < 0) {
        y1564_log(LOG_ERROR, "Failed to prepare a platform: %d", ret);
        return ret;
    }
    if (!rfc2544_get_platform(ctx) || !rfc2544_get_worker(ctx, 0)) {
        return -EINVAL;
    }
    const uint64_t line_rate = rfc2544_get_line_rate_ctx(ctx);
    if (line_rate == 0) {
        y1564_log(LOG_ERROR, "Invalid line rate (0) - cannot calculate rate percentage");
        return -EINVAL;
    }

    y1564_stream_t streams[Y1564_MAX_SERVICES] = {0};
    pacing_ctx_t  *pacer                       = NULL;
    trial_timer_t *timer                       = NULL;
    uint8_t       *slots                       = NULL;
    for (uint32_t s = 0; ret == 0 && s < count; s++) {
        ret = y1564_open_stream(ctx, &streams[s], &services[s], rates_mbps[s]);
    }
    if (ret == 0) {
        pacer = y1564_create_pacer(line_rate, streams, count, &ret);
    }
    if (pacer) {
        timer = trial_timer_create(duration_sec, warmup_sec);
        /* One copy of a template per frame of a burst, as in run_trial_mix. */
        slots = malloc((size_t)TX_BURST_MAX * Y1564_SLOT_SIZE);
        ret = timer && slots ? y1564_run_streams(ctx, streams, count, pacer, timer, slots, results)
                             : -ENOMEM;
    }
    free(slots);
    trial_timer_destroy(timer);
    pacing_destroy(pacer);
    y1564_close_streams(streams, count);
    return ret;
}

static int y1564_run_step(rfc2544_ctx_t *ctx, const y1564_service_t *service, double rate_mbps,
                          uint32_t duration_sec, uint32_t warmup_sec, y1564_trial_t *result)
{
    return y1564_run_trial(ctx, service, &rate_mbps, 1, duration_sec, warmup_sec, result);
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

/* Whether the service held its limits in the trial. */
static void y1564_judge_performance(const y1564_service_t *service, const y1564_trial_t *trial,
                                    uint32_t duration_sec, y1564_perf_result_t *result)
{
    const y1564_sla_t *sla = &service->sla;
    /* As in the configuration test, nothing sent is nothing measured (#1482). */
    const bool measured = trial->frames_tx > 0;
    if (!measured) {
        y1564_log(LOG_ERROR, "Service %u: no frames sent (frame size %u)", service->service_id,
                  service->frame_size);
    }
    const bool delay_measured = trial->frames_timed > 0 && trial->frames_untimed == 0;

    *result = (y1564_perf_result_t){
        .service_id           = service->service_id,
        .duration_sec         = duration_sec,
        .target_rate_mbps     = trial->target_mbps,
        .offered_rate_mbps    = trial->offered_mbps,
        .received_rate_mbps   = trial->received_mbps,
        .generator_limited    = trial->generator_limited,
        .frames_tx            = trial->frames_tx,
        .frames_rx            = trial->frames_rx,
        .flr_pct              = trial->flr_pct,
        .fd_avg_ms            = trial->fd_avg_ms,
        .fd_min_ms            = trial->fd_min_ms,
        .fd_max_ms            = trial->fd_max_ms,
        .fdv_ms               = trial->fdv_ms,
        .host_stall_max_ms    = trial->host_delay.stall_ms,
        .frames_timed         = trial->frames_timed,
        .frames_untimed       = trial->frames_untimed,
        .percentile_error_pct = trial->percentile_error_pct,
        .delay_measured       = delay_measured,
        .flr_pass             = measured && trial->flr_pct <= sla->flr_threshold_pct,
        .fd_pass              = delay_measured && trial->fd_avg_ms <= sla->fd_threshold_ms,
        .fdv_pass             = delay_measured && trial->fdv_ms <= sla->fdv_threshold_ms,
        .host_limited         = measured && y1564_host_limited(trial->host_delay.most_ms, sla),
    };
    result->service_pass  = result->flr_pass && result->fd_pass && result->fdv_pass;
    result->host_explains = !result->service_pass && y1564_host_explains(trial, sla);

    y1564_log(LOG_INFO, "Service %u (%s): FLR=%.4f%%, FD=%.2fms, FDV=%.2fms of %llu frames timed%s",
              service->service_id, service->service_name, result->flr_pct, result->fd_avg_ms,
              result->fdv_ms, (unsigned long long)result->frames_timed,
              result->host_limited ? " [host limited]" : "");
}

int y1564_perf_test(rfc2544_ctx_t *ctx, const y1564_service_t *services, uint32_t count,
                    uint32_t duration_sec, y1564_perf_result_t *results)
{
    if (!ctx || !services || !results || count == 0 || count > Y1564_MAX_SERVICES) {
        return -EINVAL;
    }
    memset(results, 0, count * sizeof(*results));

    double cirs[Y1564_MAX_SERVICES];
    for (uint32_t s = 0; s < count; s++) {
        for (uint32_t other = 0; other < s; other++) {
            if (services[other].service_id == services[s].service_id) {
                y1564_log(LOG_ERROR, "Two services have the number %u", services[s].service_id);
                return -EINVAL;
            }
        }
        cirs[s] = services[s].sla.cir_mbps;
        y1564_log(LOG_INFO,
                  "Service Performance Test: service=%u (%s), CIR=%.2f Mbps, duration=%um",
                  services[s].service_id, services[s].service_name, cirs[s], duration_sec / 60);
    }

    y1564_trial_t trials[Y1564_MAX_SERVICES];
    const int     ret =
        y1564_run_trial(ctx, services, cirs, count, duration_sec, Y1564_PERF_WARMUP_SEC, trials);
    if (ret < 0) {
        y1564_log(LOG_ERROR, "Performance test failed: %d", ret);
        return ret;
    }
    if (rfc2544_is_cancelled(ctx)) {
        return -ECANCELED;
    }
    for (uint32_t s = 0; s < count; s++) {
        y1564_judge_performance(&services[s], &trials[s], duration_sec, &results[s]);
    }
    return 0;
}
