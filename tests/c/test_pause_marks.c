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
static unsigned pause_trials;    /* A bit for each trial that has a pause */
static uint64_t pause_every_ns;  /* Or one again and again; 0 for none */
static uint64_t pause_in_ns;     /* Or one so long into each burst; 0 for none */
static uint64_t pause_ns;        /* How long each of them is */
static bool     card_silent;     /* Whether the card never says what it holds */
static unsigned ring_frames;     /* What the card has room for; 0 for no limit */
static uint64_t standing_ns;     /* What waits at the card when a trial starts */
static uint64_t send_ns;         /* What this computer needs to send a frame */
static double   drain_fps;       /* What the device forwards; 0 for all of it */
static double   buffer_frames;
static unsigned lost_behind_pct; /* What gets lost at random behind the device */
static unsigned lost_first_pct;  /* And of the first bursts alone */
static unsigned odd_bursts;      /* How many those are */
static unsigned pause_from;      /* The first trial that pauses again and again */
static uint32_t dice;
static bool     drops_own; /* Whether this computer drops frames of a long burst it receives */
static uint64_t own_drops;
static uint64_t losing_ns; /* How long it goes on losing once the rate has dropped */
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

/* Each burst as the line saw it, for the figure by hand. */
#define MOST_BURSTS 256
#define MOST_FRAMES 9500
static struct {
    unsigned sent, lost;
    uint64_t idle_ns[MOST_FRAMES]; /* How long the line was free before each frame */
} bursts[MOST_BURSTS];
static unsigned burst_count;

static void note_frame(uint64_t idle_ns, bool lost)
{
    const unsigned b = burst_count - 1;
    const unsigned n = bursts[b].sent++;
    bursts[b].lost += lost;
    if (n < MOST_FRAMES) {
        bursts[b].idle_ns[n] = n > 0 ? idle_ns : 0;
    }
}

/* What docs/TEST_METHODS.md says, from what the line saw: of the bursts that came back whole,
 * the longest part, less pause x f / (1 - f) for each pause in it and what the clocks leave
 * in doubt. */
static bool lost_twice(unsigned length)
{
    unsigned times = 0;
    for (unsigned b = 0; b < burst_count; b++) {
        times += bursts[b].sent == length && bursts[b].lost > 0;
    }
    return times > 1;
}

static double burst_by_hand(void)
{
    double   f       = 0.999;
    unsigned longest = 0;
    for (unsigned b = 0; b < burst_count; b++) {
        if (bursts[b].lost > 0 && bursts[b].sent >= longest && lost_twice(bursts[b].sent)) {
            const double back =
                fmin(0.9999, (double)(bursts[b].sent - bursts[b].lost + 1) / bursts[b].sent);
            f       = bursts[b].sent > longest ? back : fmax(f, back);
            longest = bursts[b].sent;
        }
    }
    /* The clocks: 0.02 % of the time is no pause, or with a limit one more. */
    const double clocks = 0.0002 * fmin(f / (1 - f), 999) * (longest > 0 ? -1 : 1);
    double       figure = 0;
    for (unsigned b = 0; b < burst_count; b++) {
        double   left  = 0;
        double   least = 0;
        unsigned from  = 0;
        for (unsigned n = 0; bursts[b].lost == 0 && n < bursts[b].sent; n++) {
            const double pause = (double)bursts[b].idle_ns[n] / (double)frame_line_ns;
            left += pause * (clocks - f / (1 - f));
            if (left < least) {
                least = left;
                from  = n;
            }
            left += 1 + clocks;
            figure = fmax(figure, fmin(n + 1 - from, left - least));
        }
    }
    return figure;
}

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
    const uint64_t dropped_here = own_drops;
    own_drops                   = 0;
    return dropped_here;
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
        if (burst_count < MOST_BURSTS) {
            memset(&bursts[burst_count++], 0, sizeof(bursts[0]));
        }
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
    dice = dice * 1664525U + 1013904223U;
    return (dice >> 16) % 100 >=
           (trials <= odd_bursts ? fmax(lost_first_pct, lost_behind_pct) : lost_behind_pct);
}

static int device_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    clock_ns += send_ns * (uint64_t)count;
    for (int i = 0; i < count; i++) {
        if (ring_frames > 0 && line_free_ns > clock_ns + ring_frames * frame_line_ns) {
            return i;
        }
        watch_rate();
        const uint64_t idle_ns = clock_ns > line_free_ns ? clock_ns - line_free_ns : 0;
        line_free_ns += idle_ns + frame_line_ns;
        const bool forwarded = device_forwards();
        note_frame(idle_ns, !forwarded);
        if (!forwarded) {
            continue;
        }
        if (drops_own && clock_ns - first_sent_ns > SECOND_NS && head % 10 == 0) {
            own_drops++;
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
    if (pause_at_ns > 0 && clock_ns >= pause_at_ns && trials >= pause_from) {
        /* Pauses that fell in the rest between two bursts are over. */
        const uint64_t late_ns = pause_every_ns > 0 ? (clock_ns - pause_at_ns) % pause_every_ns : 0;
        clock_ns += late_ns < pause_ns ? pause_ns - late_ns : 0;
        pause_at_ns = pause_every_ns > 0 ? clock_ns + pause_every_ns : 0;
    }
    if (pause_in_ns > 0 && !paused_in_burst && clock_ns >= first_sent_ns + pause_in_ns) {
        clock_ns += pause_ns;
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
    return line_free_ns > clock_ns && !card_silent
               ? (line_free_ns - clock_ns) * line_rate_bps / 8 / SECOND_NS
               : 0;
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
    burst_count  = 1;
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
    memset(&bursts[0], 0, sizeof(bursts[0]));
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
    pause_ns            = PAUSE_NS;
    lost_behind_pct     = 0;
    lost_first_pct      = 0;
    odd_bursts          = 1;
    pause_from          = 0;
    drops_own           = false;
    card_silent         = false;
    ring_frames         = 0;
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

/* A device that forwards this share of line rate, returns a burst of so many frames and
 * loses part of any longer one. */
static void device_takes(double frames, double forward_share)
{
    drain_fps     = forward_share * 1e9 / (double)frame_line_ns;
    buffer_frames = frames * (1 - forward_share) + forward_share;
}

static burst_result_t back_to_back(const char *name)
{
    rfc2544_ctx_t *ctx = start();
    burst_result_t r;
    if (rfc2544_back_to_back_test(ctx, FRAME_SIZE, 3, &r) < 0) {
        abort();
    }
    fprintf(stderr,
            "%s: %s%.0f frames, %llu to %llu, by hand %.0f, %u sent again, %.0f s, early loss "
            "%llu%s\n",
            name,
            r.generator_limited ? "not found, "
            : r.lower_bound     ? "at least "
                                : "",
            r.mean_burst, (unsigned long long)r.min_burst, (unsigned long long)r.max_burst,
            burst_by_hand(), r.bursts_resent, (double)(clock_ns - SECOND_NS) / 1e9,
            (unsigned long long)r.early_loss, r.near_line_rate ? ", hidden by the clocks" : "");
    stop(ctx);
    return r;
}

/* This computer pauses in different ways, and every device returns a burst of 1200 frames
 * and nothing longer. The figure is never above that. The nearer a device comes to line
 * rate, the more a pause helps it, and the less a burst with pauses proves. */
static void test_back_to_back(void)
{
    static const double shares[] = {0.5, 0.9, 0.958};
    static const struct {
        uint64_t every_ns;
        uint64_t length_ns;
        double   least[3]; /* For each device */
    } pauses[] = {
        {.least = {1180, 1180, 1180}},
        /* 0.02 % x 0.958 / 0.042 = 0.5 % of 1200 is taken off for the clocks: 1179. */
        {SECOND_NS / 2, PAUSE_NS, {1180, 1180, 1170}},
        {SECOND_NS / 5, PAUSE_NS, {1140, 920, 910}},
        {SECOND_NS / 10, PAUSE_NS, {1070, 440, 440}},
        {SECOND_NS / 20, PAUSE_NS, {590, 210, 210}},
        {SECOND_NS / 20, SECOND_NS / 2000, {1100, 900, 600}},
        {SECOND_NS / 44, SECOND_NS / 2200, {1100, 900, 500}},
    };
    for (size_t i = 0; i < sizeof(pauses) / sizeof(pauses[0]); i++) {
        for (size_t j = 0; j < sizeof(shares) / sizeof(shares[0]); j++) {
            undisturbed();
            device_takes(1200, shares[j]);
            pause_every_ns = pauses[i].every_ns;
            pause_ns       = pauses[i].length_ns;
            char name[96];
            snprintf(name, sizeof(name), "burst, device at %.1f %%, %.2f ms pause every %.0f ms",
                     100 * shares[j], (double)pause_ns / 1e6, (double)pause_every_ns / 1e6);
            const burst_result_t r = back_to_back(name);
            EXPECT(name, !r.generator_limited && r.trials == 3 && r.early_loss == 0);
            EXPECT(name, r.trials_without == 0);
            EXPECT(name, r.mean_burst >= pauses[i].least[j] && r.max_burst <= 1200);
            EXPECT(name, r.lower_bound || r.min_burst >= 1160);
            /* What the clock leaves in doubt is taken off, never added. */
            const double by_hand = burst_by_hand();
            EXPECT(name,
                   (double)r.max_burst <= by_hand && (double)r.max_burst >= 0.99 * by_hand - 10);
        }
    }
}

/* Frames lost behind the device's buffers make it look slower than it is, so a pause seems
 * to help it less. They also spoil the bursts that only a pause let through. */
static void test_back_to_back_with_other_loss(void)
{
    static const double takes[] = {60, 200, 1200};
    for (unsigned pct = 1; pct <= 5; pct += 4) {
        for (size_t i = 0; i < 2 * sizeof(takes) / sizeof(takes[0]); i++) {
            const double frames = takes[i / 2];
            undisturbed();
            device_takes(frames, 0.958);
            lost_behind_pct = pct;
            pause_every_ns  = i % 2 == 0 ? SECOND_NS / 44 : SECOND_NS / 10;
            pause_ns        = i % 2 == 0 ? SECOND_NS / 4400 : SECOND_NS / 1000;
            char name[96];
            snprintf(name, sizeof(name), "burst, %u %% lost elsewhere, device takes %.0f", pct,
                     frames);
            const burst_result_t r = back_to_back(name);
            EXPECT(name, (double)r.max_burst <= frames);
            EXPECT(name, r.early_loss > 0 && r.early_loss < r.max_burst / 2);
        }
    }
}

/* A switch that is still learning where to send, or a link that drops out, can lose any part
 * of the first burst. That makes the device look slow, and a pause cheap, for that burst
 * alone. */
static void test_back_to_back_with_an_odd_first_burst(void)
{
    static const double   shares[] = {0.5, 0.9, 0.958};
    static const unsigned lost[]   = {20, 60, 100};
    for (size_t i = 0; i < sizeof(shares) / sizeof(shares[0]); i++) {
        for (size_t j = 0; j < sizeof(lost) / sizeof(lost[0]); j++) {
            undisturbed();
            device_takes(1200, shares[i]);
            lost_first_pct = lost[j];
            pause_every_ns = SECOND_NS / 20;
            pause_ns       = SECOND_NS / 2000;
            char name[96];
            snprintf(name, sizeof(name), "burst, device at %.1f %%, %u %% of the first lost",
                     100 * shares[i], lost[j]);
            const burst_result_t r       = back_to_back(name);
            const double         by_hand = burst_by_hand();
            EXPECT(name, r.trials == 3 && r.min_burst > 0 && r.max_burst <= 1200);
            EXPECT(name,
                   (double)r.max_burst <= by_hand && (double)r.max_burst >= 0.99 * by_hand - 10);
        }
    }
    /* A cable that lost frames of the first burst returns the second one whole. */
    undisturbed();
    device_takes(1e6, 0.5);
    lost_first_pct   = 60;
    burst_result_t r = back_to_back("burst, cable, 60 % of the first lost");
    EXPECT("an odd first burst on a cable", !r.lower_bound && r.min_burst == r.longest_tried);
    EXPECT("an odd first burst on a cable", r.early_loss > 0);

    /* With pauses, f stays what it is without a loss, however little of the first came back. */
    pause_every_ns = SECOND_NS / 20;
    pause_ns       = SECOND_NS / 2000;
    r              = back_to_back("burst, cable with pauses, 60 % of the first lost");
    EXPECT("an odd first burst on a cable", r.lower_bound && r.max_burst <= burst_by_hand());
    EXPECT("an odd first burst on a cable", (double)r.max_burst >= 0.99 * burst_by_hand() - 10);
}

/* The method page says how far two such bursts in a row can take the figure up. */
static void test_back_to_back_with_two_odd_bursts(void)
{
    static const double shares[] = {0.5, 0.9, 0.958};
    for (size_t i = 0; i < sizeof(shares) / sizeof(shares[0]); i++) {
        undisturbed();
        device_takes(1200, shares[i]);
        lost_first_pct = 100;
        odd_bursts     = 2;
        pause_every_ns = SECOND_NS / 20;
        pause_ns       = SECOND_NS / 2000;
        char name[96];
        snprintf(name, sizeof(name), "burst, device at %.1f %%, the first two lost",
                 100 * shares[i]);
        const burst_result_t r = back_to_back(name);
        EXPECT(name, r.early_loss > 0 && r.min_burst <= 1200);
        EXPECT(name, r.max_burst <= 1200 * 113 / 100 && r.mean_burst <= 1200 * 1.01);
    }
}

/* This computer gets busy after the first trial, and the second one proves next to nothing.
 * The figure is that of the first alone, and the result says so. */
static void test_back_to_back_ends_early(void)
{
    undisturbed();
    device_takes(1200, 0.958);
    lost_first_pct         = 60;
    pause_from             = 15;
    pause_every_ns         = SECOND_NS / 1000;
    pause_ns               = SECOND_NS / 1000;
    const burst_result_t r = back_to_back("burst, busy after the first trial");
    EXPECT("busy later", !r.generator_limited && r.lower_bound && r.max_burst <= 1200);
    EXPECT("busy later", r.trials == 1 && r.trials_without == 2 && r.early_loss > 0);
}

/* Two clocks may differ by 0.01 %, so that a device falls behind very slowly. A pause then
 * hides that its buffers do fill, and the test takes it for a device with no limit. */
static void test_back_to_back_near_line_rate(void)
{
    for (int paused = 0; paused < 2; paused++) {
        undisturbed();
        device_takes(4700, 0.9999);
        pause_in_ns               = paused ? SECOND_NS : 0;
        pause_ns                  = SECOND_NS / 5000;
        const char          *name = paused ? "burst, device at 99.99 %, one pause of 0.2 ms"
                                           : "burst, device at 99.99 %, no pause";
        const burst_result_t r    = back_to_back(name);
        /* 0.02 % x 999 = 20 % is taken off for the clocks, which leaves 3760 of 4700. */
        EXPECT(name,
               r.lower_bound && r.max_burst <= 4700 && r.max_burst > 3500 && r.early_loss == 0);
    }
}

/* The line runs by the card's clock, and Ethernet lets it differ from this computer's. A
 * plain cable gets its figure all the same, and no device a better one than it has. */
static void test_back_to_back_by_another_clock(void)
{
    static const int    ppm[]    = {-200, -100, 0, 100, 200};
    static const double shares[] = {1, 0.5, 0.958, 0.999};
    static const struct {
        const char *name;
        bool        silent;
        unsigned    ring;
    } cards[]                         = {{.name = "card tells"},
                                         {.name = "ring of 1", .ring = 1},
                                         {.name = "card silent", .silent = true}};
    static const uint64_t pauses[][2] = {
        {0, 0}, {SECOND_NS / 5, PAUSE_NS}, {SECOND_NS / 20, SECOND_NS / 2000}};
    for (size_t c = 0; c < sizeof(cards) / sizeof(cards[0]); c++) {
        for (size_t s = 0; s < sizeof(shares) / sizeof(shares[0]); s++) {
            for (size_t p = 0; p < sizeof(pauses) / sizeof(pauses[0]); p++) {
                for (size_t i = 0; i < sizeof(ppm) / sizeof(ppm[0]); i++) {
                    undisturbed();
                    frame_line_ns += (uint64_t)((int64_t)frame_line_ns * ppm[i] / 1000000);
                    if (shares[s] < 1) {
                        device_takes(1200, shares[s]);
                    }
                    card_silent    = cards[c].silent;
                    ring_frames    = cards[c].ring;
                    pause_every_ns = pauses[p][0];
                    pause_ns       = pauses[p][1];
                    char name[128];
                    snprintf(name, sizeof(name),
                             "clock %+d ppm, %s, device %.1f %%, %.1f ms pauses", ppm[i],
                             cards[c].name, 100 * shares[s], (double)pause_ns / 1e6);
                    const burst_result_t r = back_to_back(name);
                    if (shares[s] < 1) {
                        EXPECT(name, !r.generator_limited && r.max_burst <= 1200);
                        const bool hidden = shares[s] > 0.99 && p == 0;
                        EXPECT(name, r.near_line_rate == hidden);
                        EXPECT(name, !hidden || (r.lower_bound && r.bursts_resent == 0));
                        EXPECT(name, r.lower_bound || p == 0 || shares[s] < 0.99);
                    } else if (p == 0) {
                        EXPECT(name, !r.lower_bound && r.min_burst == r.longest_tried);
                        EXPECT(name, r.bursts_resent == 0);
                    } else {
                        /* Behind a pause, a cable looks like a device just below line rate. */
                        EXPECT(name, r.lower_bound && !r.near_line_rate);
                        EXPECT(name, r.max_burst < r.longest_tried);
                    }
                }
            }
        }
    }
}

/* The method page names the share of line rate above which there is no figure, about 99 %,
 * and about 98 % with a card that says nothing. */
static void test_back_to_back_has_a_highest_rate(void)
{
    static const double shares[] = {0.975, 0.985, 0.992, 0.995, 0.999};
    for (int silent = 0; silent < 2; silent++) {
        for (size_t s = 0; s < sizeof(shares) / sizeof(shares[0]); s++) {
            undisturbed();
            device_takes(1200, shares[s]);
            card_silent = silent;
            char name[96];
            snprintf(name, sizeof(name), "highest rate, %s, device %.2f %%",
                     silent ? "card silent" : "card tells", 100 * shares[s]);
            const burst_result_t r = back_to_back(name);
            EXPECT(name, r.near_line_rate == (shares[s] > (silent ? 0.98 : 0.99)));
            EXPECT(name, r.lower_bound == r.near_line_rate && !r.generator_limited);
            EXPECT(name, r.bursts_resent == 0 && r.max_burst <= 1200 && r.min_burst > 0);
        }
    }
}

/* A burst goes out up to 0.02 % slower than this computer's clock says the line is, and that
 * clock may be 0.02 % slow. If the longest burst comes back whole, the limit at the line's
 * own rate can lie below it by the share that the method page names, and by no more. */
static void test_back_to_back_limit_near_the_longest(void)
{
    static const double shares[]  = {0.99, 0.995, 0.999, 0.9995};
    static const double lengths[] = {0.1, 0.3, 0.55, 0.65, 0.85, 0.93, 0.97, 0.99};
    unsigned            missed    = 0;
    for (size_t s = 0; s < sizeof(shares) / sizeof(shares[0]); s++) {
        for (size_t l = 0; l < sizeof(lengths) / sizeof(lengths[0]); l++) {
            undisturbed();
            frame_line_ns -= frame_line_ns / 5000;
            card_silent        = true;
            const double takes = lengths[l] * 2e9 / (double)frame_line_ns;
            device_takes(takes, shares[s]);
            char name[96];
            snprintf(name, sizeof(name), "near the longest, device at %.2f %% takes %.0f",
                     100 * shares[s], takes);
            const burst_result_t r    = back_to_back(name);
            const double         less = 0.0004 / (1 - shares[s]);
            const bool           all  = r.min_burst == r.longest_tried;
            missed += all;
            EXPECT(name, r.generator_limited ? r.near_line_rate : r.min_burst > 0);
            EXPECT(name, (double)r.max_burst * (1 - (all ? less : 0)) <= takes + 1);
        }
    }
    EXPECT("near the longest", missed > 0);
}

/* What this computer drops of the longest bursts says nothing about how fast the device
 * forwards. */
static void test_back_to_back_with_own_drops(void)
{
    undisturbed();
    device_takes(1200, 0.958);
    drops_own              = true;
    pause_every_ns         = SECOND_NS / 20;
    pause_ns               = SECOND_NS / 2000;
    const burst_result_t r = back_to_back("burst, own drops in the longest");
    EXPECT("own drops", r.host_drops > 0 && r.max_burst <= 1200 && r.early_loss == 0);
}

/* No burst above 1205 frames goes out unbroken. One that loses frames in spite of the pause
 * is too long, so the figure of a device that takes 1203 is its own and no bound. */
static void test_pause_at_the_limit(void)
{
    undisturbed();
    pause_in_ns            = 1205 * frame_line_ns;
    pause_ns               = 3 * SECOND_NS / 1000;
    drain_fps              = 1e9 / (double)frame_line_ns * 0.3;
    buffer_frames          = 842;
    const burst_result_t r = back_to_back("burst, a pause at its 1205th frame");
    EXPECT("pause at the limit", !r.lower_bound && !r.generator_limited);
    EXPECT("pause at the limit", r.min_burst > 1180 && r.max_burst <= 1203);
}

/* A computer that needs longer for a frame than a 1 Gb/s line does never sends back to
 * back, and the device, which returns 20 frames, looks better than it is. */
static void test_slow_computer(void)
{
    static const double slower[] = {1.02, 1.5};
    for (size_t i = 0; i < sizeof(slower) / sizeof(slower[0]); i++) {
        undisturbed();
        line_rate_bps = 1000000000ULL;
        frame_line_ns = (FRAME_SIZE + 20) * 8 * SECOND_NS / line_rate_bps;
        send_ns       = (uint64_t)(slower[i] * (double)frame_line_ns);
        device_takes(20, 0.5);
        char name[64];
        snprintf(name, sizeof(name), "burst, %.0f %% too slow", 100 * (slower[i] - 1));
        const burst_result_t r = back_to_back(name);
        EXPECT(name, r.generator_limited && r.trials == 0 && r.mean_burst == 0);
        EXPECT(name, r.trials_without == 3);
        EXPECT(name, r.line_share_pct > 50 && r.line_share_pct < 100 / slower[i]);
    }
}

/* One pause is short beside the burst, and still long enough for the device to return a
 * burst that is too long for it. */
static void test_one_pause_in_a_burst(void)
{
    for (int paused = 0; paused < 2; paused++) {
        undisturbed();
        device_takes(1200, 0.5);
        rfc2544_ctx_t *ctx = start();
        pause_at_ns        = paused ? clock_ns + SECOND_NS / 10 : 0;
        burst_outcome_t out;
        if (run_burst(ctx, FRAME_SIZE, 1220, (burst_cost_t){.of_pause = 1}, &out) < 0) {
            abort();
        }
        EXPECT("one burst", out.frames_sent == 1220);
        EXPECT("one burst", (out.frames_returned == out.frames_sent) == (paused == 1));
        EXPECT("one burst", paused == 0 || (out.proven > 1100 && out.proven <= 1200));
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
    test_back_to_back_with_other_loss();
    test_back_to_back_with_an_odd_first_burst();
    test_back_to_back_with_two_odd_bursts();
    test_back_to_back_ends_early();
    test_back_to_back_near_line_rate();
    test_back_to_back_with_own_drops();
    test_back_to_back_by_another_clock();
    test_back_to_back_has_a_highest_rate();
    test_back_to_back_limit_near_the_longest();
    test_pause_at_the_limit();
    test_slow_computer();
    if (wrong > 0) {
        fprintf(stderr, "FAIL: %u checks\n", wrong);
        return 1;
    }
    fprintf(stderr, "PASS: test_pause_marks\n");
    return 0;
}
