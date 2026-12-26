/*
 * test_duplicates.c - a duplicated frame does not stand in for a lost one
 * (stem#2534)
 *
 * This path returns every frame twice and drops one in ten. Counting copies, a
 * run got back 180 % of what it sent and read as lossless in every test.
 *
 * Nor does a frame of another test master, which a port in a bridge receives too: its
 * signature, number and time are as good, and only its addresses are not the test's.
 */

#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

#define DROP_EVERY 10

typedef struct {
    uint8_t source[4], destination[4];
} addresses_t;

static const addresses_t sent      = {{10, 0, 0, 1}, {10, 0, 0, 2}};
static const addresses_t swapped   = {{10, 0, 0, 2}, {10, 0, 0, 1}};
static const addresses_t foreign[] = {
    {{10, 0, 0, 3}, {10, 0, 0, 4}},
    {{10, 0, 0, 3}, {10, 0, 0, 2}}, /* to the same reflector */
    {{10, 0, 0, 2}, {10, 0, 0, 3}}, /* and its answer */
};

static bool with_foreign_frames;

static void comes_back(const packet_t *pkt, const addresses_t *addresses)
{
    enum {
        ADDRESSES = 26
    };
    uint8_t *copy = malloc(pkt->len);
    if (!copy) {
        abort();
    }
    memcpy(copy, pkt->data, pkt->len);
    memcpy(copy + ADDRESSES, addresses, sizeof(*addresses));
    fake_echoed[fake_echoed_count++] =
        (packet_t){.data = copy, .len = pkt->len, .timestamp = pkt->timestamp + 1000};
}

static int duplicating_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    for (int i = 0; i < count; i++) {
        if (fake_echoed_count + 2 > FAKE_ECHO_DEPTH) {
            return i;
        }
        const uint32_t number = pkts[i].seq_num;
        if (number % DROP_EVERY != 0) {
            /* A reflector may leave the addresses in place. */
            comes_back(&pkts[i], number % 2 == 0 ? &swapped : &sent);
            if (!with_foreign_frames) {
                comes_back(&pkts[i], &swapped);
            }
        } else if (with_foreign_frames) {
            comes_back(&pkts[i], &foreign[number / DROP_EVERY % 3]);
        }
    }
    return count;
}

static const struct platform_ops duplicating_ops = {
    .name             = "duplicating",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = duplicating_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static int failures;

static void expect_loss(const char *what, int ret, uint64_t sent, uint64_t returned)
{
    const double loss = sent > returned ? 100.0 * (double)(sent - returned) / (double)sent : 0.0;
    fprintf(stderr, "%-20s sent %6llu, counted back %6llu: %.2f%% lost\n", what,
            (unsigned long long)sent, (unsigned long long)returned, loss);
    if (ret < 0 || sent < 40 || fabs(loss - 100.0 / DROP_EVERY) > 0.5 + 100.0 / (double)sent) {
        fprintf(stderr, "FAIL: %s, want %d%% lost\n", what, 100 / DROP_EVERY);
        failures++;
    }
}

static rfc2544_ctx_t *duplicating_context(void)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &duplicating_ops;
    ctx->line_rate = 10000000ULL;
    memcpy(&ctx->way.local_ip, sent.source, sizeof(ctx->way.local_ip));
    memcpy(&ctx->way.remote_ip, sent.destination, sizeof(ctx->way.remote_ip));
    return ctx;
}

/* Numbers wrap at 32 bits in a long run, and a frame far behind is not a copy. */
static void window(void)
{
    frames_seen_t *seen = frames_seen_create();
    if (!seen) {
        abort();
    }
    uint64_t       wrong = 0;
    const uint32_t start = UINT32_MAX - 3000000U;
    /* Walk the window up to the wrap in steps it can follow. */
    for (uint64_t n = 0; n < start; n += (1U << 30)) {
        frames_seen_first(seen, (uint32_t)n);
    }
    for (uint32_t i = 0; i < 6000000U; i++) {
        const uint32_t seq = start + i;
        wrong += frames_seen_first(seen, seq) ? 0 : 1;
        wrong += frames_seen_first(seen, seq) ? 1 : 0;
        if (i > 500000U && i % 100000U == 0) {
            wrong += frames_seen_first(seen, seq - 500000U) ? 1 : 0;
        }
    }
    free(seen);
    if (wrong > 0) {
        fprintf(stderr, "FAIL: %llu frames misjudged across the 32-bit wrap\n",
                (unsigned long long)wrong);
        failures++;
    }
}

static void every_stream(void)
{
    trial_result_t trial;
    rfc2544_ctx_t *ctx = duplicating_context();
    int            ret = run_trial(ctx, 512, 50.0, 1, 0, &trial);
    expect_loss("run_trial", ret, trial.packets_sent, trial.packets_recv);
    ret = run_trial_custom(ctx, 512, 50.0, 1, 0, MEF_SIGNATURE, 0, &trial);
    expect_loss("run_trial_custom", ret, trial.packets_sent, trial.packets_recv);

    ret = run_probe_trial(ctx, 128, 100, 5, Y1731_SIGNATURE, 0, &trial);
    expect_loss("run_probe_trial", ret, trial.packets_sent, trial.packets_recv);

    static stream_outcome_t stream;
    const stream_plan_t     plan = {.first_rate_pct = 50, .first_sec = 1};
    ret                          = run_outage_stream(ctx, 512, &plan, &stream);
    expect_loss("run_outage_stream", ret, stream.frames_sent, stream.frames_returned);

    burst_outcome_t burst;
    ret = run_burst(ctx, 512, 1000, (burst_cost_t){.of_pause = 1}, &burst);
    expect_loss("run_burst", ret, burst.frames_sent, burst.frames_returned);
    rfc2544_cleanup(ctx);

    ctx                     = duplicating_context();
    y1564_service_t service = {.service_id = 1, .frame_size = 512, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps = 5.0;
    y1564_perf_result_t perf;
    ret = y1564_perf_test(ctx, &service, 1, 1, &perf);
    expect_loss("y1564_perf_test", ret, perf.frames_tx, perf.frames_rx);
    if (perf.service_pass) {
        fprintf(stderr, "FAIL: a service that lost a tenth of its frames passed\n");
        failures++;
    }
    rfc2544_cleanup(ctx);
}

int main(void)
{
    window();
    every_stream();
    with_foreign_frames = true;
    fprintf(stderr, "with another test master's frames in place of the lost ones:\n");
    every_stream();
    return failures > 0 ? 1 : 0;
}
