/*
 * test_host_explains.c - a limit missed through this computer's own fault is not
 * held against the path, and one the path missed still is
 *
 * A computer that stalls sends the frames it owes ahead of their time, and a
 * policer that passes an even stream drops them. It also reads replies late, and
 * its own socket can overflow. Each run here has a device whose behaviour is
 * known behind a computer that stalls on schedule, on the test's own clock.
 */

#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

#define FRAME_SIZE      512
#define STALL_EVERY_NS  100000000ULL
#define STALL_NS        8000000ULL /* Made up in full: the pacer forgoes only what is over 10 ms */
#define PATH_NS         1000000ULL
#define BUCKET_FRAMES   2.0
#define QUEUE           8192
#define LINE_RATE_BPS   20000000ULL
#define CIR_MBPS        8.0
#define DELAY_LIMIT_MS  6.0 /* The path takes 1 ms, and a stall adds 8 */
#define LOSS_LIMIT_PCT  0.5
#define UNTIL_UNPOLICED 0.0

typedef struct {
    const char *name;
    unsigned    stalls;     /* 2: between the stamp and the sending of a frame too */
    bool        policed;    /* At the rate the test offers, two frames deep */
    unsigned    drops_each; /* The path drops one frame in this many; 0 for none */
    uint64_t    slow_ns;    /* Added to one frame in fifty */
    unsigned    own_drops;  /* This computer's socket drops one reply in this many */
    bool        silent;
    unsigned    slow_each;  /* One frame in this many is slow; 0 for one in fifty */
    double      limit_ms;   /* Of the delay; 0 for DELAY_LIMIT_MS */
    bool        by_mean;    /* Missed on the mean delay, which TSN has no limit for */
    bool        passes, explained;
    uint64_t    send_ns;    /* What sending a frame takes, after its stamp */
} case_t;

static const case_t cases[] = {
    {.name = "even stream, strict policer", .policed = true, .passes = true},
    {.name = "stalls, strict policer", .stalls = 1, .policed = true, .explained = true},
    {.name = "stalls, and nothing on the path", .stalls = 1, .explained = true},
    {.name = "even stream, path loses 5 %", .drops_each = 20},
    {.name = "stalls, path loses a third", .stalls = 1, .drops_each = 3},
    {.name = "even stream, path 30 ms slow", .slow_ns = 30000000ULL},
    {.name = "stalls, path 30 ms slow", .stalls = 1, .slow_ns = 30000000ULL},
    {.name = "own socket drops 5 %", .own_drops = 20, .explained = true},
    {.name = "stalls, nothing comes back", .stalls = 1, .silent = true},
    {.name      = "stalls, half the frames 13 ms slow",
     .stalls    = 1,
     .slow_ns   = 13000000ULL,
     .slow_each = 2,
     .by_mean   = true},
    {.name = "stalls, no path meets the limit", .stalls = 1, .limit_ms = 1e-6},
    {.name = "stalls, sending and reading", .stalls = 2, .explained = true},
    {.name = "the same, path 30 ms slow", .stalls = 2, .slow_ns = 30000000ULL},
    {.name = "every sending takes 0.3 ms", .limit_ms = 1.1, .explained = true, .send_ns = 300000},
    {.name      = "the same, half the frames 1 ms slow",
     .slow_ns   = 1000000ULL,
     .slow_each = 2,
     .limit_ms  = 1.1,
     .by_mean   = true,
     .send_ns   = 300000},
};

static const case_t *now_running;
static double        policed_fps;
static double        tokens;
static uint64_t      last_token_ns, next_stall_ns, sent_count, own_dropped;
static bool          stalled_sending;
static packet_t      in_flight[QUEUE];
static unsigned      head, tail;

static double delay_limit_ms(void)
{
    return now_running->limit_ms > 0 ? now_running->limit_ms : DELAY_LIMIT_MS;
}

static bool path_forwards(uint64_t at)
{
    const case_t *c = now_running;
    sent_count++;
    if (c->silent || (c->drops_each > 0 && sent_count % c->drops_each == 0)) {
        return false;
    }
    if (!c->policed || policed_fps <= UNTIL_UNPOLICED) {
        return true;
    }
    tokens += (double)(at - last_token_ns) * policed_fps / 1e9;
    tokens        = tokens > BUCKET_FRAMES ? BUCKET_FRAMES : tokens;
    last_token_ns = at;
    if (tokens < 1.0) {
        return false;
    }
    tokens -= 1.0;
    return true;
}

static int device_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    clock_ns += now_running->send_ns;
    if (now_running->stalls > 1 && clock_ns >= next_stall_ns) {
        clock_ns += STALL_NS;
        stalled_sending = true;
    }
    for (int i = 0; i < count; i++) {
        if (!path_forwards(pkts[i].timestamp)) {
            continue;
        }
        if (now_running->own_drops > 0 && sent_count % now_running->own_drops == 0) {
            own_dropped++;
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy || head - tail == QUEUE) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        const uint64_t extra =
            sent_count % (now_running->slow_each > 0 ? now_running->slow_each : 50) == 0
                ? now_running->slow_ns
                : 0;
        in_flight[head++ % QUEUE] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = clock_ns + PATH_NS + extra};
    }
    return count;
}

/* Replies are timed as they are read, so one that waits out a stall reads late. */
static int device_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    clock_ns += 5000;
    if (now_running->stalls > 0 && clock_ns >= next_stall_ns &&
        (now_running->stalls == 1 || stalled_sending)) {
        stalled_sending = false;
        clock_ns += STALL_NS;
        next_stall_ns = clock_ns + STALL_EVERY_NS;
    }
    int n = 0;
    /* A slow frame does not hold up those behind it. */
    for (unsigned i = tail; i != head && n < max_count; i++) {
        packet_t *p = &in_flight[i % QUEUE];
        if (!p->data || p->timestamp > clock_ns) {
            continue;
        }
        pkts[n]             = *p;
        pkts[n++].timestamp = clock_ns;
        p->data             = NULL;
    }
    while (tail != head && !in_flight[tail % QUEUE].data) {
        tail++;
    }
    return n;
}

static uint64_t device_own_drops(worker_ctx_t *wctx)
{
    (void)wctx;
    const uint64_t n = own_dropped;
    own_dropped      = 0;
    return n;
}

static const struct platform_ops device_ops = {
    .name              = "device",
    .init              = fake_init,
    .cleanup           = fake_cleanup,
    .send_batch        = device_send,
    .recv_batch        = device_recv,
    .release_batch     = fake_release,
    .get_tx_timestamp  = fake_timestamp,
    .get_rx_timestamp  = fake_timestamp,
    .take_kernel_drops = device_own_drops,
};

typedef struct {
    bool   passed, explained;
    double loss_pct;
} outcome_t;

static outcome_t run_y1564(rfc2544_ctx_t *ctx)
{
    policed_fps             = CIR_MBPS * 1e6 / (FRAME_SIZE * 8) * 1.001;
    y1564_service_t service = {.service_id = 1, .frame_size = FRAME_SIZE, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps          = CIR_MBPS;
    service.sla.fd_threshold_ms   = delay_limit_ms();
    service.sla.fdv_threshold_ms  = delay_limit_ms();
    service.sla.flr_threshold_pct = LOSS_LIMIT_PCT;
    y1564_perf_result_t r;
    if (y1564_perf_test(ctx, &service, 1, 2, &r) < 0) {
        abort();
    }
    return (outcome_t){r.service_pass, r.host_explains, r.flr_pct};
}

static outcome_t run_mef(rfc2544_ctx_t *ctx)
{
    policed_fps              = CIR_MBPS * 1e6 / (FRAME_SIZE * 8) * 1.001;
    mef_config_t      config = {.service_id = "svc",
                                .cir_kbps   = (uint32_t)(CIR_MBPS * 1000),
                                .sla        = {.mfd_threshold_us  = delay_limit_ms() * 1e3,
                                               .fdr_threshold_us  = delay_limit_ms() * 1e3,
                                               .flr_threshold_pct = LOSS_LIMIT_PCT},
                                .perf_test_duration_sec = 2,
                                .frame_size             = FRAME_SIZE};
    mef_perf_result_t r;
    if (mef_perf_test(ctx, &config, &r) < 0) {
        abort();
    }
    return (outcome_t){r.overall_passed, r.host_explains, r.flr_pct};
}

static outcome_t run_tsn(rfc2544_ctx_t *ctx)
{
    policed_fps = (double)LINE_RATE_BPS / ((FRAME_SIZE + 20) * 8) / 2 * 1.001;
    tsn_config_t config;
    tsn_default_config(&config);
    config.duration_sec    = 2;
    config.warmup_sec      = 1;
    config.frame_size      = FRAME_SIZE;
    config.max_latency_ns  = (uint32_t)(delay_limit_ms() * 1e6);
    config.max_mean_dev_ns = (uint32_t)(delay_limit_ms() * 1e6);
    config.max_loss_pct    = LOSS_LIMIT_PCT;
    tsn_latency_result_t r;
    if (tsn_latency_test(ctx, &config, &r) < 0) {
        abort();
    }
    return (outcome_t){r.overall_passed, r.host_explains, r.loss_pct};
}

static const struct {
    const char *name;
    outcome_t (*run)(rfc2544_ctx_t *ctx);
} tests[] = {{"y1564_perf", run_y1564}, {"mef_perf", run_mef}, {"tsn_latency", run_tsn}};

int main(void)
{
    int failures = 0;
    for (size_t t = 0; t < sizeof(tests) / sizeof(tests[0]); t++) {
        for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
            const case_t *c = &cases[i];
            if (c->by_mean && tests[t].run == run_tsn) {
                continue;
            }
            now_running        = c;
            clock_ns           = SECOND_NS;
            next_stall_ns      = clock_ns + STALL_EVERY_NS;
            tokens             = BUCKET_FRAMES;
            last_token_ns      = clock_ns;
            sent_count         = 0;
            own_dropped        = 0;
            stalled_sending    = false;
            rfc2544_ctx_t *ctx = fake_context(true);
            if (!ctx) {
                abort();
            }
            ctx->platform         = &device_ops;
            ctx->line_rate        = LINE_RATE_BPS;
            const outcome_t got   = tests[t].run(ctx);
            const bool      right = got.passed == c->passes && got.explained == c->explained;
            fprintf(stderr, "%-12s %-32s passed %d, explained %d, %.2f %% lost%s\n", tests[t].name,
                    c->name, got.passed, got.explained, got.loss_pct, right ? "" : "   <- WRONG");
            failures += !right;
            rfc2544_cleanup(ctx);
            for (; tail != head; tail++) {
                free(in_flight[tail % QUEUE].data);
                in_flight[tail % QUEUE].data = NULL;
            }
        }
    }
    if (failures > 0) {
        fprintf(stderr, "FAIL: %d of the verdicts are wrong\n", failures);
        return 1;
    }
    fprintf(stderr, "PASS: test_host_explains\n");
    return 0;
}
