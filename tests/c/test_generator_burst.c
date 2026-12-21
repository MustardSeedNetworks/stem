/*
 * test_generator_burst.c - a generator behind its pacer sends what it owes in
 * bursts, each frame stamped on its own (D-STEM-114)
 *
 * A trial kicked the transmit ring once per frame, a system call each, which
 * held the AF_XDP generator near 150 kpps. It now sends every frame the pacer
 * says is due in one batch. Each frame of a batch needs its own copy of the
 * template: stamping one shared buffer would send the burst with the last
 * frame's sequence number on every frame. A send that takes only part of a
 * batch must leave no gap in the sequence numbers either.
 */

#include "fake_platform.h"

uint32_t rfc2544_get_seq_num(const uint8_t *data, uint32_t len);
uint32_t custom_get_seq_num(const uint8_t *data, uint32_t len, const char *signature);

#define SIGNATURE "Y.1731 "

static const char *signature;  /* NULL for the RFC 2544 payload */
static int         accept_max; /* most frames a send takes, 0 for all */
static int         largest_burst;
static uint32_t    next_seq;
static bool        out_of_order;

static void reset(const char *sig, int accept)
{
    signature     = sig;
    accept_max    = accept;
    largest_burst = 0;
    next_seq      = 0;
    out_of_order  = false;
}

/* Slow enough per call that a 64-byte trial at full rate falls behind, and
 * checks that the frames it takes carry consecutive sequence numbers. Warmup
 * is off, so the first frame is number 0. */
static int burst_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(200);
    int taken = accept_max > 0 && count > accept_max ? accept_max : count;
    if (count > largest_burst) {
        largest_burst = count;
    }
    for (int i = 0; i < taken; i++) {
        uint32_t seq = signature ? custom_get_seq_num(pkts[i].data, pkts[i].len, signature)
                                 : rfc2544_get_seq_num(pkts[i].data, pkts[i].len);
        if (seq != next_seq) {
            out_of_order = true;
        }
        next_seq = seq + 1;
    }
    return taken;
}

static int empty_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    (void)pkts;
    (void)max_count;
    return 0;
}

static const struct platform_ops burst_ops = {
    .name             = "burst",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = burst_send,
    .recv_batch       = empty_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static int fail(const char *what)
{
    fprintf(stderr, "FAIL: %s\n", what);
    return 1;
}

static int check(const char *path, const trial_result_t *result, int accept)
{
    fprintf(stderr, "%s (accept %d): sent %lu, largest burst %d, next seq %u\n", path, accept,
            result->packets_sent, largest_burst, next_seq);
    if (largest_burst < 2) {
        return fail("a generator behind its pacer still sent one frame a call");
    }
    if (largest_burst > (int)TX_BURST_MAX) {
        return fail("a burst was longer than TX_BURST_MAX");
    }
    if (out_of_order) {
        return fail("the frames sent do not carry consecutive sequence numbers");
    }
    if (result->packets_sent != next_seq) {
        return fail("packets_sent is not the number of frames the platform took");
    }
    return 0;
}

static int mix_trial_bursts(int accept)
{
    rfc2544_ctx_t *ctx = fake_context(false);
    if (!ctx) {
        return fail("context");
    }
    ctx->platform = &burst_ops;
    reset(NULL, accept);

    const imix_config_t fixed = {.entry_count = 1, .entries = {{FRAME_SIZE_64, 1}}};
    trial_result_t      result;
    int                 ret = run_trial_mix(ctx, &fixed, 100.0, 1, 0, &result);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("run_trial_mix");
    }
    if (result.bytes_sent != result.packets_sent * FRAME_SIZE_64) {
        return fail("bytes_sent is not the frames the platform took");
    }
    return check("run_trial_mix", &result, accept);
}

static int custom_trial_bursts(int accept)
{
    rfc2544_ctx_t *ctx = fake_context(false);
    if (!ctx) {
        return fail("context");
    }
    ctx->platform = &burst_ops;
    reset(SIGNATURE, accept);

    trial_result_t result;
    int            ret = run_trial_custom(ctx, FRAME_SIZE_128, 100.0, 1, 0, SIGNATURE, 1, &result);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("run_trial_custom");
    }
    return check("run_trial_custom", &result, accept);
}

int main(void)
{
    int failed = 0;
    failed += mix_trial_bursts(0);
    failed += mix_trial_bursts(3);
    failed += custom_trial_bursts(0);
    failed += custom_trial_bursts(3);
    if (failed) {
        fprintf(stderr, "%d generator burst test(s) failed\n", failed);
        return 1;
    }
    fprintf(stderr, "generator burst tests passed\n");
    return 0;
}
