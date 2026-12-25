/*
 * test_rfc2544_streams.c - back-to-back, recovery and reset against a device
 * whose answers are known (stem#2550)
 *
 * For back-to-back the device buffers a set number of frames, drains them at a
 * fixed rate and drops what does not fit. For recovery and reset it drops
 * everything between two set times. The old tests ran
 * separate one-second trials and reported about 1000 ms whatever happened.
 */

#include <math.h>
#include <time.h>

#include "fake_clock.h"
#include "fake_platform.h"

/* 1000 frames of 1230 bytes a second fill a 10 Mb/s line. */
#define LINE_BPS   10000000ULL
#define FRAME_SIZE 1230
#define LINE_FPS   1000.0

static double   drain_fps;               /* What the device forwards; 0 for all of it */
static double   depth;                   /* Frames it buffers */
static double   queued;                  /* Frames in the buffer */
static uint64_t drained_ns;              /* When the buffer was last drained */
static uint64_t silent_from, silent_for; /* From the first frame of the stream */
static uint64_t first_send_ns;
static uint32_t stall_every; /* The master pauses 400 ms at every nth send; 0 for never */
static uint32_t stalls_left;

static uint64_t now_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

static bool forwards(uint64_t at)
{
    if (silent_for > 0 && at >= first_send_ns + silent_from &&
        at < first_send_ns + silent_from + silent_for) {
        return false;
    }
    if (drain_fps <= 0) {
        return true;
    }
    queued -= (double)(at - drained_ns) * drain_fps / 1e9;
    queued     = queued > 0 ? queued : 0;
    drained_ns = at;
    if (queued + 1 > depth) {
        return false;
    }
    queued += 1;
    return true;
}

static int device_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    static uint32_t sends;
    if (stall_every > 0 && stalls_left > 0 && ++sends % stall_every == 0) {
        stalls_left--;
        usleep(400000);
    }
    for (int i = 0; i < count; i++) {
        const uint64_t at = pkts[i].timestamp;
        if (first_send_ns == 0) {
            first_send_ns = at;
        }
        if (!forwards(at)) {
            continue;
        }
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = at + 1000};
    }
    return count;
}

static const struct platform_ops device_ops = {
    .name             = "device",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = device_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static rfc2544_ctx_t *device(double drain, double buffer)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &device_ops;
    ctx->line_rate = LINE_BPS;
    drain_fps      = drain;
    depth          = buffer;
    queued         = 0;
    drained_ns     = now_ns();
    silent_from    = 0;
    silent_for     = 0;
    first_send_ns  = 0;
    return ctx;
}

static int failures;

static void expect_near(const char *what, double got, double want, double slack)
{
    fprintf(stderr, "%-44s %9.1f (device: %.1f)\n", what, got, want);
    if (fabs(got - want) > slack) {
        fprintf(stderr, "FAIL: %s\n", what);
        failures++;
    }
}

/* A device that forwards half of line rate and buffers 200 frames returns a
 * burst of 400: it drains 200 while they arrive. */
static void back_to_back(void)
{
    rfc2544_ctx_t *ctx = device(LINE_FPS / 2, 200);
    burst_result_t r;
    const int      ret = rfc2544_back_to_back_test(ctx, FRAME_SIZE, 2, &r);
    rfc2544_cleanup(ctx);
    if (ret < 0 || r.generator_limited || r.trials != 2) {
        fprintf(stderr, "FAIL: back-to-back: ret %d, limited %d, trials %u\n", ret,
                r.generator_limited, r.trials);
        failures++;
        return;
    }
    expect_near("longest burst of a 200-frame buffer", r.mean_burst, 400, 12);

    ctx = device(0, 0);
    rfc2544_back_to_back_test(ctx, FRAME_SIZE, 1, &r);
    rfc2544_cleanup(ctx);
    expect_near("longest burst of a device with no limit", r.mean_burst, (double)r.longest_tried,
                0.5);
}

/* A burst the test master paused in is sent again. One that pauses at every 100th send
 * never sends a longer burst whole, so its figure is a lower bound. */
static void back_to_back_on_a_busy_master(void)
{
    rfc2544_ctx_t *ctx = device(0, 0);
    stall_every        = 100;
    stalls_left        = 1;
    burst_result_t r;
    rfc2544_back_to_back_test(ctx, FRAME_SIZE, 1, &r);
    rfc2544_cleanup(ctx);
    fprintf(stderr, "one pause: limited=%d, burst %.0f, %u sent again\n", r.generator_limited,
            r.mean_burst, r.bursts_resent);
    if (r.generator_limited || r.bursts_resent == 0 || r.mean_burst < (double)r.longest_tried) {
        fprintf(stderr, "FAIL: one pause in the test master ended the measurement\n");
        failures++;
    }

    ctx         = device(0, 0);
    stalls_left = UINT32_MAX;
    rfc2544_back_to_back_test(ctx, FRAME_SIZE, 1, &r);
    rfc2544_cleanup(ctx);
    stall_every = 0;
    fprintf(stderr, "always pausing: at least %.0f frames, bound=%d\n", r.mean_burst,
            r.lower_bound);
    if (!r.lower_bound || r.generator_limited || r.mean_burst < 50 || r.mean_burst >= 100) {
        fprintf(stderr, "FAIL: a master that always pauses is not the device's limit\n");
        failures++;
    }
}

/* The rate change and what follows, without the minute of overload the whole
 * test spends first. */
static void recovery(double hold_ms)
{
    /* Dropping from 100 ms before the rate falls at 1 s until hold_ms after. */
    rfc2544_ctx_t *ctx       = device(0, 0);
    silent_from              = 900000000ULL;
    silent_for               = 100000000ULL + (uint64_t)(hold_ms * 1e6);
    const stream_plan_t plan = {
        .first_rate_pct = 100, .first_sec = 1, .second_rate_pct = 25, .second_sec = 2};
    static stream_outcome_t seen;
    const int               ret = run_outage_stream(ctx, FRAME_SIZE, &plan, &seen);
    rfc2544_cleanup(ctx);
    const uint64_t last = seen.outage.last_lost_tx_ns;
    const double   ms   = last > seen.changed_ns ? (double)(last - seen.changed_ns) / 1e6 : 0;
    char           name[64];
    snprintf(name, sizeof(name), "recovery of a device that needs %.0f ms", hold_ms);
    if (ret < 0 || seen.outage.frames_lost == 0 || seen.outage.unreturned > 0) {
        fprintf(stderr, "FAIL: %s: ret %d, lost %llu, unreturned %llu\n", name, ret,
                (unsigned long long)seen.outage.frames_lost,
                (unsigned long long)seen.outage.unreturned);
        failures++;
        return;
    }
    /* The device stops dropping between two sends, so the reading is good to one
     * gap, and to the gap the drop itself fell in. */
    const double gap_ms = (double)seen.longest_send_gap_ns / 1e6;
    expect_near(name, ms, hold_ms, 2 * gap_ms);
    if (gap_ms < 3.9) {
        fprintf(stderr, "FAIL: %s: resolution %.2f ms, but frames go out every 4 ms\n", name,
                gap_ms);
        failures++;
    }
}

static void reset(double outage_ms)
{
    rfc2544_ctx_t *ctx           = device(0, 0);
    silent_from                  = 500000000ULL;
    silent_for                   = (uint64_t)(outage_ms * 1e6);
    const stream_plan_t     plan = {.first_rate_pct = 100, .first_sec = 30, .stop_after_gap = true};
    static stream_outcome_t seen;
    const uint64_t          began = now_ns();
    const int               ret   = run_outage_stream(ctx, FRAME_SIZE, &plan, &seen);
    const double            took  = (double)(now_ns() - began) / 1e9;
    rfc2544_cleanup(ctx);
    char name[64];
    snprintf(name, sizeof(name), "reset of %.0f ms", outage_ms);
    if (ret < 0 || seen.outage.unreturned > 0 || took > 20) {
        fprintf(stderr, "FAIL: %s: ret %d, unreturned %llu, ran %.1f s\n", name, ret,
                (unsigned long long)seen.outage.unreturned, took);
        failures++;
        return;
    }
    /* It starts and ends between two sends, so it reads high by up to two gaps. */
    expect_near(name, (double)seen.outage.longest_ns / 1e6, outage_ms,
                2.0 * (double)seen.longest_send_gap_ns / 1e6 + 0.1);
}

int main(void)
{
    back_to_back();
    back_to_back_on_a_busy_master();
    recovery(0);
    recovery(80);
    recovery(700);
    reset(250);
    reset(1700);
    if (failures == 0) {
        fprintf(stderr, "PASS: test_rfc2544_streams\n");
    }
    return failures > 0 ? 1 : 0;
}
