/*
 * test_search_host_loss.c - a throughput search does not settle below the
 * device's rate for loss this computer caused, without saying so (stem#2599)
 *
 * The device's rate is known and the clock is the test's own. Whatever the
 * computer does, a search has two honest answers: the device's rate, or a lower
 * one marked as limited by this computer.
 */

#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

#define FRAME_SIZE     512
#define LINE_RATE_BPS  20000000ULL
#define RESOLUTION_PCT 1.0
#define STALL_NS       8000000ULL
#define BUCKET_FRAMES  2.0
#define QUEUE          8192

typedef struct {
    const char *name;
    double      device_pct;     /* What the device passes, as a share of the line */
    uint64_t    stall_every_ns; /* 0 for a computer that keeps up */
    uint64_t    drops_until_ns; /* This computer's socket drops replies until then */
    bool        silent;
    bool        loses_1_pct;    /* The device drops every 100th frame at any rate */
    int         limited;        /* 1 marked, 0 not, -1 either */
} case_t;

static const case_t cases[] = {
    {"passes the whole line", 100, 0, 0, false, false, 0},
    {"passes 60 %", 60, 0, 0, false, false, 0},
    {"passes the line, a pause a second", 100, 1000000000ULL, 0, false, false, -1},
    {"passes 60 %, a pause a second", 60, 1000000000ULL, 0, false, false, -1},
    {"passes 60 %, pauses all the time", 60, 100000000ULL, 0, false, false, -1},
    {"own socket drops at first, then not", 100, 0, 3000000000ULL, false, false, 0},
    {"own socket drops for good", 100, 0, UINT64_MAX, false, false, 1},
    {"nothing comes back", 100, 100000000ULL, 0, true, false, 0},
};

/* Of 10 s, two pauses are 0.16 %: too little to explain the device's loss. */
static const case_t loses_1_pct = {"loses 1 %, two pauses", 100, 4000000000ULL, 0, false, true, 0};

static const case_t *now_running;
static double        tokens;
static uint64_t      last_token_ns, next_stall_ns, sent_count, own_dropped;
static packet_t      in_flight[QUEUE];
static unsigned      head, tail;

static double line_fps(void)
{
    return (double)LINE_RATE_BPS / ((FRAME_SIZE + 20) * 8);
}

static bool device_passes(uint64_t at)
{
    if (now_running->silent) {
        return false;
    }
    if (now_running->loses_1_pct && sent_count % 100 == 0) {
        return false;
    }
    if (now_running->device_pct >= 100) {
        return true;
    }
    tokens += (double)(at - last_token_ns) * line_fps() * now_running->device_pct / 100 / 1e9;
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
    for (int i = 0; i < count; i++) {
        sent_count++;
        if (!device_passes(pkts[i].timestamp)) {
            continue;
        }
        if (clock_ns < now_running->drops_until_ns && sent_count % 50 == 0) {
            own_dropped++;
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy || head - tail == QUEUE) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        in_flight[head++ % QUEUE] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp + 1000};
    }
    return count;
}

static int device_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    clock_ns += 5000;
    if (now_running->stall_every_ns > 0 && clock_ns >= next_stall_ns) {
        clock_ns += STALL_NS;
        next_stall_ns = clock_ns + now_running->stall_every_ns;
    }
    int n = 0;
    while (tail != head && n < max_count) {
        pkts[n++] = in_flight[tail++ % QUEUE];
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
    double rate_pct;
    bool   limited;
} outcome_t;

static outcome_t run_rfc2544(rfc2544_ctx_t *ctx)
{
    ctx->config.initial_rate_pct   = 100.0;
    ctx->config.resolution_pct     = RESOLUTION_PCT;
    ctx->config.max_iterations     = 20;
    ctx->config.trial_duration_sec = 1;
    ctx->config.warmup_sec         = 0;
    ctx->config.acceptable_loss    = 0.0;
    throughput_result_t r          = {0};
    uint32_t            count      = 1;
    if (rfc2544_throughput_test(ctx, FRAME_SIZE, &r, &count) < 0) {
        abort();
    }
    return (outcome_t){r.offered_rate_pct, r.generator_limited};
}

static outcome_t run_rfc2889(rfc2544_ctx_t *ctx)
{
    rfc2889_config_t config;
    rfc2889_default_config(&config);
    config.frame_size         = FRAME_SIZE;
    config.trial_duration_sec = 1;
    config.warmup_sec         = 0;
    rfc2889_fwd_result_t r    = {0};
    if (rfc2889_forwarding_test(ctx, &config, &r) < 0) {
        abort();
    }
    return (outcome_t){r.offered_rate_pct, r.generator_limited};
}

static const struct {
    const char *name;
    outcome_t (*run)(rfc2544_ctx_t *ctx);
} searches[] = {{"rfc2544_throughput", run_rfc2544}, {"rfc2889_forwarding", run_rfc2889}};

/* Start a case on a fresh clock and device. */
static rfc2544_ctx_t *begin(const case_t *c)
{
    now_running        = c;
    clock_ns           = SECOND_NS;
    next_stall_ns      = clock_ns + c->stall_every_ns;
    tokens             = BUCKET_FRAMES;
    last_token_ns      = clock_ns;
    sent_count         = 0;
    own_dropped        = 0;
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &device_ops;
    ctx->line_rate = LINE_RATE_BPS;
    return ctx;
}

static void end(rfc2544_ctx_t *ctx)
{
    rfc2544_cleanup(ctx);
    for (; tail != head; tail++) {
        free(in_flight[tail % QUEUE].data);
    }
}

/* The loss sweep has no limit, so it gives each loss with the part this computer
 * could have caused. The device's own is between the two. */
static int check_loss_sweep(const case_t *c)
{
    rfc2544_ctx_t *ctx             = begin(c);
    ctx->config.loss_start_pct     = 100;
    ctx->config.loss_end_pct       = 40;
    ctx->config.loss_step_pct      = 20;
    ctx->config.trial_duration_sec = 1;
    ctx->config.warmup_sec         = 0;
    frame_loss_point_t rows[8];
    uint32_t           count = 0;
    if (rfc2544_frame_loss_test(ctx, FRAME_SIZE, rows, 8, &count) < 0) {
        abort();
    }
    end(ctx);

    int        wrong = count != 4;
    const bool quiet = c->stall_every_ns == 0 && c->drops_until_ns == 0;
    for (uint32_t i = 0; i < count; i++) {
        const frame_loss_point_t *r    = &rows[i];
        const double              rate = r->offered_rate_pct;
        const double              own =
            c->silent ? 100.0
                                   : fmax(0, 100.0 * (r->sent_rate_pct - c->device_pct) / r->sent_rate_pct);
        const bool holds = own <= r->loss_pct + 0.5 &&
                           own >= r->loss_pct - r->host_loss_pct - 0.5 &&
                           !(quiet && r->host_loss_pct > 0) && r->sent_rate_pct > rate * 0.9;
        fprintf(stderr,
                "rfc2544_frame_loss %-36s at %3.0f %%: %6.2f %% lost, up to %.2f %% by this "
                "computer; the device loses %.2f %%%s\n",
                c->name, rate, r->loss_pct, r->host_loss_pct, own, holds ? "" : "   <- WRONG");
        wrong += !holds;
    }
    return wrong;
}

/* The loss is of the frames sent. What was given up in a pause is neither sent nor
 * lost, and does not take the device's own loss away. */
static int check_own_loss_stays(void)
{
    rfc2544_ctx_t *ctx             = begin(&loses_1_pct);
    ctx->config.loss_start_pct     = 100;
    ctx->config.loss_end_pct       = 100;
    ctx->config.loss_step_pct      = 10;
    ctx->config.trial_duration_sec = 10;
    ctx->config.warmup_sec         = 0;
    frame_loss_point_t row;
    uint32_t           count = 0;
    if (rfc2544_frame_loss_test(ctx, FRAME_SIZE, &row, 1, &count) < 0) {
        abort();
    }
    end(ctx);
    const double due   = 10 * line_fps();
    const bool   holds = count == 1 && fabs(row.loss_pct - 1.0) < 0.01 && row.host_loss_pct > 0 &&
                       row.host_loss_pct < 0.3 && (double)row.frames_sent < due * 0.999 &&
                       (double)row.frames_sent > due * 0.997;
    fprintf(stderr, "%s: %.3f %% lost of %llu sent (%.0f due), up to %.3f %% by this computer%s\n",
            loses_1_pct.name, row.loss_pct, (unsigned long long)row.frames_sent, due,
            row.host_loss_pct, holds ? "" : "   <- WRONG");
    return !holds;
}

int main(void)
{
    int failures = 0;
    for (size_t t = 0; t < sizeof(searches) / sizeof(searches[0]); t++) {
        for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
            const case_t  *c   = &cases[i];
            rfc2544_ctx_t *ctx = begin(c);

            const outcome_t got   = searches[t].run(ctx);
            const double    truth = c->silent ? 0 : c->device_pct;
            const bool      found =
                got.rate_pct <= truth + 0.5 && got.rate_pct >= truth - 2 * RESOLUTION_PCT;
            const bool honest = got.rate_pct <= truth + 0.5 && (found || got.limited);
            const bool marked = c->limited < 0 || got.limited == (c->limited == 1);
            fprintf(stderr, "%-18s %-36s %5.1f %% of the line%s%s\n", searches[t].name, c->name,
                    got.rate_pct, got.limited ? ", limited by this computer" : "",
                    honest && marked ? "" : "   <- WRONG");
            failures += !(honest && marked);
            end(ctx);
        }
    }
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        failures += check_loss_sweep(&cases[i]);
    }
    failures += check_own_loss_stays();
    if (failures > 0) {
        fprintf(stderr, "FAIL: %d results are not the device's\n", failures);
        return 1;
    }
    fprintf(stderr, "PASS: test_search_host_loss\n");
    return 0;
}
