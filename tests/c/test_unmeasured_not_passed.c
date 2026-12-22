/*
 * test_unmeasured_not_passed.c - a TSN, MEF, RFC 6349 or RFC 2544 test that
 * measured nothing does not pass (#2494)
 *
 * With nothing sent, or nothing returned, every delay, jitter and loss figure
 * keeps its zero initial value, which every threshold accepts. Each test here
 * runs against a silent peer or a socket that refuses every frame, and then
 * against a working reflector, so a verdict stuck at fail is caught too.
 */

#include "fake_platform.h"

static int refusing_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    (void)pkts;
    (void)count;
    usleep(20);
    return 0;
}

static const struct platform_ops refusing_ops = {
    .name             = "refusing",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = refusing_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

typedef enum {
    REFLECTING,
    SILENT,
    REFUSING
} peer_t;

static const char *const peer_names[] = {"reflecting", "silent", "refusing"};

static int failures;

static void check(const char *test, peer_t peer, bool passed)
{
    const bool want = peer == REFLECTING;
    fprintf(stderr, "%-16s %-10s passed=%d\n", test, peer_names[peer], passed);
    if (passed != want) {
        fprintf(stderr, "FAIL: %s, %s peer: passed=%d, want %d\n", test, peer_names[peer], passed,
                want);
        failures++;
    }
}

static rfc2544_ctx_t *context_for(peer_t peer)
{
    rfc2544_ctx_t *ctx = fake_context(peer != SILENT);
    if (!ctx) {
        fprintf(stderr, "FAIL: fake context\n");
        abort();
    }
    if (peer == REFUSING) {
        ctx->platform = &refusing_ops;
    }
    return ctx;
}

/* Thresholds no working run can miss, so only a missing measurement fails. */
static tsn_config_t lenient_tsn(void)
{
    tsn_config_t config;
    tsn_default_config(&config);
    config.duration_sec        = 1;
    config.warmup_sec          = 0;
    config.num_traffic_classes = 1;
    config.max_latency_ns      = UINT32_MAX;
    config.max_jitter_ns       = UINT32_MAX;
    config.max_sync_offset_ns  = UINT32_MAX;
    return config;
}

static void test_tsn(peer_t peer)
{
    rfc2544_ctx_t     *ctx    = context_for(peer);
    const tsn_config_t config = lenient_tsn();

    tsn_timing_result_v2_t timing;
    check("tsn_timing", peer,
          tsn_gate_timing_test(ctx, &config, &timing) == 0 && timing.gate_timing_passed);

    tsn_isolation_result_t isolation;
    check("tsn_isolation", peer,
          tsn_isolation_test(ctx, &config, &isolation) == 0 && isolation.overall_passed);

    tsn_latency_result_t latency;
    check("tsn_latency", peer,
          tsn_scheduled_latency_test(ctx, &config, 0, &latency) == 0 && latency.overall_passed);

    tsn_full_result_t full;
    check("tsn", peer, tsn_full_test(ctx, &config, &full) == 0 && full.overall_passed);

    rfc2544_cleanup(ctx);
}

/* Required synchronization that was never tested is not achieved. */
static void test_tsn_required_sync_without_ptp(void)
{
    rfc2544_ctx_t *ctx      = context_for(REFLECTING);
    tsn_config_t   config   = lenient_tsn();
    config.require_ptp_sync = true;
    config.ptp_enabled      = false;

    tsn_full_result_t full;
    if (tsn_full_test(ctx, &config, &full) < 0 || full.overall_passed) {
        fprintf(stderr, "FAIL: tsn passed without the PTP sync it requires\n");
        failures++;
    }
    rfc2544_cleanup(ctx);
}

static void test_mef(peer_t peer)
{
    rfc2544_ctx_t *ctx = context_for(peer);
    mef_config_t   config;
    mef_default_config(&config);
    config.bw_profile.cir_kbps      = 1000;
    config.config_test_duration_sec = 1;
    config.perf_test_duration_sec   = 1;
    config.sla.fd_threshold_us      = 1e9;
    config.sla.fdv_threshold_us     = 1e9;
    config.sla.flr_threshold_pct    = 100.0;
    config.sla.availability_pct     = 0.0;

    mef_config_result_t steps;
    check("mef_config", peer, mef_config_test(ctx, &config, &steps) == 0 && steps.overall_passed);

    mef_perf_result_t perf;
    check("mef_perf", peer, mef_perf_test(ctx, &config, &perf) == 0 && perf.overall_passed);

    rfc2544_cleanup(ctx);
}

/* The path test has no verdict; what it must not do is report an RTT. */
static void test_rfc6349_path(peer_t peer)
{
    rfc2544_ctx_t   *ctx = context_for(peer);
    rfc6349_config_t config;
    rfc6349_default_config(&config);

    tcp_path_info_t path;
    const int       ret = rfc6349_path_test(ctx, &config, &path);
    check("rfc6349_path", peer, ret == 0 && path.rtt_samples > 0);
    check("rfc6349_path rtt", peer, ret == 0 && path.rtt_avg_ms > 0.0);
    rfc2544_cleanup(ctx);
}

/* A socket that cancels the test after enough refused frames, because
 * the recovery test otherwise waits a minute for a recovery that never comes. */
static rfc2544_ctx_t *refused_ctx;
static uint32_t       refused_sends;

static int refusing_then_cancelling_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    if (++refused_sends > 20000) {
        rfc2544_cancel(refused_ctx);
    }
    return refusing_send(wctx, pkts, count);
}

/* A recovery trial that sent nothing lost nothing, and so "recovered". */
static void test_recovery_sent_nothing(void)
{
    struct platform_ops ops = refusing_ops;
    ops.send_batch          = refusing_then_cancelling_send;
    refused_ctx             = context_for(REFUSING);
    refused_ctx->platform   = &ops;

    recovery_result_t result;
    const int         ret = rfc2544_system_recovery_test(refused_ctx, 64, 1.0, 1, &result);
    check("system_recovery", REFUSING, ret == 0 && result.recovery_time_ms >= 0.0);
    rfc2544_cleanup(refused_ctx);
}

int main(void)
{
    test_tsn(REFLECTING);
    test_tsn(SILENT);
    test_tsn(REFUSING);
    test_tsn_required_sync_without_ptp();
    test_mef(REFLECTING);
    test_mef(SILENT);
    test_mef(REFUSING);
    test_rfc6349_path(REFLECTING);
    test_rfc6349_path(SILENT);
    test_recovery_sent_nothing();

    if (failures > 0) {
        fprintf(stderr, "%d verdicts wrong\n", failures);
        return 1;
    }
    return 0;
}
