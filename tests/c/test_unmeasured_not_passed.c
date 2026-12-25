/*
 * test_unmeasured_not_passed.c - a TSN, MEF, path check or RFC 2544 test that
 * measured nothing does not pass (#2494)
 *
 * With nothing sent, or nothing returned, every delay, jitter and loss figure
 * keeps its zero initial value, which every threshold accepts. Each test here
 * runs against a silent peer or a socket that refuses every frame, and then
 * against a working reflector, so a verdict stuck at fail is caught too.
 */

#include <math.h>

#include "fake_clock.h"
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
    config.duration_sec    = 1;
    config.warmup_sec      = 0;
    config.max_latency_ns  = UINT32_MAX;
    config.max_mean_dev_ns = UINT32_MAX;
    return config;
}

static void test_tsn(peer_t peer)
{
    rfc2544_ctx_t     *ctx    = context_for(peer);
    const tsn_config_t config = lenient_tsn();

    tsn_latency_result_t latency;
    check("tsn_latency", peer,
          tsn_latency_test(ctx, &config, &latency) == 0 && latency.overall_passed);

    rfc2544_cleanup(ctx);
}

static void test_mef(peer_t peer)
{
    rfc2544_ctx_t *ctx = context_for(peer);
    mef_config_t   config;
    mef_default_config(&config);
    config.cir_kbps                 = 1000;
    config.config_test_duration_sec = 1;
    config.perf_test_duration_sec   = 1;
    config.sla.mfd_threshold_us     = 1e9;
    config.sla.fdr_threshold_us     = 1e9;
    config.sla.flr_threshold_pct    = 100.0;

    mef_config_result_t steps;
    check("mef_config", peer, mef_config_test(ctx, &config, &steps) == 0 && steps.overall_passed);

    mef_perf_result_t perf;
    check("mef_perf", peer, mef_perf_test(ctx, &config, &perf) == 0 && perf.overall_passed);

    rfc2544_cleanup(ctx);
}

/* The peer returns every frame after FAKE_ROUND_TRIP_NS, so each figure is known.
 * A silent peer has none, and none may be reported. */
static void test_pathcheck_rtt(peer_t peer)
{
    rfc2544_ctx_t     *ctx = context_for(peer);
    pathcheck_config_t config;
    pathcheck_default_config(&config);
    config.target_rate_mbps = 100.0;

    pathcheck_rtt_t path;
    const int       ret = pathcheck_rtt_test(ctx, &config, &path);
    check("pathcheck_rtt", peer, ret == 0 && path.rtt_samples > 0);
    const double rtt_ms = FAKE_ROUND_TRIP_NS / 1e6;
    const double bdp    = config.target_rate_mbps * 1e6 * rtt_ms / 1e3 / 8.0;
    check("pathcheck_rtt rtt", peer,
          ret == 0 && fabs(path.rtt_min_ms - rtt_ms) < 1e-9 &&
              fabs(path.rtt_avg_ms - rtt_ms) < 1e-9 && fabs(path.rtt_max_ms - rtt_ms) < 1e-9);
    check("pathcheck_rtt bdp", peer, ret == 0 && fabs((double)path.bdp_bytes - bdp) <= 1.0);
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

/* One frame in ten goes out, as from a computer too slow for the line. */
static int slow_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    static unsigned int asked;
    return ++asked % 10 == 0 ? fake_send(wctx, pkts, count > 1 ? 1 : count) : 0;
}

/* Latency at a load the test master could not reach is not latency at the
 * target, and the result has to say which it is. */
static void test_tsn_load(void)
{
    struct platform_ops slow_ops = fake_ops;
    slow_ops.send_batch          = slow_send;
    for (int slow = 0; slow < 2; slow++) {
        rfc2544_ctx_t     *ctx    = context_for(REFLECTING);
        const tsn_config_t config = lenient_tsn();
        /* 1 Mb/s: about 100 small frames a second at half of it. */
        ctx->line_rate = 1000000ULL;
        if (slow) {
            ctx->platform = &slow_ops;
        }
        tsn_latency_result_t r;
        const int            ret = tsn_latency_test(ctx, &config, &r);
        fprintf(stderr, "tsn_latency, %s master: %.1f%% of the %.0f%% target, limited=%d\n",
                slow ? "slow" : "fast", r.offered_load_pct, r.target_load_pct, r.generator_limited);
        if (ret < 0 || r.generator_limited != (slow == 1)) {
            fprintf(stderr, "FAIL: tsn_latency load, slow=%d\n", slow);
            failures++;
        }
        rfc2544_cleanup(ctx);
    }
}

/* A recovery test that sent nothing lost nothing, which is not a recovery. */
static void test_recovery_sent_nothing(void)
{
    struct platform_ops ops = refusing_ops;
    ops.send_batch          = refusing_then_cancelling_send;
    refused_ctx             = context_for(REFUSING);
    refused_ctx->platform   = &ops;

    recovery_result_t result;
    const int         ret = rfc2544_system_recovery_test(refused_ctx, 64, 1, &result);
    check("system_recovery", REFUSING, ret == 0 && result.throughput_pct > 0.0);
    /* Nothing went out, so nothing could have been answered. */
    check("system_recovery unanswered", REFUSING, ret == 0 && result.unanswered);
    rfc2544_cleanup(refused_ctx);
}

/* Both tests look for the throughput first. A peer that returns nothing then is
 * not a device that loses frames at every rate (stem#2635). */
static void test_outage_unanswered(void)
{
    rfc2544_ctx_t *ctx             = context_for(SILENT);
    ctx->config.trial_duration_sec = 1;

    recovery_result_t recovery;
    int               ret = rfc2544_system_recovery_test(ctx, 64, 1, &recovery);
    fprintf(stderr, "system_recovery, silent peer: unanswered=%d\n", recovery.unanswered);
    if (ret < 0 || !recovery.unanswered) {
        failures++;
    }
    reset_result_t reset;
    ret = rfc2544_reset_test(ctx, 64, &reset);
    fprintf(stderr, "reset, silent peer: unanswered=%d\n", reset.unanswered);
    if (ret < 0 || !reset.unanswered) {
        failures++;
    }
    rfc2544_cleanup(ctx);
}

int main(void)
{
    test_tsn(REFLECTING);
    test_tsn(SILENT);
    test_tsn(REFUSING);
    test_mef(REFLECTING);
    test_mef(SILENT);
    test_mef(REFUSING);
    test_pathcheck_rtt(REFLECTING);
    test_pathcheck_rtt(SILENT);
    test_recovery_sent_nothing();
    test_outage_unanswered();
    test_tsn_load();

    if (failures > 0) {
        fprintf(stderr, "%d verdicts wrong\n", failures);
        return 1;
    }
    return 0;
}
