/*
 * test_stubs.c - Stub Functions for Unit Tests
 *
 * Provides minimal implementations of functions that are referenced
 * by protocol modules but not needed for config/default tests.
 *
 * Copyright (c) 2025 Mustard Seed Networks. All rights reserved.
 */

#include <stdarg.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

/* Context types (minimal definitions) */
typedef void rfc2544_ctx_t;
typedef void platform_ops_t;
typedef void worker_ctx_t;

/* Stub implementations - these are not called during config tests */
platform_ops_t *rfc2544_get_platform(rfc2544_ctx_t *ctx)
{
    (void)ctx;
    return NULL;
}

worker_ctx_t *rfc2544_get_worker(rfc2544_ctx_t *ctx)
{
    (void)ctx;
    return NULL;
}

uint32_t claim_burst(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, void *pacer, uint64_t *tx_ns)
{
    (void)ctx;
    (void)wctx;
    (void)pacer;
    (void)tx_ns;
    return 0;
}

/* As in rfc2544_internal.h */
typedef struct {
    double stall_ms;
    double most_ms;
    double mean_ms;
    double least_ms;
} host_delay_t;

host_delay_t stream_host_delay(const void *gaps, const void *pacer)
{
    (void)gaps;
    (void)pacer;
    return (host_delay_t){0};
}

int send_burst(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, void *pacer, void *pkts,
               uint32_t count)
{
    (void)ctx;
    (void)wctx;
    (void)pacer;
    (void)pkts;
    (void)count;
    return 0;
}

int rfc2544_prepare_platform(rfc2544_ctx_t *ctx)
{
    (void)ctx;
    return 0;
}

uint64_t rfc2544_get_line_rate_ctx(rfc2544_ctx_t *ctx)
{
    (void)ctx;
    return 0;
}

void rfc2544_get_ports(const rfc2544_ctx_t *ctx, uint16_t *source_port, uint16_t *remote_port)
{
    (void)ctx;
    *source_port = 12345;
    *remote_port = 3842;
}

void rfc2544_log(rfc2544_ctx_t *ctx, const char *fmt, ...)
{
    (void)ctx;
    (void)fmt;
}

void rfc2544_log_internal(const char *fmt, ...)
{
    (void)fmt;
}

bool rfc2544_is_cancelled(rfc2544_ctx_t *ctx)
{
    (void)ctx;
    return false;
}

int run_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, uint64_t target_pps, uint32_t duration_ms,
              uint64_t *rx_count, uint64_t *tx_count, uint64_t *latency_ns, uint64_t *jitter_ns)
{
    (void)ctx;
    (void)frame_size;
    (void)target_pps;
    (void)duration_ms;
    (void)rx_count;
    (void)tx_count;
    (void)latency_ns;
    (void)jitter_ns;
    return 0;
}

int run_trial_custom(rfc2544_ctx_t *ctx, void *custom_cfg, uint64_t *rx_count, uint64_t *tx_count)
{
    (void)ctx;
    (void)custom_cfg;
    (void)rx_count;
    (void)tx_count;
    return 0;
}

int run_probe_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, uint32_t count, uint32_t interval_ms,
                    const char *signature, uint32_t stream_id, void *result)
{
    (void)ctx;
    (void)frame_size;
    (void)count;
    (void)interval_ms;
    (void)signature;
    (void)stream_id;
    (void)result;
    return 0;
}

/* Stubs of a frame's way */
void *way_of_service(rfc2544_ctx_t *ctx, uint32_t service_id)
{
    (void)ctx;
    (void)service_id;
    return NULL;
}

const uint8_t *without_tags(const void *pkt, uint32_t *len, void *tags)
{
    (void)pkt;
    (void)len;
    (void)tags;
    return NULL;
}

bool came_this_way(const void *ctx, const void *way, const uint8_t *frame, uint32_t len)
{
    (void)ctx;
    (void)way;
    (void)frame;
    (void)len;
    return false;
}

const uint8_t *untagged_frame(const void *ctx, const void *pkt, uint32_t *len, void *tags)
{
    (void)ctx;
    return without_tags(pkt, len, tags);
}

void note_marks(void *way, const uint8_t *frame, uint64_t came_back)
{
    (void)way;
    (void)frame;
    (void)came_back;
}

/* Y.1564 packet stubs */
void *y1564_create_packet_template(void *cfg, uint32_t size)
{
    (void)cfg;
    (void)size;
    return NULL;
}

void y1564_stamp_packet(void *pkt, uint64_t seq, uint64_t ts)
{
    (void)pkt;
    (void)seq;
    (void)ts;
}

bool y1564_is_valid_response(void *pkt, uint32_t len, void *cfg)
{
    (void)pkt;
    (void)len;
    (void)cfg;
    return false;
}

uint32_t y1564_get_seq_num(void *pkt, uint32_t len)
{
    (void)pkt;
    (void)len;
    return 0;
}

int y1564_get_service_id(void *pkt, uint32_t len)
{
    (void)pkt;
    (void)len;
    return 0;
}

uint64_t y1564_get_tx_timestamp(void *pkt, uint32_t len)
{
    (void)pkt;
    (void)len;
    return 0;
}

/* Note: pacing and timer functions are provided by pacing.c */
