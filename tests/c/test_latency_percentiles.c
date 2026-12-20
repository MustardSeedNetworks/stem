/*
 * test_latency_percentiles.c - latency percentiles come from the samples
 *
 * rfc2544_calc_latency_stats used to report p50 as the mean, p95 as the mean
 * plus two jitters and p99 as the maximum, so every RFC 2544 latency result had
 * P50Ns == AvgNs and P99Ns == MaxNs. Each percentile must be a nearest-rank
 * sample: the smallest one with at least that share of samples at or below it.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <stdint.h>
#include <string.h>

#include "../../include/rfc2544_internal.h"
#include "test_framework.h"

#define SKEWED_COUNT   200
#define SKEWED_OUTLIER 1000000ULL

typedef struct {
    uint64_t samples[8];
    uint32_t count;
    double   min, max, avg, p50, p95, p99, p999;
} percentile_case_t;

/* Inputs are deliberately unsorted; every expectation is worked by hand. */
static const percentile_case_t cases[] = {
    /* Odd count: rank ceil(5 * 0.5) = 3. */
    {{5, 1, 4, 2, 3}, 5, 1, 5, 3, 3, 5, 5, 5},
    /* Even count: rank ceil(4 * 0.5) = 2, the lower median, not 25. */
    {{40, 10, 30, 20}, 4, 10, 40, 25, 20, 40, 40, 40},
    /* Single sample. */
    {{7}, 1, 7, 7, 7, 7, 7, 7, 7},
    /* All equal. */
    {{9, 9, 9, 9, 9, 9}, 6, 9, 9, 9, 9, 9, 9, 9},
};

TEST(table_cases)
{
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        const percentile_case_t *c = &cases[i];
        uint64_t                 samples[8];
        memcpy(samples, c->samples, sizeof(samples));

        latency_stats_t stats;
        rfc2544_calc_latency_stats(samples, c->count, &stats);

        ASSERT_EQ((uint64_t)c->count, stats.count);
        ASSERT_FLOAT_EQ(c->min, stats.min_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->max, stats.max_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->avg, stats.avg_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p50, stats.p50_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p95, stats.p95_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p99, stats.p99_ns, 1e-9);
        ASSERT_FLOAT_EQ(c->p999, stats.p999_ns, 1e-9);
    }
}

/* 1..199 and one outlier, permuted: the mean (5099.5) is pulled far from the
 * median (100), and p99 (rank 198) sits below the outlier at the maximum. */
TEST(skewed_samples_are_not_mean_or_max)
{
    uint64_t samples[SKEWED_COUNT];
    for (uint32_t i = 0; i < SKEWED_COUNT; i++) {
        uint64_t v = (i * 37U) % SKEWED_COUNT + 1; /* 37 is coprime to 200 */
        samples[i] = v == SKEWED_COUNT ? SKEWED_OUTLIER : v;
    }

    latency_stats_t stats;
    rfc2544_calc_latency_stats(samples, SKEWED_COUNT, &stats);

    ASSERT_FLOAT_EQ(5099.5, stats.avg_ns, 1e-9);
    ASSERT_FLOAT_EQ((double)SKEWED_OUTLIER, stats.max_ns, 1e-9);
    ASSERT_FLOAT_EQ(100.0, stats.p50_ns, 1e-9);
    ASSERT_FLOAT_EQ(190.0, stats.p95_ns, 1e-9);
    ASSERT_FLOAT_EQ(198.0, stats.p99_ns, 1e-9);
    ASSERT_FLOAT_EQ((double)SKEWED_OUTLIER, stats.p999_ns, 1e-9);
    ASSERT_TRUE(stats.p50_ns != stats.avg_ns);
    ASSERT_TRUE(stats.p99_ns != stats.max_ns);
}

TEST(no_samples_reports_nothing)
{
    latency_stats_t stats;
    memset(&stats, 0xff, sizeof(stats));
    rfc2544_calc_latency_stats(NULL, 0, &stats);
    ASSERT_EQ((uint64_t)0, stats.count);
    ASSERT_FLOAT_EQ(0.0, stats.p50_ns, 0.0);
    ASSERT_FLOAT_EQ(0.0, stats.p99_ns, 0.0);
    ASSERT_FLOAT_EQ(0.0, stats.p999_ns, 0.0);

    uint64_t one = 5;
    memset(&stats, 0xff, sizeof(stats));
    rfc2544_calc_latency_stats(&one, 0, &stats);
    ASSERT_EQ((uint64_t)0, stats.count);
    ASSERT_FLOAT_EQ(0.0, stats.max_ns, 0.0);
}

TEST(nearest_rank_boundaries)
{
    uint64_t sorted[1000];
    for (uint32_t i = 0; i < 1000; i++) {
        sorted[i] = i + 1;
    }
    ASSERT_EQ((uint64_t)1, rfc2544_nearest_rank(sorted, 1000, 1));
    ASSERT_EQ((uint64_t)500, rfc2544_nearest_rank(sorted, 1000, 500));
    ASSERT_EQ((uint64_t)999, rfc2544_nearest_rank(sorted, 1000, 999));
    ASSERT_EQ((uint64_t)1000, rfc2544_nearest_rank(sorted, 1000, 1000));
    /* Below 1000 samples the 99.9th percentile is the maximum. */
    ASSERT_EQ((uint64_t)999, rfc2544_nearest_rank(sorted, 999, 999));
}

int main(void)
{
    TEST_SUITE("Latency percentiles (nearest rank)");
    RUN_TEST(table_cases);
    RUN_TEST(skewed_samples_are_not_mean_or_max);
    RUN_TEST(no_samples_reports_nothing);
    RUN_TEST(nearest_rank_boundaries);
    TEST_SUMMARY();

    return TEST_EXIT_STATUS();
}
