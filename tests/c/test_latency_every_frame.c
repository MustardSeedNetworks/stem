/*
 * test_latency_every_frame.c - a trial's latency covers every frame it timed
 * (D-STEM-138)
 *
 * The trials once kept the first 10,000 latencies (100,000 for Y.1564) and
 * dropped the rest, so a path that slowed down after that point met its limits.
 * This peer returns frames at once up to a given sequence number and 50 ms late
 * from there on, which every limit below refuses.
 */

#include <arpa/inet.h>

#include "fake_platform.h"

#define ON_TIME_NS 100000ULL
#define LATE_NS    50000000ULL

/* The sequence number follows the Ethernet, IPv4 and UDP headers and the
 * signature, which is one byte shorter in the RFC 2544 payload. */
#define HEADERS_LEN (14 + 20 + 8)

static uint32_t late_from;  /* UINT32_MAX: no frame is late */
static bool     clock_back; /* Return one frame stamped before it was sent */
static uint64_t late_frames;

static int slowing_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count && fake_echoed_count < FAKE_ECHO_DEPTH; i++) {
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        const bool rfc2544 = memcmp(copy + HEADERS_LEN, RFC2544_SIGNATURE, RFC2544_SIG_LEN) == 0;
        uint32_t   seq;
        memcpy(&seq, copy + HEADERS_LEN + (rfc2544 ? RFC2544_SIG_LEN : Y1564_SIG_LEN), sizeof(seq));
        seq                = ntohl(seq);
        const bool late    = seq >= late_from;
        uint64_t   arrival = pkts[i].timestamp + (late ? LATE_NS : ON_TIME_NS);
        if (clock_back && seq == 1) {
            arrival = pkts[i].timestamp - 1;
        }
        late_frames += late;
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = arrival};
    }
    return count;
}

static const struct platform_ops slowing_ops = {
    .name             = "slowing",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = slowing_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

/* Each test returns whether the path met a 10 ms limit. */
#define LIMIT_NS 10000000U

static bool tsn_latency(rfc2544_ctx_t *ctx)
{
    tsn_config_t config;
    tsn_default_config(&config);
    config.duration_sec    = 1;
    config.warmup_sec      = 0;
    config.max_latency_ns  = LIMIT_NS;
    config.max_mean_dev_ns = LIMIT_NS;
    tsn_latency_result_t result;
    return tsn_latency_test(ctx, &config, &result) == 0 && result.overall_passed;
}

static mef_config_t mef_service(void)
{
    mef_config_t config;
    mef_default_config(&config);
    config.bw_profile.cir_kbps      = 1000000;
    config.config_test_duration_sec = 1;
    config.perf_test_duration_sec   = 1;
    config.sla.mfd_threshold_us     = LIMIT_NS / 1000.0;
    config.sla.fdr_threshold_us     = LIMIT_NS / 1000.0;
    config.sla.flr_threshold_pct    = 100.0;
    config.sla.availability_pct     = 0.0;
    return config;
}

static bool mef_config(rfc2544_ctx_t *ctx)
{
    const mef_config_t  config = mef_service();
    mef_config_result_t result;
    return mef_config_test(ctx, &config, &result) == 0 && result.overall_passed;
}

static bool mef_perf(rfc2544_ctx_t *ctx)
{
    const mef_config_t config = mef_service();
    mef_perf_result_t  result;
    return mef_perf_test(ctx, &config, &result) == 0 && result.overall_passed;
}

static y1564_service_t y1564_service(void)
{
    y1564_service_t service = {.service_id = 1, .frame_size = 128, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps          = 1000.0;
    service.sla.fd_threshold_ms   = LIMIT_NS / 1e6;
    service.sla.fdv_threshold_ms  = LIMIT_NS / 1e6;
    service.sla.flr_threshold_pct = 100.0;
    return service;
}

static bool y1564_config(rfc2544_ctx_t *ctx)
{
    const y1564_service_t service = y1564_service();
    y1564_config_result_t result;
    ctx->config.y1564.step_duration_sec = 1;
    return y1564_config_test(ctx, &service, &result) == 0 && result.service_pass;
}

static bool y1564_perf(rfc2544_ctx_t *ctx)
{
    const y1564_service_t service = y1564_service();
    y1564_perf_result_t   result;
    return y1564_perf_test(ctx, &service, 1, &result) == 0 && result.service_pass;
}

/* RFC 2544 latency has no limit; what it must do is report the slow frames. */
static bool rfc2544_latency(rfc2544_ctx_t *ctx)
{
    latency_result_t result;
    return rfc2544_latency_test(ctx, 64, 10.0, &result) == 0 && result.latency.max_ns <= LIMIT_NS;
}

static bool pathcheck_rtt(rfc2544_ctx_t *ctx)
{
    pathcheck_config_t config;
    pathcheck_default_config(&config);
    config.target_rate_mbps = 0; /* What the line carries: enough frames to reach the slow ones */
    pathcheck_rtt_t path;
    return pathcheck_rtt_test(ctx, &config, &path) == 0 && path.rtt_max_ms <= LIMIT_NS / 1e6;
}

static const struct {
    const char *name;
    bool (*met)(rfc2544_ctx_t *ctx);
    uint32_t late_from; /* The first frame the old sample buffer had no room for */
    bool     judged;    /* Fails a limit, rather than only reporting */
} cases[] = {
    {"tsn_latency", tsn_latency, 10000, true},
    {"mef_config", mef_config, 10000, true},
    {"mef_perf", mef_perf, 10000, true},
    {"y1564_config", y1564_config, 100000, true},
    {"y1564_perf", y1564_perf, 100000, true},
    {"rfc2544_latency", rfc2544_latency, 10000, false},
    {"pathcheck_rtt", pathcheck_rtt, 10000, false},
};

static int failures;

static void run(size_t i, const char *path, bool want)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &slowing_ops;
    late_frames    = 0;
    const bool met = cases[i].met(ctx);
    fprintf(stderr, "%-16s %-28s late frames=%-9llu met its limit=%d\n", cases[i].name, path,
            (unsigned long long)late_frames, met);
    if (met != want) {
        fprintf(stderr, "FAIL: %s, %s: want %d\n", cases[i].name, path, want);
        failures++;
    }
    if (late_from != UINT32_MAX && late_frames == 0) {
        fprintf(stderr, "FAIL: %s sent too few frames to reach the slow ones\n", cases[i].name);
        failures++;
    }
    rfc2544_cleanup(ctx);
}

int main(void)
{
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        late_from  = UINT32_MAX;
        clock_back = false;
        run(i, "steady path", true);

        late_from = cases[i].late_from;
        run(i, "path that slows down", false);

        /* A frame that cannot be timed leaves the limit unjudged. */
        if (cases[i].judged) {
            late_from  = UINT32_MAX;
            clock_back = true;
            run(i, "one frame that cannot be timed", false);
        }
    }
    return failures > 0 ? 1 : 0;
}
