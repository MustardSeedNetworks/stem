/**
 * @file latency.c
 * @brief Latency statistics from a trial's samples
 * @copyright 2026 Mustard Seed Networks. All rights reserved.
 *
 * Shared by the RFC 2544 trials and the Y.1564 FDV acceptance, so both rank
 * samples the same way.
 */

#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

int rfc2544_compare_u64(const void *a, const void *b)
{
    uint64_t la = *(const uint64_t *)a;
    uint64_t lb = *(const uint64_t *)b;
    return (la > lb) - (la < lb);
}

/**
 * Nearest-rank percentile of an ascending array
 *
 * @param sorted Samples in ascending order
 * @param count Number of samples (must be > 0)
 * @param permille Percentile in thousandths, 1..1000 (500 = median, 999 = 99.9th)
 * @return The sample at rank ceil(count * permille / 1000)
 */
uint64_t rfc2544_nearest_rank(const uint64_t *sorted, uint32_t count, uint32_t permille)
{
    uint64_t rank = ((uint64_t)count * permille + 999) / 1000;
    return sorted[rank - 1];
}

/**
 * Calculate latency statistics from samples
 *
 * @param samples Latency samples in nanoseconds; sorted in place
 * @param count Number of samples
 * @param stats Output statistics; all zero (count 0) when there are no samples
 */
void rfc2544_calc_latency_stats(uint64_t *samples, uint32_t count, latency_stats_t *stats)
{
    if (!stats) {
        return;
    }
    memset(stats, 0, sizeof(*stats));
    if (!samples || count == 0) {
        return;
    }

    qsort(samples, count, sizeof(*samples), rfc2544_compare_u64);

    uint64_t sum_ns = 0;
    for (uint32_t i = 0; i < count; i++) {
        sum_ns += samples[i];
    }

    stats->count  = count;
    stats->min_ns = (double)samples[0];
    stats->max_ns = (double)samples[count - 1];
    stats->avg_ns = (double)sum_ns / count;

    /* Calculate jitter (mean absolute deviation) */
    double jitter_sum = 0;
    for (uint32_t i = 0; i < count; i++) {
        double diff = (double)samples[i] - stats->avg_ns;
        jitter_sum += (diff > 0) ? diff : -diff;
    }
    stats->jitter_ns = jitter_sum / count;

    stats->p50_ns  = (double)rfc2544_nearest_rank(samples, count, 500);
    stats->p95_ns  = (double)rfc2544_nearest_rank(samples, count, 950);
    stats->p99_ns  = (double)rfc2544_nearest_rank(samples, count, 990);
    stats->p999_ns = (double)rfc2544_nearest_rank(samples, count, 999);
}
