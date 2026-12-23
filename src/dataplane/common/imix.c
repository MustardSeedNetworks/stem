/*
 * imix.c - the frame-size schedule of a mixed-size stream (IMIX, EMIX)
 *
 * A mix is a list of frame sizes with integer weights. A trial sends one
 * stream and asks the schedule for each frame's size. The schedule is a smooth
 * weighted round-robin (the nginx upstream balancer): deterministic, and every
 * run of total-weight consecutive frames holds each size exactly its weight
 * times, spread through the run rather than in blocks, so a short trial keeps
 * the ratio as well as a long one. Random draws would only approach it.
 *
 * Nothing here touches a socket, so the tests link this file alone.
 */

#include <errno.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

/* Preamble with SFD (8) and inter-frame gap (12), sent with every frame */
#define WIRE_OVERHEAD_BYTES 20

int imix_validate(const imix_config_t *mix, uint32_t min_frame_size)
{
    if (!mix || mix->entry_count == 0 || mix->entry_count > IMIX_MAX_ENTRIES) {
        return -EINVAL;
    }
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        const imix_entry_t *e = &mix->entries[i];
        if (e->frame_size < min_frame_size || e->frame_size > IMIX_MAX_FRAME_SIZE ||
            e->weight == 0 || e->weight > IMIX_MAX_WEIGHT) {
            return -EINVAL;
        }
        for (uint32_t j = 0; j < i; j++) {
            if (mix->entries[j].frame_size == e->frame_size) {
                return -EINVAL;
            }
        }
    }
    return 0;
}

double imix_mean_frame_size(const imix_config_t *mix)
{
    uint64_t bytes  = 0;
    uint64_t frames = 0;
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        bytes += (uint64_t)mix->entries[i].frame_size * mix->entries[i].weight;
        frames += mix->entries[i].weight;
    }
    return frames > 0 ? (double)bytes / (double)frames : 0.0;
}

uint64_t imix_max_pps(uint64_t line_rate_bps, const imix_config_t *mix)
{
    /* Frames per cycle over bits per cycle, in integers: a fixed size gives
     * exactly calc_max_pps, and a mean such as Simple IMIX's 353.83 bytes is
     * not truncated first. */
    uint64_t frames    = 0;
    uint64_t wire_bits = 0;
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        const imix_entry_t *e = &mix->entries[i];
        frames += e->weight;
        wire_bits += (uint64_t)(e->frame_size + WIRE_OVERHEAD_BYTES) * 8 * e->weight;
    }
    return wire_bits > 0 ? line_rate_bps * frames / wire_bits : 0;
}

void imix_schedule_init(imix_schedule_t *sched, const imix_config_t *mix)
{
    memset(sched, 0, sizeof(*sched));
    sched->mix = mix;
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        sched->total_weight += mix->entries[i].weight;
    }
}

uint32_t imix_schedule_next(imix_schedule_t *sched)
{
    const imix_config_t *mix  = sched->mix;
    uint32_t             best = 0;
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        sched->current[i] += mix->entries[i].weight;
        if (sched->current[i] > sched->current[best]) {
            best = i;
        }
    }
    sched->current[best] -= sched->total_weight;
    return best;
}

double information_rate_load_pct(uint64_t line_rate_bps, double mean_frame_size, double rate_mbps)
{
    if (line_rate_bps == 0 || mean_frame_size <= 0) {
        return 0.0;
    }
    const double wire_share = (mean_frame_size + WIRE_OVERHEAD_BYTES) / mean_frame_size;
    return 100.0 * rate_mbps * 1e6 * wire_share / (double)line_rate_bps;
}

bool information_rate_short(uint64_t frames_sent, double mean_frame_size, double rate_mbps,
                            double elapsed_sec)
{
    const double due = rate_mbps * 1e6 * elapsed_sec / (mean_frame_size * 8.0);
    return (double)frames_sent + 1.0 < due * (1.0 - SERVICE_RATE_TOLERANCE);
}

void imix_schedule_unsend(imix_schedule_t *sched, const imix_schedule_t *before, uint32_t sent)
{
    *sched = *before;
    for (uint32_t i = 0; i < sent; i++) {
        imix_schedule_next(sched);
    }
}
