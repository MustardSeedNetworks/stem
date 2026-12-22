/**
 * @file latency.c
 * @brief Latency statistics over every frame of a trial
 * @copyright 2026 Mustard Seed Networks. All rights reserved.
 *
 * Shared by the RFC 2544 trials and the Y.1564 FDV acceptance, so both rank
 * frames the same way.
 */

#include <stdlib.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

/* The smallest and largest latencies a bucket holds, among those recorded. */
static void bucket_edges(const latency_recorder_t *rec, uint32_t bucket, uint64_t *low,
                         uint64_t *high)
{
    *low  = bucket;
    *high = bucket;
    if (bucket >= LATENCY_SUB_BUCKETS) {
        const uint32_t shift = bucket / LATENCY_SUB_BUCKETS - 1;
        *low  = (uint64_t)(LATENCY_SUB_BUCKETS + bucket % LATENCY_SUB_BUCKETS) << shift;
        *high = *low + ((1ULL << shift) - 1);
    }
    if (*low < rec->min_ns) {
        *low = rec->min_ns;
    }
    if (*high > rec->max_ns) {
        *high = rec->max_ns;
    }
}

/* Mean absolute deviation from the mean. A bucket on one side of the mean
 * contributes exactly, from its count and sum. The one bucket the mean falls in
 * does not say which frames were on which side, so it contributes the most its
 * count and sum allow: all of them at its edges. The result is therefore never
 * low, and high by less than half that bucket's width, 0.4 % of the mean. */
static double mean_deviation(const latency_recorder_t *rec, long double mean)
{
    long double total = 0;
    for (uint32_t i = 0; i < LATENCY_BUCKETS; i++) {
        const latency_bucket_t *bucket = &rec->buckets[i];
        if (bucket->count == 0) {
            continue;
        }
        const long double count = (long double)bucket->count;
        const long double sum   = (long double)bucket->sum_ns;
        uint64_t          low;
        uint64_t          high;
        bucket_edges(rec, i, &low, &high);
        if ((long double)low >= mean) {
            total += sum - count * mean;
        } else if ((long double)high <= mean) {
            total += count * mean - sum;
        } else {
            const long double at_high =
                (sum - count * (long double)low) / (long double)(high - low);
            total += at_high * ((long double)high - mean) +
                     (count - at_high) * (mean - (long double)low);
        }
    }
    return (double)(total / (long double)rec->count);
}

latency_recorder_t *latency_recorder_create(void)
{
    latency_recorder_t *rec = malloc(sizeof(*rec));
    if (rec) {
        latency_recorder_reset(rec);
    }
    return rec;
}

void latency_recorder_reset(latency_recorder_t *rec)
{
    memset(rec, 0, sizeof(*rec));
    rec->min_ns = UINT64_MAX;
}

/* Nearest rank: the frame at rank ceil(count * permille / 1000), reported as
 * its bucket's upper edge. That is never below the true percentile, so
 * rounding cannot bring one within a limit it missed, and never above the
 * slowest frame. */
static double percentile(const latency_recorder_t *rec, uint32_t permille)
{
    const uint64_t rank = (rec->count * permille + 999) / 1000;
    uint64_t       seen = 0;
    for (uint32_t bucket = 0; bucket < LATENCY_BUCKETS; bucket++) {
        seen += rec->buckets[bucket].count;
        if (seen >= rank) {
            uint64_t low;
            uint64_t high;
            bucket_edges(rec, bucket, &low, &high);
            return (double)high;
        }
    }
    return (double)rec->max_ns;
}

void latency_recorder_stats(const latency_recorder_t *rec, latency_stats_t *stats)
{
    memset(stats, 0, sizeof(*stats));
    stats->untimed              = rec->untimed;
    stats->percentile_error_pct = LATENCY_PERCENTILE_ERROR_PCT;
    if (rec->count == 0) {
        return;
    }

    stats->count  = rec->count;
    stats->min_ns = (double)rec->min_ns;
    stats->max_ns = (double)rec->max_ns;

    long double sum = 0;
    for (uint32_t bucket = 0; bucket < LATENCY_BUCKETS; bucket++) {
        sum += (long double)rec->buckets[bucket].sum_ns;
    }
    const long double mean = sum / (long double)rec->count;
    stats->avg_ns          = (double)mean;
    stats->mean_dev_ns     = mean_deviation(rec, mean);

    stats->p50_ns  = percentile(rec, 500);
    stats->p95_ns  = percentile(rec, 950);
    stats->p99_ns  = percentile(rec, 990);
    stats->p999_ns = percentile(rec, 999);
}
