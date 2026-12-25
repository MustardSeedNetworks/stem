/*
 * test_generator_catch_up.c - a generator the host held up makes the time up
 * evenly, not in a burst (stem#1683)
 *
 * The pacer handed back every frame it owed in one claim, up to 32, so a stream
 * of 25 Mbps left the test master in bursts whenever the host was busy, and a
 * queue on the path dropped them. The clock here is the test's own, so a stall
 * is exactly as long as it says.
 */

#include <stdbool.h>

#include "fake_clock.h"
#include "rfc2544_internal.h"
#include "test_framework.h"

typedef struct pacing_ctx pacing_ctx_t;

pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct);
bool          pacing_due(const pacing_ctx_t *ctx);
uint32_t      pacing_wait(pacing_ctx_t *ctx, uint32_t max, uint64_t *now_ns);
void          pacing_get_stats(const pacing_ctx_t *ctx, uint64_t *delays, uint64_t *overruns);
void          pacing_destroy(pacing_ctx_t *ctx);

/* 512-byte frames at 25 Mbps, the stream that lost frames: one each 170.24 us.
 * The line has room to make time up. A frame under 50 us late is on time, and the next one keeps
 * its own slot. */
#define LINE_BPS         100000000ULL
#define SLOW_RATE_PCT    25.0
#define SLOW_INTERVAL_NS 170240ULL
#define SLOW_CLOSEST_NS  (SLOW_INTERVAL_NS - 50000 - 1000)

typedef struct {
    uint64_t frames;
    uint32_t largest_claim;
    uint64_t closest_ns; /* least time between two claims */
} sent_t;

/* Send until `until`, held up once for stall_ns before the frame that follows
 * stall_at. */
static sent_t send_slow_stream(pacing_ctx_t *pacer, uint64_t until, uint64_t stall_at,
                               uint64_t stall_ns)
{
    sent_t   sent = {.closest_ns = UINT64_MAX};
    uint64_t last = 0;
    while (clock_ns < until) {
        if (stall_ns > 0 && clock_ns >= stall_at) {
            clock_ns += stall_ns;
            stall_ns = 0;
        }
        uint64_t       now;
        const uint32_t claimed = pacing_wait(pacer, TX_BURST_MAX, &now);
        if (claimed > sent.largest_claim) {
            sent.largest_claim = claimed;
        }
        if (last != 0 && now - last < sent.closest_ns) {
            sent.closest_ns = now - last;
        }
        last = now;
        sent.frames += claimed;
    }
    return sent;
}

TEST(a_stall_is_made_up_one_spaced_frame_at_a_time)
{
    clock_ns             = SECOND_NS;
    const uint64_t start = clock_ns;
    pacing_ctx_t  *pacer = pacing_create(LINE_BPS, 512, SLOW_RATE_PCT);
    const sent_t   sent =
        send_slow_stream(pacer, start + SECOND_NS, start + SECOND_NS / 2, 5000000ULL);
    uint64_t forgone = 0;
    pacing_get_stats(pacer, NULL, &forgone);
    pacing_destroy(pacer);

    ASSERT_EQ(1, sent.largest_claim);
    ASSERT_GE(sent.closest_ns, SLOW_CLOSEST_NS);
    /* All 5 ms of it was made up: the second holds the frames it should. */
    const uint64_t expected = SECOND_NS / SLOW_INTERVAL_NS;
    ASSERT_IN_RANGE(sent.frames, expected, expected + 2);
    ASSERT_EQ(0, forgone);
}

TEST(time_lost_to_a_long_stall_is_not_made_up)
{
    clock_ns             = SECOND_NS;
    const uint64_t start = clock_ns;
    pacing_ctx_t  *pacer = pacing_create(LINE_BPS, 512, SLOW_RATE_PCT);
    const sent_t   sent =
        send_slow_stream(pacer, start + SECOND_NS, start + SECOND_NS / 2, 100000000ULL);
    uint64_t forgone = 0;
    pacing_get_stats(pacer, NULL, &forgone);
    pacing_destroy(pacer);

    ASSERT_EQ(1, sent.largest_claim);
    ASSERT_GE(sent.closest_ns, SLOW_CLOSEST_NS);
    /* 10 of the 100 ms are made up, give or take where in a slot it fell. */
    const uint64_t expected = 910000000ULL / SLOW_INTERVAL_NS;
    ASSERT_IN_RANGE(sent.frames, expected - 4, expected + 4);
    ASSERT_EQ(1, forgone);
}

/* A stream faster than the generator is always late, and still shares a kick
 * between as many frames as it may: that is what sets its highest rate
 * (D-STEM-114). */
TEST(a_generator_at_its_limit_still_fills_every_kick)
{
    clock_ns            = SECOND_NS;
    pacing_ctx_t *pacer = pacing_create(10000000000ULL, 64, 100.0);
    uint64_t      now;
    pacing_wait(pacer, TX_BURST_MAX, &now);
    clock_ns += 40000;
    for (int kick = 0; kick < 1000; kick++) {
        ASSERT_TRUE(pacing_due(pacer));
        ASSERT_EQ(TX_BURST_MAX, pacing_wait(pacer, TX_BURST_MAX, &now));
        /* The time a kick of 32 frames takes, and now and then a longer one. */
        clock_ns += kick % 50 == 0 ? 400000 : 40000;
    }
    pacing_destroy(pacer);
}

int main(void)
{
    TEST_SUITE("Generator catch-up (stem#1683)");
    RUN_TEST(a_stall_is_made_up_one_spaced_frame_at_a_time);
    RUN_TEST(time_lost_to_a_long_stall_is_not_made_up);
    RUN_TEST(a_generator_at_its_limit_still_fills_every_kick);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
