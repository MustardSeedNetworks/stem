/*
 * test_repeat_short_step.c - a step this computer sent too little of is sent once
 * more, and one that lost frames is not
 *
 * Something on the computer stops every program for 15 ms, several times in a row, as
 * reading a fan control does on some laptops (D-STEM-199). The pacer makes up 10 ms of
 * each, so a short step ends more than 1 % under its rate, on a path that lost nothing.
 */

#include <math.h>

/* Coarser than the default: a step is long, and its timing is in milliseconds. */
#define CLOCK_READ_NS 2000ULL
#include "fake_clock.h"
#include "fake_platform.h"

#define FRAME_SIZE     512
#define LINE_RATE_BPS  20000000ULL
#define CIR_MBPS       4.0
#define DELAY_LIMIT_MS 100.0 /* No freeze reaches it */
#define STEP_SEC       4
#define FREEZE_NS      15000000ULL
#define FREEZES        12 /* 60 ms lost for good, 1.5 % of a step */
#define FREEZE_GAP_NS  1000000ULL
#define QUEUE          8192

typedef struct {
    const char *name;
    unsigned    frozen_trials; /* How many trials in a row have a cluster of freezes */
    unsigned    drops_each;    /* The path drops one frame in this many; 0 for none */
    unsigned    drops_from;    /* From this trial on */
    /* Expected of the first step, and of the test. */
    unsigned trials;
    bool     repeated, still_short, passes;
} case_t;

static const case_t cases[] = {
    {.name = "no freeze", .trials = 4, .passes = true},
    {.name = "frozen once", .frozen_trials = 1, .trials = 5, .repeated = true, .passes = true},
    {.name          = "frozen both times",
     .frozen_trials = 2,
     .trials        = 5,
     .repeated      = true,
     .still_short   = true,
     .passes        = true},
    {.name          = "frozen, and the path loses",
     .frozen_trials = 1,
     .drops_each    = 20,
     .trials        = 4,
     .still_short   = true},
    {.name          = "the path loses the second time",
     .frozen_trials = 1,
     .drops_each    = 20,
     .drops_from    = 2,
     .trials        = 5,
     .repeated      = true},
    {.name = "the path loses, no freeze", .drops_each = 20, .trials = 4},
};

static const case_t *now_running;
static unsigned      trials, freezes_left;
static uint64_t      freeze_at_ns, last_sent_ns, sent_count, shortest_gap_ns;
static packet_t      in_flight[QUEUE];
static unsigned      head, tail;
static bool          measuring;

/* A trial asks for the frames its socket dropped when its measurement starts, and again
 * when it ends. */
static uint64_t device_own_drops(worker_ctx_t *wctx)
{
    (void)wctx;
    measuring    = !measuring;
    last_sent_ns = 0;
    if (measuring) {
        trials++;
        freezes_left = trials <= now_running->frozen_trials ? FREEZES : 0;
        freeze_at_ns = clock_ns + SECOND_NS;
    }
    return 0;
}

static void note_gap(uint64_t at)
{
    if (last_sent_ns > 0 && at - last_sent_ns < shortest_gap_ns) {
        shortest_gap_ns = at - last_sent_ns;
    }
    last_sent_ns = at;
}

static int device_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count; i++) {
        note_gap(clock_ns);
        sent_count++;
        if (now_running->drops_each > 0 && trials >= now_running->drops_from &&
            sent_count % now_running->drops_each == 0) {
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy || head - tail == QUEUE) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        in_flight[head++ % QUEUE] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = clock_ns + 1000000};
    }
    return count;
}

static int device_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    clock_ns += 5000;
    if (freezes_left > 0 && clock_ns >= freeze_at_ns) {
        clock_ns += FREEZE_NS;
        freezes_left--;
        freeze_at_ns = clock_ns + FREEZE_GAP_NS;
    }
    int n = 0;
    for (; tail != head && n < max_count && in_flight[tail % QUEUE].timestamp <= clock_ns; tail++) {
        pkts[n]             = in_flight[tail % QUEUE];
        pkts[n++].timestamp = clock_ns;
    }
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
    bool            passed, is_short;
    double          target_mbps, offered_mbps;
    first_attempt_t first;
} outcome_t;

static outcome_t run_y1564(rfc2544_ctx_t *ctx)
{
    ctx->config.y1564.step_duration_sec = STEP_SEC;
    for (int i = 0; i < Y1564_CONFIG_STEPS; i++) {
        ctx->config.y1564.config_steps[i] = 25.0 * (i + 1);
    }
    y1564_service_t service = {.service_id = 1, .frame_size = FRAME_SIZE, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps          = CIR_MBPS;
    service.sla.fd_threshold_ms   = DELAY_LIMIT_MS;
    service.sla.fdv_threshold_ms  = DELAY_LIMIT_MS;
    service.sla.flr_threshold_pct = 0.5;
    y1564_config_result_t r;
    if (y1564_config_test(ctx, &service, &r) < 0) {
        abort();
    }
    const y1564_step_result_t *s = &r.steps[0];
    return (outcome_t){r.service_pass, s->generator_limited, s->target_rate_mbps,
                       s->offered_rate_mbps, s->first_attempt};
}

static outcome_t run_mef(rfc2544_ctx_t *ctx)
{
    mef_config_t        config = {.service_id = "svc",
                                  .cir_kbps   = (uint32_t)(CIR_MBPS * 1000),
                                  .sla        = {.mfd_threshold_us  = DELAY_LIMIT_MS * 1e3,
                                                 .fdr_threshold_us  = DELAY_LIMIT_MS * 1e3,
                                                 .flr_threshold_pct = 0.5},
                                  .config_test_duration_sec = STEP_SEC,
                                  .frame_size               = FRAME_SIZE};
    mef_config_result_t r;
    if (mef_config_test(ctx, &config, &r) < 0) {
        abort();
    }
    const mef_step_result_t *s = &r.steps[0];
    return (outcome_t){r.overall_passed, s->generator_limited, s->target_rate_mbps,
                       s->offered_rate_mbps, s->first_attempt};
}

static const struct {
    const char *name;
    outcome_t (*run)(rfc2544_ctx_t *ctx);
} tests[] = {{"y1564_config", run_y1564}, {"mef_config", run_mef}};

/* Both attempts are in the result, and the first is the short one. */
static bool attempts_right(const case_t *c, const outcome_t *got)
{
    const first_attempt_t *f = &got->first;
    if (f->ran != c->repeated || got->is_short != c->still_short) {
        return false;
    }
    return !f->ran || (f->offered_rate_mbps > 0 && f->offered_rate_mbps < 0.99 * got->target_mbps &&
                       f->frames_tx > 0 && f->frames_rx == f->frames_tx && f->flr_pct == 0.0);
}

int main(void)
{
    int failures = 0;
    /* No frame may leave closer to the last than at 1.25 times the highest rate. */
    const uint64_t closest_ns = (uint64_t)(FRAME_SIZE * 8 / (CIR_MBPS * 1.25) * 1e3 * 0.9);
    for (size_t t = 0; t < sizeof(tests) / sizeof(tests[0]); t++) {
        for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
            const case_t *c    = &cases[i];
            now_running        = c;
            clock_ns           = SECOND_NS;
            trials             = 0;
            measuring          = false;
            freezes_left       = 0;
            last_sent_ns       = 0;
            sent_count         = 0;
            shortest_gap_ns    = UINT64_MAX;
            rfc2544_ctx_t *ctx = fake_context(true);
            if (!ctx) {
                abort();
            }
            ctx->platform         = &device_ops;
            ctx->line_rate        = LINE_RATE_BPS;
            const outcome_t got   = tests[t].run(ctx);
            const bool      right = got.passed == c->passes && trials == c->trials &&
                               attempts_right(c, &got) && shortest_gap_ns >= closest_ns;
            fprintf(stderr,
                    "%-12s %-32s passed %d, %u trials, first %.3f, last %.3f of %.3f Mbps, "
                    "closest frames %.0f us%s\n",
                    tests[t].name, c->name, got.passed, trials, got.first.offered_rate_mbps,
                    got.offered_mbps, got.target_mbps, (double)shortest_gap_ns / 1e3,
                    right ? "" : "   <- WRONG");
            failures += !right;
            rfc2544_cleanup(ctx);
            for (; tail != head; tail++) {
                free(in_flight[tail % QUEUE].data);
            }
        }
    }
    if (failures > 0) {
        fprintf(stderr, "FAIL: %d of the runs are wrong\n", failures);
        return 1;
    }
    fprintf(stderr, "PASS: test_repeat_short_step\n");
    return 0;
}
