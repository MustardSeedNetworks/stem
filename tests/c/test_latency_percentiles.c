/*
 * test_latency_percentiles.c - latency statistics over every recorded frame
 *
 * Minimum, maximum and mean must be exact however many frames a trial times.
 * Percentiles are nearest rank from a histogram: never below the true
 * percentile, and above it by at most the stated error. Jitter, the mean
 * deviation from the average, is never low either.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "../../include/rfc2544_internal.h"
#include "test_framework.h"

static latency_stats_t stats_of(const uint64_t *samples, uint32_t count)
{
    latency_stats_t     stats;
    latency_recorder_t *rec = latency_recorder_create();
    if (!rec) {
        abort();
    }
    for (uint32_t i = 0; i < count; i++) {
        latency_record(rec, 1000, 1000 + samples[i]);
    }
    latency_recorder_stats(rec, &stats);
    free(rec);
    return stats;
}

typedef struct {
    uint64_t samples[8];
    uint32_t count;
    double   min, max, avg, jitter, p50, p95, p99, p999;
} percentile_case_t;

/* Inputs are deliberately unsorted; every expectation is worked by hand.
 * Latencies this small have a bucket each, so the percentiles are exact. */
static const percentile_case_t cases[] = {
    /* Odd count: rank ceil(5 * 0.5) = 3. */
    {{5, 1, 4, 2, 3}, 5, 1, 5, 3, 1.2, 3, 5, 5, 5},
    /* Even count: rank ceil(4 * 0.5) = 2, the lower median, not 25. */
    {{40, 10, 30, 20}, 4, 10, 40, 25, 10, 20, 40, 40, 40},
    /* Single sample. */
    {{7}, 1, 7, 7, 7, 0, 7, 7, 7, 7},
    /* All equal. */
    {{9, 9, 9, 9, 9, 9}, 6, 9, 9, 9, 0, 9, 9, 9, 9},
};

TEST(table_cases)
{
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        const percentile_case_t *c     = &cases[i];
        const latency_stats_t    stats = stats_of(c->samples, c->count);

        ASSERT_EQ((uint64_t)c->count, stats.count);
        ASSERT_EQ((uint64_t)0, stats.untimed);
        ASSERT_FLOAT_EQ(c->min, stats.min_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->max, stats.max_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->avg, stats.avg_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->jitter, stats.mean_dev_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p50, stats.p50_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p95, stats.p95_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p99, stats.p99_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p999, stats.p999_ns, 1e-9);
    }
}

TEST(no_samples_reports_nothing)
{
    const latency_stats_t stats = stats_of(NULL, 0);
    ASSERT_EQ((uint64_t)0, stats.count);
    ASSERT_FLOAT_EQ(0.0, stats.min_ns, 0.0);
    ASSERT_FLOAT_EQ(0.0, stats.max_ns, 0.0);
    ASSERT_FLOAT_EQ(0.0, stats.p50_ns, 0.0);
    ASSERT_FLOAT_EQ(0.0, stats.p999_ns, 0.0);
}

/* A frame back before it was sent has no latency; it is counted, not timed. */
TEST(a_frame_that_cannot_be_timed_is_counted_apart)
{
    latency_recorder_t *rec = latency_recorder_create();
    latency_record(rec, 1000, 1500);
    latency_record(rec, 1000, 999);
    latency_stats_t stats;
    latency_recorder_stats(rec, &stats);
    free(rec);
    ASSERT_EQ((uint64_t)1, stats.count);
    ASSERT_EQ((uint64_t)1, stats.untimed);
    ASSERT_FLOAT_EQ(500.0, stats.max_ns, 1e-9);
}

/* Every latency falls in a bucket that ends no lower than it, and no higher
 * than the stated error, for latencies up to 2^60 ns. */
TEST(buckets_never_round_down_and_keep_the_stated_error)
{
    double worst = 0;
    for (uint32_t bit = 0; bit < 60; bit++) {
        const uint64_t base = 1ULL << bit;
        for (int step = -1; step <= 129; step++) {
            const uint64_t latency = base + (base >> 7) * (uint64_t)step;
            const uint32_t bucket  = latency_bucket(latency);
            ASSERT_LT(bucket, LATENCY_BUCKETS);
            /* The median of these five is the latency itself. */
            const uint64_t samples[] = {latency / 2, latency / 2, latency, latency, UINT64_MAX / 4};
            const double   reported  = stats_of(samples, 5).p50_ns;
            const double   error     = 100.0 * (reported - (double)latency) / (double)latency;
            ASSERT_TRUE(error >= 0.0);
            ASSERT_TRUE(error <= LATENCY_PERCENTILE_ERROR_PCT);
            worst = error > worst ? error : worst;
        }
    }
    printf("  worst percentile error %.4f %% (stated %.4f %%)\n", worst,
           LATENCY_PERCENTILE_ERROR_PCT);
}

/* The figures of a long, late-worsening trial against a direct calculation. */
TEST(a_constant_latency_has_no_jitter)
{
    const uint64_t        samples[] = {1234567, 1234567, 1234567};
    const latency_stats_t stats     = stats_of(samples, 3);
    ASSERT_FLOAT_EQ(0.0, stats.mean_dev_ns, 0.0);
    ASSERT_FLOAT_EQ(1234567.0, stats.p50_ns, 0.0);
}

TEST(a_million_frames_are_exact)
{
    const uint32_t count   = 1000000;
    uint64_t      *samples = malloc(count * sizeof(*samples));
    ASSERT_NOT_NULL(samples);
    long double sum = 0;
    for (uint32_t i = 0; i < count; i++) {
        samples[i] = 1000000 + (i * 7919ULL) % 50021 + (i >= 10000 ? 3000000 : 0);
        sum += (long double)samples[i];
    }
    const long double mean       = sum / count;
    long double       deviations = 0;
    for (uint32_t i = 0; i < count; i++) {
        const long double deviation = (long double)samples[i] - mean;
        deviations += deviation < 0 ? -deviation : deviation;
    }
    const latency_stats_t stats = stats_of(samples, count);
    free(samples);

    ASSERT_EQ((uint64_t)count, stats.count);
    ASSERT_FLOAT_EQ(1000000.0, stats.min_ns, 0.0);
    ASSERT_FLOAT_EQ(4050020.0, stats.max_ns, 0.0);
    ASSERT_FLOAT_EQ((double)mean, stats.avg_ns, 1e-6);
    /* Never low, and high by less than half a bucket. */
    const double jitter = (double)(deviations / count);
    ASSERT_TRUE(stats.mean_dev_ns >= jitter - 1e-6);
    ASSERT_TRUE(stats.mean_dev_ns <= jitter + 0.004 * stats.avg_ns);
}

int main(void)
{
    TEST_SUITE("Latency statistics over every frame");
    RUN_TEST(table_cases);
    RUN_TEST(no_samples_reports_nothing);
    RUN_TEST(a_frame_that_cannot_be_timed_is_counted_apart);
    RUN_TEST(buckets_never_round_down_and_keep_the_stated_error);
    RUN_TEST(a_constant_latency_has_no_jitter);
    RUN_TEST(a_million_frames_are_exact);
    TEST_SUMMARY();

    return TEST_EXIT_STATUS();
}
