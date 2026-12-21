/*
 * rfc2544_internal.h - Internal structures for RFC 2544 implementation
 *
 * This file contains the internal struct definitions that are shared
 * between core.c and y1564.c but not exposed to the public API.
 */

#ifndef RFC2544_INTERNAL_H
#define RFC2544_INTERNAL_H

#include <stdatomic.h>

#include <pthread.h>

#include "platform_config.h"
#include "rfc2544.h"
#include "stem_packet_path.h"

/* How long a trial keeps collecting replies after it stops sending */
#define STRAGGLER_WAIT_NS (100ULL * 1000000ULL)

/* Most frames a trial sends for one kick of the transmit ring when it has
 * fallen behind its pacer. It matches the 32 frames the kernel moves per kick
 * of an AF_XDP socket in copy mode, so one kick sends the whole burst. */
#define TX_BURST_MAX 32U

/* Forward declarations */
typedef struct platform_ops platform_ops_t;

/* Per-worker context (for multi-queue support) */
typedef struct {
    int   worker_id;
    int   queue_id;
    void *pctx; /* Platform-specific context */

    /* Stats */
    uint64_t tx_packets;
    uint64_t tx_bytes;
    uint64_t rx_packets;
    uint64_t rx_bytes;
    uint64_t tx_errors;
    uint64_t rx_errors;
} worker_ctx_t;

/* Main test context structure */
struct rfc2544_ctx {
    /* Configuration */
    rfc2544_config_t config;

    /* State */
    _Atomic(test_state_t) state;
    atomic_bool           cancel_requested;

    /* Platform */
    const platform_ops_t *platform;
    worker_ctx_t         *workers;
    int                   num_workers;
    stem_packet_path_t    packet_path; /* set by rfc2544_prepare_platform */

    /* Interface info */
    char     interface[64];
    uint64_t line_rate;
    uint8_t  local_mac[6];
    uint8_t  remote_mac[6];
    uint32_t local_ip;
    uint32_t remote_ip;
    uint16_t source_port;
    uint16_t remote_port;

    /* Timing */
    struct timespec start_time;
    struct timespec end_time;

    /* Results storage */
    throughput_result_t throughput_results[8]; /* 7 standard + 1 jumbo */
    uint32_t            throughput_count;
    latency_result_t    latency_results[80];   /* 10 load levels x 8 sizes */
    uint32_t            latency_count;
    frame_loss_point_t  loss_results[100];     /* Up to 100 load points */
    uint32_t            loss_count;
    burst_result_t      burst_results[8];
    uint32_t            burst_count;

    /* Callbacks */
    progress_callback_t progress_cb;

    /* Sequence tracking */
    uint32_t        next_seq_num;
    pthread_mutex_t seq_lock;

    /* Latency tracking */
    uint64_t       *latency_samples;
    uint32_t        latency_sample_count;
    uint32_t        latency_sample_capacity;
    pthread_mutex_t latency_lock;
};

int  rfc2544_set_peer(rfc2544_ctx_t *ctx, const uint8_t *remote_mac, const uint8_t *local_ip,
                      const uint8_t *remote_ip, uint16_t source_port, uint16_t remote_port);
void rfc2544_get_ports(const rfc2544_ctx_t *ctx, uint16_t *source_port, uint16_t *remote_port);

/* Logging function (implemented in core.c) */
void rfc2544_log(log_level_t level, const char *fmt, ...);

/* Latency statistics (implemented in latency.c). Percentiles are nearest
 * rank: the smallest sample with at least that share of samples at or below
 * it, so every reported value is a delay some frame actually saw. */
int      rfc2544_compare_u64(const void *a, const void *b);
uint64_t rfc2544_nearest_rank(const uint64_t *sorted, uint32_t count, uint32_t permille);
void     rfc2544_calc_latency_stats(uint64_t *samples, uint32_t count, latency_stats_t *stats);

/* ============================================================================
 * Trial Execution (shared by all test implementations)
 * ============================================================================ */

/* Trial result structure */
typedef struct {
    uint64_t        packets_sent;
    uint64_t        packets_recv;
    uint64_t        bytes_sent;
    double          loss_pct;
    double          elapsed_sec;
    double          achieved_pps;
    double          achieved_mbps;
    latency_stats_t latency;
} trial_result_t;

/**
 * Run a single trial at the specified rate
 * This is the core packet I/O function used by all tests
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param rate_pct Target rate as percentage of line rate
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct, uint32_t duration_sec,
              uint32_t warmup_sec, trial_result_t *result);

/**
 * Run a trial with custom signature (for Y.1564, Y.1731, etc.)
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param rate_pct Target rate as percentage of line rate
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param signature 7-byte packet signature (e.g., "Y.1564 ", "Y.1731 ")
 * @param stream_id Stream/service ID for multi-service tests
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial_custom(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                     uint32_t duration_sec, uint32_t warmup_sec, const char *signature,
                     uint32_t stream_id, trial_result_t *result);

/**
 * Send exactly count frames, one every interval_ms, and collect the replies
 * (Y.1731 DMM, SLM and LBM).
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param count Frames to send
 * @param interval_ms Time between frames, in milliseconds
 * @param signature 7-byte packet signature
 * @param stream_id Stream identifier
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_probe_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, uint32_t count, uint32_t interval_ms,
                    const char *signature, uint32_t stream_id, trial_result_t *result);

/* The position in a mix's schedule (imix.c). Each call to imix_schedule_next
 * returns the index of the entry the next frame takes. */
typedef struct {
    const imix_config_t *mix;
    int64_t              current[IMIX_MAX_ENTRIES];
    int64_t              total_weight;
} imix_schedule_t;

void     imix_schedule_init(imix_schedule_t *sched, const imix_config_t *mix);
uint32_t imix_schedule_next(imix_schedule_t *sched);

/**
 * Run a single trial of a mixed-size stream; run_trial is the one-entry case
 *
 * @param ctx Test context
 * @param mix Mix the stream follows
 * @param rate_pct Target rate as percentage of line rate
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial_mix(rfc2544_ctx_t *ctx, const imix_config_t *mix, double rate_pct,
                  uint32_t duration_sec, uint32_t warmup_sec, trial_result_t *result);

/* Calculate max PPS for given line rate and frame size */
uint64_t calc_max_pps(uint64_t line_rate_bps, uint32_t frame_size);

/* Report progress to callback */
void report_progress(rfc2544_ctx_t *ctx, const char *message, double pct);

/**
 * Platform the dataplane prefers on this build, ignoring config.force_packet.
 *
 * @return AF_XDP where the build saw <linux/if_xdp.h>, AF_PACKET on any other
 *         Linux build, NULL where no platform is supported
 */
const platform_ops_t *rfc2544_preferred_platform(void);

/**
 * Platform to try after `tried` failed to initialize on this host.
 *
 * HAVE_AF_XDP only records that <linux/if_xdp.h> was present at build time, so
 * AF_XDP is selected on hosts that cannot create a UMEM. AF_XDP degrades to
 * AF_PACKET, as the reflector already does; AF_PACKET is the last resort and
 * has no fallback.
 *
 * @param tried Platform whose init() failed
 * @return Platform to try next, or NULL when there is none
 */
const platform_ops_t *rfc2544_fallback_platform(const platform_ops_t *tried);

/**
 * Create the context's platform and workers unless it already has them.
 *
 * Every test entry point that sends frames calls this first; the preferred
 * platform is tried, then its fallback.
 *
 * @param ctx Test context
 * @return 0 on success, negative errno when no platform could be initialized
 */
int rfc2544_prepare_platform(rfc2544_ctx_t *ctx);

/* The packet path the last rfc2544_prepare_platform reached (ADR-0014 §4). */
void rfc2544_get_packet_path(const rfc2544_ctx_t *ctx, stem_packet_path_t *path);

#endif /* RFC2544_INTERNAL_H */
