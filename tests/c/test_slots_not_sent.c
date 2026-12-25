/*
 * test_slots_not_sent.c - what was not sent is said, not passed over (stem#2726)
 *
 * A card that never shows a waiting frame is offered 99.98 % of a full line, and every
 * search reports that rate. Slots whose frames the card refuses are counted, and explain
 * no loss: they only make the stream slower.
 */

#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

typedef struct pacing_ctx pacing_ctx_t;

pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct);
uint64_t      pacing_frames_given_up(const pacing_ctx_t *ctx);
void          pacing_destroy(pacing_ctx_t *ctx);

#define FRAME_SIZE    512
#define LINE_RATE_BPS 20000000ULL
#define QUEUE         256
#define OFFERED_PCT   99.98

static packet_t in_flight[QUEUE];
static unsigned head, tail;
static int      takes;                      /* Of each batch; negative for an error */
static uint64_t slots, sent_count;
static unsigned refuses_every, loses_every; /* 0 for never */

static int card_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count; i++) {
        if (refuses_every > 0 && ++slots % refuses_every == 0) {
            return i;
        }
        if (loses_every > 0 && ++sent_count % loses_every == 0) {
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

static int card_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    clock_ns += 5000;
    int n = 0;
    while (tail != head && n < max_count) {
        pkts[n++] = in_flight[tail++ % QUEUE];
    }
    return n;
}

static uint64_t looks; /* How often the card was asked what waits */

static uint64_t nothing_waits(worker_ctx_t *wctx)
{
    (void)wctx;
    looks++;
    return 0;
}

static int refusing_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    (void)pkts;
    return takes < count ? takes : count;
}

static const struct platform_ops silent_card = {
    .name             = "silent card",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = card_send,
    .recv_batch       = card_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
    .tx_waiting       = nothing_waits,
};

static const struct platform_ops refusing_card = {
    .name       = "refusing card",
    .init       = fake_init,
    .cleanup    = fake_cleanup,
    .send_batch = refusing_send,
};

static rfc2544_ctx_t *context(const struct platform_ops *ops)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform                  = ops;
    ctx->line_rate                 = LINE_RATE_BPS;
    ctx->config.initial_rate_pct   = 100.0;
    ctx->config.resolution_pct     = 0.01;
    ctx->config.max_iterations     = 20;
    ctx->config.trial_duration_sec = 1;
    return ctx;
}

static int check_rate(const char *name, int ret, double offered_pct)
{
    const bool holds = ret == 0 && fabs(offered_pct - OFFERED_PCT) < 1e-9;
    fprintf(stderr, "%-24s says it offered %.4f %%%s\n", name, offered_pct,
            holds ? "" : "   <- WRONG");
    return !holds;
}

static int check_offered_rates(void)
{
    int                 wrong      = 0;
    rfc2544_ctx_t      *ctx        = context(&silent_card);
    uint32_t            count      = 1;
    throughput_result_t throughput = {0};
    int                 ret        = rfc2544_throughput_test(ctx, FRAME_SIZE, &throughput, &count);
    wrong += check_rate("throughput", ret, throughput.offered_rate_pct);
    wrong += throughput.generator_limited;

    latency_result_t latency = {0};
    ret                      = rfc2544_latency_test(ctx, FRAME_SIZE, 100.0, &latency);
    wrong += check_rate("latency", ret, latency.offered_rate_pct);

    recovery_result_t recovery = {0};
    ret                        = rfc2544_system_recovery_test(ctx, FRAME_SIZE, 1, &recovery);
    wrong += check_rate("recovery's throughput", ret, recovery.throughput_pct);
    wrong += check_rate("recovery's overload", ret, recovery.overload_rate_pct);
    rfc2544_cleanup(ctx);
    return wrong;
}

static int check_refused(int takes_now)
{
    takes                = takes_now;
    rfc2544_ctx_t *ctx   = context(&refusing_card);
    pacing_ctx_t  *pacer = pacing_create(1000000000ULL, 64, 50.0);
    packet_t       pkts[TX_BURST_MAX];
    uint64_t       claimed = 0;
    uint64_t       sent    = 0;
    for (int i = 0; i < 1000; i++) {
        uint64_t       tx_ns;
        const uint32_t burst = claim_burst(ctx, &ctx->workers[0], pacer, &tx_ns);
        const int      took  = send_burst(ctx, &ctx->workers[0], pacer, pkts, burst);
        claimed += burst;
        sent += took > 0 ? (uint64_t)took : 0;
        clock_ns += 20000; /* Under what is given up, so slots are lost to the card only */
    }
    const uint64_t given_up = pacing_frames_given_up(pacer);
    const bool     holds    = claimed > 2000 && sent + given_up == claimed;
    fprintf(stderr, "takes %2d of a batch: %llu claimed, %llu sent, %llu given up%s\n", takes_now,
            (unsigned long long)claimed, (unsigned long long)sent, (unsigned long long)given_up,
            holds ? "" : "   <- WRONG");
    pacing_destroy(pacer);
    rfc2544_cleanup(ctx);
    return !holds;
}

/* The device drops every 100th frame, and the card refuses every tenth slot. */
static int check_loss_stays_the_devices(void)
{
    refuses_every                  = 10;
    loses_every                    = 100;
    rfc2544_ctx_t *ctx             = context(&silent_card);
    ctx->config.loss_start_pct     = 100;
    ctx->config.loss_end_pct       = 100;
    ctx->config.loss_step_pct      = 10;
    ctx->config.trial_duration_sec = 10;
    frame_loss_point_t row         = {0};
    uint32_t           count       = 0;
    const uint64_t     began       = clock_ns;
    looks                          = 0;
    const int    ret               = rfc2544_frame_loss_test(ctx, FRAME_SIZE, &row, 1, &count);
    const double sec               = (double)(clock_ns - began) / 1e9;
    /* Asking takes a call into the kernel: every half millisecond is enough. */
    const bool few_looks = (double)looks < 2200 * sec + 200;
    rfc2544_cleanup(ctx);
    refuses_every = loses_every = 0;
    const bool holds            = ret == 0 && count == 1 && fabs(row.loss_pct - 1.0) < 0.01 &&
                       row.host_loss_pct == 0 && fabs(row.sent_rate_pct - 90.0) < 0.2 && few_looks;
    fprintf(stderr,
            "refuses 1 in 10: sent %.2f %%, %.3f %% lost, %.3f %% by this computer, "
            "%.0f looks a second%s\n",
            row.sent_rate_pct, row.loss_pct, row.host_loss_pct, (double)looks / sec,
            holds ? "" : "   <- WRONG");
    return !holds;
}

/* Beyond the tolerance of 10 % the rate is this computer's limit, not the device's. */
static int check_too_many_refused_is_marked(void)
{
    refuses_every              = 5;
    rfc2544_ctx_t      *ctx    = context(&silent_card);
    throughput_result_t result = {0};
    uint32_t            count  = 1;
    const int           ret    = rfc2544_throughput_test(ctx, FRAME_SIZE, &result, &count);
    rfc2544_cleanup(ctx);
    refuses_every    = 0;
    const bool holds = ret == 0 && result.generator_limited;
    fprintf(stderr, "refuses 1 in 5: limited by this computer %d%s\n", result.generator_limited,
            holds ? "" : "   <- WRONG");
    return !holds;
}

int main(void)
{
    const int failures = check_offered_rates() + check_refused(-5) + check_refused(0) +
                         check_refused(1) + check_refused(TX_BURST_MAX) +
                         check_loss_stays_the_devices() + check_too_many_refused_is_marked();
    if (failures > 0) {
        fprintf(stderr, "FAIL: %d are wrong\n", failures);
        return 1;
    }
    fprintf(stderr, "PASS: test_slots_not_sent\n");
    return 0;
}
