/*
 * test_imix_schedule.c - a mixed-size stream holds its ratio frame by frame
 *
 * IMIX used to run one fixed-size throughput test per size and average the
 * results, so no mixed stream ever reached the wire. The trial now asks the
 * schedule for each frame's size. Every run of total-weight frames must hold
 * each size exactly its weight times, and any shorter run must be within one
 * frame of the ratio, or a short trial measures a different mix.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <errno.h>
#include <stdint.h>

#include "../../include/rfc2544_internal.h"
#include "test_framework.h"

static const imix_config_t simple = {.entry_count = 3, .entries = {{64, 7}, {570, 4}, {1518, 1}}};

/* Counts per entry over the first n frames of a fresh schedule. */
static void count_frames(const imix_config_t *mix, uint32_t n, uint32_t counts[IMIX_MAX_ENTRIES])
{
    imix_schedule_t sched;
    imix_schedule_init(&sched, mix);
    memset(counts, 0, IMIX_MAX_ENTRIES * sizeof(counts[0]));
    for (uint32_t i = 0; i < n; i++) {
        uint32_t entry = imix_schedule_next(&sched);
        ASSERT(entry < mix->entry_count);
        counts[entry]++;
    }
}

TEST(whole_cycles_hold_the_exact_ratio)
{
    static const imix_config_t mixes[] = {
        {.entry_count = 3, .entries = {{64, 7}, {570, 4}, {1518, 1}}},
        {.entry_count = 4, .entries = {{128, 5}, {256, 3}, {512, 2}, {1518, 1}}},
        {.entry_count = 2, .entries = {{100, 1000}, {9216, 1}}},
        {.entry_count = 1, .entries = {{1518, 3}}},
    };
    for (size_t m = 0; m < sizeof(mixes) / sizeof(mixes[0]); m++) {
        const imix_config_t *mix   = &mixes[m];
        uint32_t             total = 0;
        for (uint32_t i = 0; i < mix->entry_count; i++) {
            total += mix->entries[i].weight;
        }
        for (uint32_t cycles = 1; cycles <= 50; cycles++) {
            uint32_t counts[IMIX_MAX_ENTRIES];
            count_frames(mix, total * cycles, counts);
            for (uint32_t i = 0; i < mix->entry_count; i++) {
                ASSERT_EQ(mix->entries[i].weight * cycles, counts[i]);
            }
        }
    }
}

/* Any prefix, not just whole cycles: a trial stops wherever its timer does. */
TEST(every_prefix_is_within_one_frame)
{
    imix_schedule_t sched;
    imix_schedule_init(&sched, &simple);
    uint32_t counts[3] = {0};
    for (uint32_t n = 1; n <= 12000; n++) {
        counts[imix_schedule_next(&sched)]++;
        for (uint32_t i = 0; i < 3; i++) {
            double ideal = (double)n * simple.entries[i].weight / 12.0;
            ASSERT(fabs((double)counts[i] - ideal) < 1.0);
        }
    }
}

/* Interleaved, not 7 small frames then 4 then 1: the first cycle of Simple
 * IMIX never sends the same size more than twice in a row. */
TEST(sizes_interleave)
{
    imix_schedule_t sched;
    imix_schedule_init(&sched, &simple);
    uint32_t run  = 0;
    uint32_t last = UINT32_MAX;
    for (uint32_t n = 0; n < 12; n++) {
        uint32_t entry = imix_schedule_next(&sched);
        run            = entry == last ? run + 1 : 1;
        last           = entry;
        ASSERT(run <= 2);
    }
}

TEST(deterministic)
{
    imix_schedule_t a;
    imix_schedule_t b;
    imix_schedule_init(&a, &simple);
    imix_schedule_init(&b, &simple);
    for (uint32_t n = 0; n < 1000; n++) {
        ASSERT_EQ(imix_schedule_next(&a), imix_schedule_next(&b));
    }
}

TEST(mean_frame_size)
{
    /* (7*64 + 4*570 + 1518) / 12 = 4246 / 12 */
    ASSERT_FLOAT_EQ(4246.0 / 12.0, imix_mean_frame_size(&simple), 1e-12);
    const imix_config_t fixed = {.entry_count = 1, .entries = {{512, 9}}};
    ASSERT_FLOAT_EQ(512.0, imix_mean_frame_size(&fixed), 0.0);
}

TEST(max_pps_counts_preamble_and_gap)
{
    /* 12 frames carry 4246 + 12*20 = 4486 bytes = 35888 bits: at 10 Gb/s
     * that is 1e10 * 12 / 35888 frames per second. */
    ASSERT_EQ((uint64_t)(10000000000ULL * 12 / 35888), imix_max_pps(10000000000ULL, &simple));
    /* A one-entry mix is the fixed-size line rate. */
    const imix_config_t fixed = {.entry_count = 1, .entries = {{64, 1}}};
    ASSERT_EQ(calc_max_pps(10000000000ULL, 64), imix_max_pps(10000000000ULL, &fixed));
}

TEST(validation)
{
    ASSERT_EQ(0, imix_validate(&simple, RFC2544_MIN_FRAME_SIZE));
    /* Simple IMIX's 64-byte frames cannot carry the Y.1564 payload. */
    ASSERT_EQ(-EINVAL, imix_validate(&simple, EXTENDED_MIN_FRAME_SIZE));

    imix_config_t bad = simple;
    bad.entry_count   = 0;
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));
    bad.entry_count = IMIX_MAX_ENTRIES + 1;
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));

    bad                   = simple;
    bad.entries[1].weight = 0;
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));
    bad.entries[1].weight = IMIX_MAX_WEIGHT + 1;
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));

    bad                       = simple;
    bad.entries[2].frame_size = IMIX_MAX_FRAME_SIZE + 1;
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));
    bad.entries[2].frame_size = 63;
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));
    bad.entries[2].frame_size = 570; /* duplicate of entry 1 */
    ASSERT_EQ(-EINVAL, imix_validate(&bad, RFC2544_MIN_FRAME_SIZE));

    ASSERT_EQ(-EINVAL, imix_validate(NULL, RFC2544_MIN_FRAME_SIZE));
}

int main(void)
{
    TEST_SUITE("Mixed-size stream schedule");
    RUN_TEST(whole_cycles_hold_the_exact_ratio);
    RUN_TEST(every_prefix_is_within_one_frame);
    RUN_TEST(sizes_interleave);
    RUN_TEST(deterministic);
    RUN_TEST(mean_frame_size);
    RUN_TEST(max_pps_counts_preamble_and_gap);
    RUN_TEST(validation);
    TEST_SUMMARY();

    return TEST_EXIT_STATUS();
}
