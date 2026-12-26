/*
 * test_stop.c - every test ends soon after a stop, and sends nothing more (D-STEM-184)
 *
 * The stop comes at one of two moments: before the test starts, as when it is pressed
 * while the reflector still proves itself, and with the first frames.
 */

#include "fake_clock.h"
#include "fake_platform.h"

#define FRAME_SIZE  512
#define ENDS_WITHIN (3 * SECOND_NS)

static rfc2544_ctx_t *running;
static bool           stop_with_first;
static unsigned       batches;

static int counting_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    (void)pkts;
    batches += count > 0;
    if (stop_with_first) {
        rfc2544_cancel(running);
    }
    return count;
}

static int nothing_back(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    (void)pkts;
    (void)max_count;
    clock_ns += 5000;
    return 0;
}

static const struct platform_ops counting_ops = {
    .name             = "counting",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = counting_send,
    .recv_batch       = nothing_back,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static imix_config_t mix(void)
{
    imix_config_t imix = {.entry_count = 2};
    imix.entries[0]    = (imix_entry_t){.frame_size = 128, .weight = 1};
    imix.entries[1]    = (imix_entry_t){.frame_size = 1518, .weight = 1};
    return imix;
}

static int configured_run(rfc2544_ctx_t *ctx)
{
    return rfc2544_run(ctx);
}

static int throughput(rfc2544_ctx_t *ctx)
{
    throughput_result_t r;
    uint32_t            count = 0;
    return rfc2544_throughput_test(ctx, FRAME_SIZE, &r, &count);
}

static int latency(rfc2544_ctx_t *ctx)
{
    latency_result_t r;
    return rfc2544_latency_test(ctx, FRAME_SIZE, 50, &r);
}

static int frame_loss(rfc2544_ctx_t *ctx)
{
    frame_loss_point_t r[16];
    uint32_t           count = 0;
    return rfc2544_frame_loss_test(ctx, FRAME_SIZE, r, 16, &count);
}

static int back_to_back(rfc2544_ctx_t *ctx)
{
    burst_result_t r;
    return rfc2544_back_to_back_test(ctx, FRAME_SIZE, 50, &r);
}

static int system_recovery(rfc2544_ctx_t *ctx)
{
    recovery_result_t r;
    return rfc2544_system_recovery_test(ctx, FRAME_SIZE, 5, &r);
}

static int reset(rfc2544_ctx_t *ctx)
{
    reset_result_t r;
    return rfc2544_reset_test(ctx, FRAME_SIZE, &r);
}

static int imix_throughput(rfc2544_ctx_t *ctx)
{
    const imix_config_t imix = mix();
    throughput_result_t r;
    return rfc2544_imix_throughput_test(ctx, &imix, &r);
}

static int imix_latency(rfc2544_ctx_t *ctx)
{
    const imix_config_t imix = mix();
    latency_result_t    r;
    return rfc2544_imix_latency_test(ctx, &imix, 50, &r);
}

static y1564_service_t service(void)
{
    y1564_service_t s = {.service_id = 1, .frame_size = FRAME_SIZE, .enabled = true};
    y1564_default_sla(&s.sla);
    return s;
}

static int y1564_config(rfc2544_ctx_t *ctx)
{
    const y1564_service_t s = service();
    y1564_config_result_t r;
    return y1564_config_test(ctx, &s, &r);
}

static int y1564_perf(rfc2544_ctx_t *ctx)
{
    const y1564_service_t s = service();
    y1564_perf_result_t   r;
    return y1564_perf_test(ctx, &s, 1, 60, &r);
}

static int rfc2889(rfc2544_ctx_t *ctx, bool broadcast)
{
    rfc2889_config_t config;
    rfc2889_default_config(&config);
    config.frame_size = FRAME_SIZE;
    config.broadcast  = broadcast;
    rfc2889_fwd_result_t r;
    return rfc2889_forwarding_test(ctx, &config, &r);
}

static int rfc2889_forwarding(rfc2544_ctx_t *ctx)
{
    return rfc2889(ctx, false);
}

static int rfc2889_broadcast(rfc2544_ctx_t *ctx)
{
    return rfc2889(ctx, true);
}

static int path_throughput(rfc2544_ctx_t *ctx)
{
    pathcheck_config_t config;
    pathcheck_default_config(&config);
    pathcheck_result_t r;
    return pathcheck_throughput_test(ctx, &config, &r);
}

static int path_rtt(rfc2544_ctx_t *ctx)
{
    pathcheck_config_t config;
    pathcheck_default_config(&config);
    pathcheck_rtt_t r;
    return pathcheck_rtt_test(ctx, &config, &r);
}

static int probe(rfc2544_ctx_t *ctx)
{
    probe_config_t config;
    probe_default_config(&config);
    probe_result_t r;
    return probe_test(ctx, &config, &r);
}

static int mef_config(rfc2544_ctx_t *ctx)
{
    mef_config_t config;
    mef_default_config(&config);
    mef_config_result_t r;
    return mef_config_test(ctx, &config, &r);
}

static int mef_perf(rfc2544_ctx_t *ctx)
{
    mef_config_t config;
    mef_default_config(&config);
    mef_perf_result_t r;
    return mef_perf_test(ctx, &config, &r);
}

static int mef_full(rfc2544_ctx_t *ctx)
{
    mef_config_t config;
    mef_default_config(&config);
    mef_config_result_t steps;
    mef_perf_result_t   perf;
    return mef_full_test(ctx, &config, &steps, &perf);
}

static int tsn_latency(rfc2544_ctx_t *ctx)
{
    tsn_config_t config;
    tsn_default_config(&config);
    tsn_latency_result_t r;
    return tsn_latency_test(ctx, &config, &r);
}

static int custom_stream(rfc2544_ctx_t *ctx)
{
    trial_result_t r;
    return run_trial_custom(ctx, FRAME_SIZE, 50, 60, 2, TRAFFICGEN_SIGNATURE, 1, &r);
}

static const struct {
    const char *name;
    int (*run)(rfc2544_ctx_t *ctx);
} tests[] = {
    {"configured run", configured_run},
    {"throughput", throughput},
    {"latency", latency},
    {"frame loss", frame_loss},
    {"back-to-back", back_to_back},
    {"system recovery", system_recovery},
    {"reset", reset},
    {"mixed-size throughput", imix_throughput},
    {"mixed-size latency", imix_latency},
    {"Y.1564 configuration", y1564_config},
    {"Y.1564 performance", y1564_perf},
    {"RFC 2889 forwarding", rfc2889_forwarding},
    {"RFC 2889 broadcast", rfc2889_broadcast},
    {"path throughput", path_throughput},
    {"path round trip", path_rtt},
    {"probe", probe},
    {"MEF configuration", mef_config},
    {"MEF performance", mef_perf},
    {"MEF full", mef_full},
    {"TSN latency", tsn_latency},
    {"custom stream", custom_stream},
};

static int check(size_t i, bool before)
{
    running = fake_context(false);
    if (!running) {
        abort();
    }
    running->platform  = &counting_ops;
    running->line_rate = 1000000000ULL;
    stop_with_first    = !before;
    batches            = 0;
    if (before) {
        rfc2544_cancel(running);
    }

    const uint64_t started = clock_ns;
    (void)tests[i].run(running);
    const uint64_t took    = clock_ns - started;
    const bool     stopped = rfc2544_is_cancelled(running);
    rfc2544_cleanup(running);

    const unsigned want = before ? 0 : 1;
    if (batches == want && stopped && took < ENDS_WITHIN) {
        return 0;
    }
    fprintf(stderr, "FAIL: %s, stopped %s: sent %u times, want %u; stopped %d; took %.1f s\n",
            tests[i].name, before ? "before it starts" : "with its first frames", batches, want,
            stopped, (double)took / 1e9);
    return 1;
}

int main(void)
{
    int failed = 0;
    for (size_t i = 0; i < sizeof(tests) / sizeof(tests[0]); i++) {
        failed += check(i, true) + check(i, false);
    }
    if (failed == 0) {
        fprintf(stderr, "PASS: a stop ends every test\n");
    }
    return failed != 0;
}
