/*
 * test_pacing_queue.c - on a full line no queue is left standing at the card (stem#2726)
 *
 * A stall made up faster than the line can carry, or a clock that runs faster than the
 * card's, puts frames into the card's queue. At full load they stay there, and every later
 * frame is late by as much. Stem's own pacer sends here into a card with an exact speed,
 * which tells what it has sent at once or late and in batches.
 */

#include <inttypes.h>
#include <math.h>
#include <stdbool.h>
#include <stddef.h>

#include "fake_clock.h"
#include "rfc2544_internal.h"
#include "test_framework.h"

typedef struct pacing_ctx pacing_ctx_t;

pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct);
bool          pacing_due(const pacing_ctx_t *ctx);
void          pacing_share_line(pacing_ctx_t *ctx, double others_pct);
bool          pacing_look_due(const pacing_ctx_t *ctx);
void          pacing_note_waiting(pacing_ctx_t *ctx, uint64_t wire_bytes);
void          pacing_note_sent(pacing_ctx_t *ctx, uint32_t frames, uint64_t wire_bytes);
uint32_t      pacing_wait(pacing_ctx_t *ctx, uint32_t max, uint64_t *now_ns);
uint64_t      pacing_frames_given_up(const pacing_ctx_t *ctx);
double        pacing_rate_pct(const pacing_ctx_t *ctx);
void          pacing_destroy(pacing_ctx_t *ctx);

#define LINE_BPS   100000000ULL
#define FRAME_SIZE 1518U
#define FRAME_NS   frame_ns(FRAME_SIZE)
#define MS         1000000ULL
#define DEPTH      65536U

typedef struct {
    double   load_pct[2];   /* The second is 0 for one stream */
    uint32_t frame_size;    /* 0 for FRAME_SIZE */
    uint32_t seconds;
    uint64_t stalls_ms[8];  /* One every 2 s, from the first second on */
    double   slow_ppm;      /* How much slower than its nominal speed the card sends */
    uint32_t batch;         /* The card tells of this many at once, */
    uint64_t batch_ns;      /* or of what it has after this long */
    bool     never_waiting; /* The driver calls every frame sent as soon as it has it */
    uint64_t quiet_ns;      /* It shows no frame waiting until then */
} card_case_t;

typedef struct {
    uint64_t sent[2];
    uint64_t given_up[2];
    uint64_t looks;    /* How often the card was asked, */
    uint64_t batches;  /* and how often frames were sent */
    double   rate_pct; /* What the first stream says it offered */
    double   most_wait_ns;
    double   mean_wait_ns;
    double   last_wait_ns; /* The longest in the last second */
} outcome_t;

static double frame_ns(uint32_t size)
{
    return (size + 20.0) * 8.0 * 1e9 / (double)LINE_BPS;
}

static uint32_t size_of(const card_case_t *c)
{
    return c->frame_size > 0 ? c->frame_size : FRAME_SIZE;
}

/* When each frame that the card has not told of leaves it */
static double   leaves[DEPTH];
static uint64_t head, tail;
static uint64_t told_ns;

static uint64_t card_waiting(const card_case_t *c)
{
    uint64_t gone = tail;
    while (gone < head && leaves[gone % DEPTH] <= (double)clock_ns) {
        gone++;
    }
    if (gone > tail && (gone - tail >= c->batch || clock_ns - told_ns >= c->batch_ns)) {
        tail    = gone;
        told_ns = clock_ns;
    }
    return c->never_waiting || clock_ns < SECOND_NS + c->quiet_ns
               ? 0
               : (head - tail) * (size_of(c) + 20U);
}

static outcome_t run(const card_case_t *c)
{
    clock_ns = SECOND_NS;
    head = tail                = 0;
    told_ns                    = clock_ns;
    const uint64_t start       = clock_ns;
    const uint64_t end         = start + c->seconds * SECOND_NS;
    const double   card_ns     = frame_ns(size_of(c)) * (1.0 + c->slow_ppm / 1e6);
    const int      streams     = c->load_pct[1] > 0 ? 2 : 1;
    pacing_ctx_t  *pacers[2]   = {0};
    outcome_t      out         = {0};
    double         free_at     = (double)start;
    double         sum_wait_ns = 0;
    uint64_t       waits       = 0;
    size_t         stall       = 0;
    for (int s = 0; s < streams; s++) {
        pacers[s] = pacing_create(LINE_BPS, size_of(c), c->load_pct[s]);
        pacing_share_line(pacers[s], c->load_pct[1 - s]);
    }
    while (clock_ns < end) {
        if (stall < 8 && c->stalls_ms[stall] > 0 &&
            clock_ns >= start + (2 * stall + 1) * SECOND_NS) {
            clock_ns += c->stalls_ms[stall++] * MS;
        }
        for (int s = 0; s < streams; s++) {
            if (streams > 1 && !pacing_due(pacers[s])) {
                continue;
            }
            uint64_t now;
            if (pacing_look_due(pacers[s])) {
                pacing_note_waiting(pacers[s], card_waiting(c));
                out.looks++;
            }
            const uint32_t claimed = pacing_wait(pacers[s], TX_BURST_MAX, &now);
            for (uint32_t i = 0; i < claimed; i++) {
                free_at                = fmax(free_at, (double)now) + card_ns;
                leaves[head++ % DEPTH] = free_at;
                const double wait_ns   = free_at - card_ns - (double)now;
                sum_wait_ns += wait_ns;
                waits++;
                out.most_wait_ns = fmax(out.most_wait_ns, wait_ns);
                if (now + SECOND_NS > end) {
                    out.last_wait_ns = fmax(out.last_wait_ns, wait_ns);
                }
            }
            pacing_note_sent(pacers[s], claimed, card_waiting(c));
            out.sent[s] += claimed;
            out.batches++;
        }
    }
    for (int s = 0; s < streams; s++) {
        out.given_up[s] = pacing_frames_given_up(pacers[s]);
        out.rate_pct    = s == 0 ? pacing_rate_pct(pacers[s]) : out.rate_pct;
        pacing_destroy(pacers[s]);
    }
    out.mean_wait_ns = sum_wait_ns / (double)waits;
    fprintf(stderr,
            "    sent %" PRIu64 " given up %" PRIu64 " wait mean %.3f most %.3f last %.3f ms\n",
            out.sent[0] + out.sent[1], out.given_up[0] + out.given_up[1], out.mean_wait_ns / 1e6,
            out.most_wait_ns / 1e6, out.last_wait_ns / 1e6);
    return out;
}

static uint64_t frames_in(double load_pct, double seconds)
{
    return (uint64_t)(seconds * 1e9 / FRAME_NS * load_pct / 100.0);
}

/* A card that tells late: up to 192 frames at once, or what it has after 4.5 ms. Measured
 * on an emulated igb with zero-copy. */
#define LATE_BATCH    192
#define LATE_BATCH_NS (4500 * 1000ULL)

TEST(a_clean_run_gives_up_nothing)
{
    const outcome_t out = run(&(card_case_t){.load_pct = {100}, .seconds = 10});
    ASSERT_EQ(0, out.given_up[0]);
    ASSERT_IN_RANGE(out.sent[0], frames_in(100, 10), frames_in(100, 10) + 2);
}

TEST(late_reports_are_no_queue)
{
    const outcome_t out = run(&(card_case_t){
        .load_pct = {100}, .seconds = 10, .batch = LATE_BATCH, .batch_ns = LATE_BATCH_NS});
    ASSERT_EQ(0, out.given_up[0]);
    ASSERT_IN_RANGE(out.sent[0], frames_in(100, 10), frames_in(100, 10) + 2);
}

/* What was due in a stall and not sent is counted, and nothing waits for it. */
TEST(a_stall_on_a_full_line_leaves_no_queue)
{
    const outcome_t out = run(&(card_case_t){.load_pct = {100}, .seconds = 5, .stalls_ms = {15}});
    ASSERT_TRUE(out.most_wait_ns < 1e6);
    ASSERT_IN_RANGE(out.given_up[0], frames_in(100, 0.0145), frames_in(100, 0.0151) + 1);
    ASSERT_IN_RANGE(out.sent[0] + out.given_up[0], frames_in(100, 5) - 1, frames_in(100, 5) + 2);
}

TEST(long_stalls_leave_no_queue_either)
{
    for (int late = 0; late < 2; late++) {
        const outcome_t out = run(&(card_case_t){.load_pct  = {100},
                                                 .seconds   = 18,
                                                 .stalls_ms = {4, 68, 12, 31, 15, 50, 8, 20},
                                                 .batch     = late ? LATE_BATCH : 1,
                                                 .batch_ns  = late ? LATE_BATCH_NS : 0});
        ASSERT_TRUE(out.most_wait_ns < 1e6);
        ASSERT_IN_RANGE(out.sent[0] + out.given_up[0], frames_in(100, 18) - 8,
                        frames_in(100, 18) + 8);
    }
}

/* Two minutes at 100 ppm would leave 12 ms at the card. */
TEST(a_card_with_a_slower_clock_builds_no_growing_queue)
{
    for (int late = 0; late < 2; late++) {
        const outcome_t out = run(&(card_case_t){.load_pct = {100},
                                                 .seconds  = 120,
                                                 .slow_ppm = 100,
                                                 .batch    = late ? LATE_BATCH : 1,
                                                 .batch_ns = late ? LATE_BATCH_NS : 0});
        ASSERT_TRUE(out.most_wait_ns < 3e6);
        /* As much as the clocks differ, and no more than one queue above it. */
        ASSERT_TRUE(out.given_up[0] > 0);
        ASSERT_TRUE(out.given_up[0] <= frames_in(100, 120) / 5000);
    }
}

TEST(a_stall_below_the_full_line_is_made_up)
{
    const outcome_t out = run(&(card_case_t){.load_pct = {99}, .seconds = 5, .stalls_ms = {15}});
    ASSERT_TRUE(out.last_wait_ns < 0.3e6);
    /* 10 of the 15 ms, as at any lower rate. */
    ASSERT_IN_RANGE(out.given_up[0], frames_in(99, 0.0045), frames_in(99, 0.0055) + 1);
}

/* Each would have room to catch up on its own. Together they fill the line. */
TEST(two_streams_never_catch_up_beyond_their_line)
{
    const outcome_t out =
        run(&(card_case_t){.load_pct = {60, 40}, .seconds = 5, .stalls_ms = {15, 15}});
    ASSERT_TRUE(out.most_wait_ns < 1e6);
    ASSERT_TRUE(out.given_up[0] >= frames_in(60, 0.028));
    ASSERT_TRUE(out.given_up[1] >= frames_in(40, 0.028));
}

TEST(a_card_that_never_shows_a_frame_waiting_gets_a_little_less)
{
    const outcome_t out = run(
        &(card_case_t){.load_pct = {100}, .seconds = 120, .slow_ppm = 100, .never_waiting = true});
    ASSERT_TRUE(out.most_wait_ns < 1e6);
    ASSERT_IN_RANGE(out.sent[0], frames_in(99.97, 120), frames_in(99.99, 120));
}

/* Such a card is offered less, which is not a shortfall of this computer: no slot is given
 * up, whatever the frame size, and the rate it reports is the one it offered. */
TEST(the_lower_rate_is_no_shortfall_at_any_size)
{
    static const uint32_t sizes[] = {64, 128, 256, 512, 1024, 1280, 1518, 2048, 4096, 9000};
    for (size_t i = 0; i < sizeof(sizes) / sizeof(sizes[0]); i++) {
        const outcome_t out  = run(&(card_case_t){
             .load_pct = {100}, .frame_size = sizes[i], .seconds = 60, .never_waiting = true});
        const double    full = 60e9 / frame_ns(sizes[i]);
        ASSERT_EQ(0, out.given_up[0]);
        ASSERT_TRUE(fabs(out.rate_pct - 99.98) < 1e-9);
        ASSERT_IN_RANGE((double)out.sent[0], full * 0.9998 - 1, full * 0.9998 + 2);
    }
}

/* It was taken not to tell. What it shows later still keeps a queue from growing: without
 * that, 17 ms would stand there after a minute. */
TEST(a_card_that_tells_only_later_is_heard)
{
    const outcome_t out = run(&(card_case_t){.load_pct = {100},
                                             .seconds  = 60,
                                             .slow_ppm = 500,
                                             .batch    = LATE_BATCH,
                                             .batch_ns = LATE_BATCH_NS,
                                             .quiet_ns = SECOND_NS});
    ASSERT_TRUE(out.given_up[0] > 0);
    ASSERT_TRUE(out.most_wait_ns < 3e6);
}

/* Asking costs a call into the kernel, and a window needs only so many answers. */
TEST(the_card_is_asked_every_half_millisecond_or_every_batch)
{
    const outcome_t fast = run(&(card_case_t){.load_pct = {100}, .seconds = 10});
    ASSERT_TRUE(fast.looks <= 10 * 2200);
    ASSERT_TRUE(fast.looks >= 10 * 1000);
    const outcome_t slow = run(&(card_case_t){.load_pct = {10}, .seconds = 10});
    /* The first frame goes out at once, so the look before the second would come too soon. */
    ASSERT_EQ(slow.batches - 1, slow.looks);
}

TEST(without_a_known_speed_nothing_is_made_up)
{
    pacing_ctx_t *pacer = pacing_create(0, FRAME_SIZE, 50.0);
    uint64_t      now;
    pacing_wait(pacer, TX_BURST_MAX, &now);
    clock_ns += 3 * SECOND_NS;
    uint64_t sent = 0;
    for (int i = 0; i < 3; i++) {
        sent += pacing_wait(pacer, TX_BURST_MAX, &now);
    }
    ASSERT_EQ(3, sent);
    ASSERT_TRUE(pacing_frames_given_up(pacer) >= 1);
    pacing_destroy(pacer);
}

int main(void)
{
    TEST_SUITE("Pacing on a full line");
    RUN_TEST(a_clean_run_gives_up_nothing);
    RUN_TEST(late_reports_are_no_queue);
    RUN_TEST(a_stall_on_a_full_line_leaves_no_queue);
    RUN_TEST(long_stalls_leave_no_queue_either);
    RUN_TEST(a_card_with_a_slower_clock_builds_no_growing_queue);
    RUN_TEST(a_stall_below_the_full_line_is_made_up);
    RUN_TEST(two_streams_never_catch_up_beyond_their_line);
    RUN_TEST(a_card_that_never_shows_a_frame_waiting_gets_a_little_less);
    RUN_TEST(the_lower_rate_is_no_shortfall_at_any_size);
    RUN_TEST(a_card_that_tells_only_later_is_heard);
    RUN_TEST(the_card_is_asked_every_half_millisecond_or_every_batch);
    RUN_TEST(without_a_known_speed_nothing_is_made_up);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
