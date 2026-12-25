/*
 * test_pause_marks.c - what a pause of this computer did to a result is said in the
 * result (stem#2726)
 *
 * Frames that were due in a pause are not sent, so nothing is lost and a trial can read
 * clean at less than its rate. The line here carries one frame after another and the next
 * ones wait at the card, which says how much it holds. The clock is the test's own, so a
 * pause is exactly as long as it says.
 */

#include <math.h>

/* Coarser than the default: a recovery test sends for more than a minute. */
#define CLOCK_READ_NS 2000ULL
/* Linux lets a sleep end 50 us late by default, and waking takes its time as well. */
#define SLEEP_LATE_NS 75000ULL
#include "fake_clock.h"
#include "fake_platform.h"

#define LINE_RATE_BPS 20000000ULL
#define FRAME_SIZE    512
#define TRIAL_SEC     2
#define PATH_NS       1000000ULL
#define PAUSE_NS      15000000ULL /* 10 ms of it can be made up where the line has room */
#define QUEUE         65536
#define EVERY_TRIAL   ~0U
#define MOST_LOADS    20

/* How long the line takes for a frame, with its preamble and gap. */
static uint64_t line_rate_bps, frame_line_ns;

/* The path and this computer. */
static unsigned pause_trials;   /* A bit for each trial that has a pause */
static uint64_t pause_every_ns; /* Or one again and again; 0 for none */
static uint64_t pause_in_ns;    /* Or one of 3 ms so long into each burst; 0 for none */
static uint64_t standing_ns;    /* What waits at the card when a trial starts */
static uint64_t send_ns;        /* What this computer needs to send a frame */
static double   drain_fps;      /* What the device forwards; 0 for all of it */
static double   buffer_frames;
static uint64_t losing_ns;      /* How long it goes on losing once the rate has dropped */
static uint64_t pause_after_drop_ns;

static unsigned pause_drops; /* A bit for each recovery that has a pause */

static unsigned trials, slow_gaps, drops;
static bool     paused_in_burst;
static bool     measuring, dropped, drop_paused;
static uint64_t pause_at_ns, line_free_ns, last_sent_ns, first_sent_ns, dropped_ns, drained_ns,
    sent_count;
static double   buffered;
static packet_t in_flight[QUEUE];
static unsigned head, tail;

/* A trial asks for the frames its socket dropped when its measurement starts, and again
 * when it ends. */
static uint64_t device_own_drops(worker_ctx_t *wctx)
{
    (void)wctx;
    measuring = !measuring;
    if (measuring) {
        const bool pauses = trials < 32 && (pause_trials >> trials & 1U) != 0;
        pause_at_ns       = pauses ? clock_ns + SECOND_NS : pause_at_ns;
        line_free_ns      = standing_ns > 0 ? clock_ns + standing_ns : line_free_ns;
        trials++;
    }
    return 0;
}

/* The rate has dropped when frames come further apart than the line needs, after a long
 * time at the full rate. */
static void watch_rate(void)
{
    const uint64_t gap_ns = clock_ns - last_sent_ns;
    if (gap_ns > SECOND_NS / 10) {
        first_sent_ns   = clock_ns;
        paused_in_burst = false;
        dropped         = false;
    }
    last_sent_ns = clock_ns;
    slow_gaps    = gap_ns > frame_line_ns * 3 / 2 ? slow_gaps + 1 : 0;
    if (losing_ns > 0 && !dropped && slow_gaps == 5 && clock_ns - first_sent_ns > 30 * SECOND_NS) {
        dropped     = true;
        dropped_ns  = clock_ns;
        drop_paused = false;
        drops++;
    }
}

static bool device_forwards(void)
{
    if (dropped && clock_ns < dropped_ns + losing_ns && ++sent_count % 3 == 0) {
        return false;
    }
    if (drain_fps <= 0) {
        return true;
    }
    buffered   = fmax(0, buffered - (double)(line_free_ns - drained_ns) * drain_fps / 1e9);
    drained_ns = line_free_ns;
    if (buffered + 1 > buffer_frames) {
        return false;
    }
    buffered += 1;
    return true;
}

static int device_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    clock_ns += send_ns * (uint64_t)count;
    for (int i = 0; i < count; i++) {
        watch_rate();
        line_free_ns = (line_free_ns > clock_ns ? line_free_ns : clock_ns) + frame_line_ns;
        if (!device_forwards()) {
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy || head - tail == QUEUE) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        in_flight[head++ % QUEUE] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = line_free_ns + PATH_NS};
    }
    return count;
}

static void pause_when_due(void)
{
    if (pause_at_ns > 0 && clock_ns >= pause_at_ns) {
        /* Pauses that fell in the rest between two bursts are over. */
        const uint64_t late_ns = pause_every_ns > 0 ? (clock_ns - pause_at_ns) % pause_every_ns : 0;
        clock_ns += late_ns < PAUSE_NS ? PAUSE_NS - late_ns : 0;
        pause_at_ns = pause_every_ns > 0 ? clock_ns + pause_every_ns : 0;
    }
    if (pause_in_ns > 0 && !paused_in_burst && clock_ns >= first_sent_ns + pause_in_ns) {
        clock_ns += 3 * SECOND_NS / 1000;
        paused_in_burst = true;
    }
    if (dropped && !drop_paused && (pause_drops >> (drops - 1) & 1U) != 0 &&
        pause_after_drop_ns > 0 && clock_ns >= dropped_ns + pause_after_drop_ns) {
        clock_ns += PAUSE_NS;
        drop_paused = true;
    }
}

static int device_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    clock_ns += 5000;
    pause_when_due();
    int n = 0;
    for (; tail != head && n < max_count && in_flight[tail % QUEUE].timestamp <= clock_ns; tail++) {
        pkts[n++] = in_flight[tail % QUEUE];
    }
    return n;
}

static uint64_t device_waiting(worker_ctx_t *wctx)
{
    (void)wctx;
    return line_free_ns > clock_ns ? (line_free_ns - clock_ns) * line_rate_bps / 8 / SECOND_NS : 0;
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
    .tx_waiting        = device_waiting,
};

static rfc2544_ctx_t *start(void)
{
    clock_ns     = SECOND_NS;
    trials       = 0;
    slow_gaps    = 0;
    drops        = 0;
    measuring    = false;
    dropped      = false;
    drop_paused  = false;
    pause_at_ns  = pause_every_ns > 0 ? clock_ns + pause_every_ns : 0;
    line_free_ns = last_sent_ns = first_sent_ns = drained_ns = clock_ns;
    sent_count                                               = 0;
    buffered                                                 = 0;
    rfc2544_ctx_t *ctx                                       = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform                  = &device_ops;
    ctx->line_rate                 = line_rate_bps;
    ctx->config.trial_duration_sec = TRIAL_SEC;
    return ctx;
}

static void stop(rfc2544_ctx_t *ctx)
{
    rfc2544_cleanup(ctx);
    for (; tail != head; tail++) {
        free(in_flight[tail % QUEUE].data);
    }
}

static void undisturbed(void)
{
    line_rate_bps       = LINE_RATE_BPS;
    frame_line_ns       = (FRAME_SIZE + 20) * 8 * SECOND_NS / line_rate_bps;
    send_ns             = 0;
    pause_trials        = 0;
    pause_every_ns      = 0;
    pause_in_ns         = 0;
    standing_ns         = 0;
    drain_fps           = 0;
    buffer_frames       = 0;
    losing_ns           = 0;
    pause_after_drop_ns = 0;
}

static unsigned wrong;
#define EXPECT(name, what)                                        \
    do {                                                          \
        if (!(what)) {                                            \
            fprintf(stderr, "  %s: not true: %s\n", name, #what); \
            wrong++;                                              \
        }                                                         \
    } while (0)

/* Searches: a paused trial that lost nothing runs once more. If the best one was paused
 * both times, the rate is only a lower bound. */
static const struct {
    const char *name;
    unsigned    pauses;
    unsigned    more_trials;
    bool        limited;
} searches[] = {
    {.name = "no pause"},
    {.name = "a pause in one trial", .pauses = 1U << 1, .more_trials = 1},
    {.name = "a pause in its repeat too", .pauses = 3U << 1, .more_trials = 1},
    {.name        = "a pause in the last trial and its repeat",
     .pauses      = 3U << 3,
     .more_trials = 1,
     .limited     = true},
};

static unsigned run_throughput(bool *limited)
{
    rfc2544_ctx_t      *ctx = start();
    throughput_result_t r;
    uint32_t            count = 0;
    if (rfc2544_throughput_test(ctx, FRAME_SIZE, &r, &count) < 0 || count != 1) {
        abort();
    }
    EXPECT("throughput", r.frames_received == r.frames_tested);
    EXPECT("throughput", fabs(r.offered_rate_pct - 93.75) < 0.001);
    *limited = r.generator_limited;
    stop(ctx);
    return trials;
}

static void test_searches(void)
{
    unsigned clean = 0;
    for (size_t i = 0; i < sizeof(searches) / sizeof(searches[0]); i++) {
        bool limited;
        undisturbed();
        pause_trials       = searches[i].pauses;
        const unsigned ran = run_throughput(&limited);
        clean              = i == 0 ? ran : clean;
        EXPECT(searches[i].name, ran == clean + searches[i].more_trials);
        EXPECT(searches[i].name, limited == searches[i].limited);
    }
}

static unsigned run_forwarding(bool *limited)
{
    rfc2544_ctx_t   *ctx = start();
    rfc2889_config_t config;
    rfc2889_default_config(&config);
    config.frame_size         = FRAME_SIZE;
    config.trial_duration_sec = TRIAL_SEC;
    config.warmup_sec         = 0;
    rfc2889_fwd_result_t r;
    if (rfc2889_forwarding_test(ctx, &config, &r) < 0) {
        abort();
    }
    *limited = r.generator_limited;
    stop(ctx);
    return trials;
}

static void test_forwarding(void)
{
    bool limited;
    undisturbed();
    const unsigned clean = run_forwarding(&limited);
    EXPECT("forwarding, no pause", !limited);
    pause_trials       = 1U << 1;
    const unsigned ran = run_forwarding(&limited);
    EXPECT("forwarding, a pause in one trial", ran == clean + 1 && !limited);
    pause_trials = EVERY_TRIAL;
    run_forwarding(&limited);
    EXPECT("forwarding, a pause in every trial", limited);
}

/* The loss sweep says at which loads this computer was short. */
static void test_loss_sweep(void)
{
    undisturbed();
    pause_trials       = 1U << 2;
    rfc2544_ctx_t *ctx = start();
    enum {
        MOST = 20
    };
    frame_loss_point_t points[MOST_LOADS];
    uint32_t           count = 0;
    if (rfc2544_frame_loss_test(ctx, FRAME_SIZE, points, MOST_LOADS, &count) < 0 || count < 4) {
        abort();
    }
    for (uint32_t i = 0; i < count; i++) {
        EXPECT("loss sweep", points[i].sent_short == (i == 2));
        EXPECT("loss sweep", points[i].frames_recv == points[i].frames_sent);
    }
    stop(ctx);
}

/* A delay has no limit, so it says how much of it stood at this computer's own card. */
static void test_latency(void)
{
    const struct {
        const char *name;
        uint64_t    standing_ns;
        unsigned    pauses;
        bool        sent_short;
    } cases[] = {
        {.name = "delay"},
        {.name = "delay, 1.5 ms stand at the card", .standing_ns = 1500000},
        {.name = "delay, a pause", .pauses = 1, .sent_short = true},
    };
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        undisturbed();
        standing_ns           = cases[i].standing_ns;
        pause_trials          = cases[i].pauses;
        rfc2544_ctx_t   *ctx  = start();
        latency_result_t r    = {0};
        const char      *name = cases[i].name;
        if (rfc2544_latency_test(ctx, FRAME_SIZE, 100.0, &r) < 0) {
            abort();
        }
        const double own_ns   = (double)(PATH_NS + frame_line_ns);
        const double added_ns = r.latency.avg_ns - own_ns;
        fprintf(stderr, "%s: mean %.3f ms, %.3f of it too much, up to %.3f this computer's\n", name,
                r.latency.avg_ns / 1e6, added_ns / 1e6, r.host_mean_ns / 1e6);
        /* It covers what was added, and claims no more than half a millisecond too much. */
        EXPECT(name, r.host_mean_ns >= added_ns);
        EXPECT(name, r.host_mean_ns <= added_ns + 5e5);
        EXPECT(name, r.host_max_ns >= r.latency.max_ns - own_ns);
        EXPECT(name, r.sent_short == cases[i].sent_short);
        EXPECT(name, cases[i].sent_short ? r.sent_rate_pct < 99.5 : r.sent_rate_pct > 99.97);
        stop(ctx);
    }
}

/* A pause while the device recovers hides when it did. One after it does not. */
static void test_recovery(void)
{
    const struct {
        const char *name;
        uint32_t    trials;
        unsigned    pauses, ran;
        uint64_t    pause_after_ns;
        bool        paused;
    } cases[] = {
        {.name = "recovery", .trials = 1, .ran = 1},
        {.name           = "recovery, a pause in the second of three",
         .trials         = 3,
         .pauses         = 2,
         .ran            = 4,
         .pause_after_ns = 20000000},
        {.name           = "recovery, a pause in its repeat too",
         .trials         = 3,
         .pauses         = 6,
         .ran            = 3,
         .pause_after_ns = 20000000,
         .paused         = true},
        {.name           = "recovery, a pause after it",
         .trials         = 1,
         .pauses         = 1,
         .ran            = 1,
         .pause_after_ns = 200000000},
    };
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        undisturbed();
        drain_fps              = 4000;
        buffer_frames          = 50;
        losing_ns              = 50000000;
        pause_after_drop_ns    = cases[i].pause_after_ns;
        pause_drops            = cases[i].pauses;
        rfc2544_ctx_t    *ctx  = start();
        const char       *name = cases[i].name;
        recovery_result_t r;
        if (rfc2544_system_recovery_test(ctx, FRAME_SIZE, cases[i].trials, &r) < 0) {
            abort();
        }
        fprintf(stderr, "%s: %.2f ms, good to %.2f\n", name, r.recovery_time_ms, r.resolution_ms);
        EXPECT(name, drops == cases[i].ran && !r.generator_limited);
        EXPECT(name, r.paused == cases[i].paused);
        /* A trial that was run again leaves nothing behind. */
        EXPECT(name, cases[i].pauses != 2 || (r.trials == 3 && r.resolution_ms < 1));
        EXPECT(name, r.paused ? r.recovery_time_ms == 0 && r.recovery_max_ms == 0
                              : fabs(r.recovery_time_ms - 51) < 3);
        stop(ctx);
    }
}

/* What stood at the card counts towards how exactly an outage is timed. */
static void test_outage_wait(void)
{
    undisturbed();
    standing_ns              = 1500000;
    rfc2544_ctx_t      *ctx  = start();
    const stream_plan_t plan = {.first_rate_pct = 100, .first_sec = 1};
    stream_outcome_t    seen;
    line_free_ns = clock_ns + standing_ns;
    if (run_outage_stream(ctx, FRAME_SIZE, &plan, &seen) < 0) {
        abort();
    }
    EXPECT("outage", seen.card_wait_ns > 1.4e6 && seen.card_wait_ns < 1.8e6);
    stop(ctx);
}

/* The device returns a burst of 1200 frames, which take 0.26 s, and nothing longer. Where
 * pauses leave no room for such a burst, the figure is a lower bound: never above 1200. */
static void test_back_to_back(void)
{
    static const struct {
        uint64_t every_ns;
        bool     bound;
        double   least;
    } cases[] = {
        {.every_ns = 0, .least = 1185},
        {.every_ns = SECOND_NS / 2, .least = 1185},
        {.every_ns = SECOND_NS / 5, .bound = true, .least = 600},
        {.every_ns = SECOND_NS / 10, .bound = true, .least = 300},
        {.every_ns = SECOND_NS / 20, .bound = true, .least = 150},
    };
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        undisturbed();
        pause_every_ns     = cases[i].every_ns;
        drain_fps          = 1e9 / (double)frame_line_ns / 2;
        buffer_frames      = 600;
        rfc2544_ctx_t *ctx = start();
        burst_result_t r;
        if (rfc2544_back_to_back_test(ctx, FRAME_SIZE, 3, &r) < 0) {
            abort();
        }
        char name[64];
        snprintf(name, sizeof(name), "burst, a pause every %.3f s",
                 (double)cases[i].every_ns / 1e9);
        fprintf(stderr, "%s: %s%.0f frames, %llu to %llu, %u sent again, %.0f s\n", name,
                r.lower_bound ? "at least " : "", r.mean_burst, (unsigned long long)r.min_burst,
                (unsigned long long)r.max_burst, r.bursts_resent,
                (double)(clock_ns - SECOND_NS) / 1e9);
        EXPECT(name, !r.generator_limited && r.trials == 3);
        EXPECT(name, r.lower_bound == cases[i].bound);
        EXPECT(name, r.mean_burst >= cases[i].least && r.max_burst <= 1200);
        stop(ctx);
    }
}

/* No burst above 1205 frames goes out unbroken. One that loses frames in spite of the pause
 * is too long, so the figure of a device that takes 1203 is its own and no bound. */
static void test_pause_at_the_limit(void)
{
    undisturbed();
    pause_in_ns        = 1205 * frame_line_ns;
    drain_fps          = 1e9 / (double)frame_line_ns * 0.3;
    buffer_frames      = 842;
    rfc2544_ctx_t *ctx = start();
    burst_result_t r;
    if (rfc2544_back_to_back_test(ctx, FRAME_SIZE, 2, &r) < 0) {
        abort();
    }
    fprintf(stderr, "burst, a pause at its 1205th frame: %.0f frames, %u sent again\n",
            r.mean_burst, r.bursts_resent);
    EXPECT("pause at the limit", !r.lower_bound && !r.generator_limited && r.bursts_resent > 0);
    EXPECT("pause at the limit", r.min_burst > 1190 && r.max_burst <= 1203);
    stop(ctx);
}

/* A computer that needs 2 % or 50 % longer for a frame than a 1 Gb/s line does never sends
 * back to back. A short burst of it fits in the gap that counts as none, and the device,
 * which returns 20 frames, would look better than it is. */
static void test_slow_computer(void)
{
    static const double slower[] = {1.02, 1.5};
    for (size_t i = 0; i < sizeof(slower) / sizeof(slower[0]); i++) {
        undisturbed();
        line_rate_bps      = 1000000000ULL;
        frame_line_ns      = (FRAME_SIZE + 20) * 8 * SECOND_NS / line_rate_bps;
        send_ns            = (uint64_t)(slower[i] * (double)frame_line_ns);
        drain_fps          = 1e9 / (double)frame_line_ns / 2;
        buffer_frames      = 10;
        rfc2544_ctx_t *ctx = start();
        burst_result_t r;
        if (rfc2544_back_to_back_test(ctx, FRAME_SIZE, 3, &r) < 0) {
            abort();
        }
        fprintf(stderr, "burst, %.0f %% too slow: %.0f frames, at %.1f %% of line rate%s\n",
                100 * (slower[i] - 1), r.mean_burst, r.line_share_pct,
                r.generator_limited ? ", not found" : "");
        EXPECT("slow computer", r.generator_limited && r.trials == 0 && r.mean_burst == 0);
        EXPECT("slow computer", r.line_share_pct > 50 && r.line_share_pct < 100 / slower[i]);
        stop(ctx);
    }
}

/* One pause is short beside the burst, and still long enough for the device to return a
 * burst that is too long for it. */
static void test_one_pause_in_a_burst(void)
{
    for (int paused = 0; paused < 2; paused++) {
        undisturbed();
        drain_fps          = 1e9 / (double)frame_line_ns / 2;
        buffer_frames      = 600;
        rfc2544_ctx_t *ctx = start();
        pause_at_ns        = paused ? clock_ns + SECOND_NS / 10 : 0;
        burst_outcome_t out;
        if (run_burst(ctx, FRAME_SIZE, 1220, &out) < 0) {
            abort();
        }
        EXPECT("one burst", out.frames_sent == 1220);
        EXPECT("one burst", (out.frames_returned == out.frames_sent) == (paused == 1));
        EXPECT("one burst", out.spaced_out == (paused == 1));
        stop(ctx);
    }
}

int main(void)
{
    test_searches();
    test_forwarding();
    test_loss_sweep();
    test_latency();
    test_recovery();
    test_outage_wait();
    test_one_pause_in_a_burst();
    test_back_to_back();
    test_pause_at_the_limit();
    test_slow_computer();
    if (wrong > 0) {
        fprintf(stderr, "FAIL: %u checks\n", wrong);
        return 1;
    }
    fprintf(stderr, "PASS: test_pause_marks\n");
    return 0;
}
