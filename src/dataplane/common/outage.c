/*
 * outage.c - when a stream lost frames and for how long, and the three RFC 2544
 * tests that need one unbroken stream: back-to-back frames (section 26.4),
 * system recovery (26.5) and reset (26.6)
 *
 * An outage is timed on the send times the frames carry, not on when they were
 * read back (D-STEM-151). A test master that pauses reads late, and one that
 * sends nothing for a while leaves no numbers missing, so neither looks like
 * the device.
 */

#include <errno.h>
#include <inttypes.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define BURST_LONGEST_SEC       2  /* Section 26.4: a trial is at least 2 s long */
#define BURST_TRIES             4  /* Before a gap in the burst is the test master's limit */
#define RECOVERY_OVERLOAD_SEC   60 /* At least this long (section 26.5) */
#define RECOVERY_OVERLOAD_SHARE 1.1
#define RECOVERY_REDUCED_SHARE  0.5
#define RESET_WAIT_SEC          300 /* How long to wait for the operator's reset */

void outage_init(outage_t *o)
{
    memset(o, 0, sizeof(*o));
}

static void close_gap(outage_t *o, uint64_t resumed_tx_ns)
{
    if (o->missing == 0) {
        return;
    }
    o->frames_lost += o->missing;
    if (o->settled_any) {
        const uint64_t length = resumed_tx_ns - o->last_tx_ns;
        /* The last lost frame went out one interval before the first to return. */
        o->last_lost_tx_ns = resumed_tx_ns - length / (o->missing + 1);
        if (length > o->longest_ns) {
            o->longest_ns     = length;
            o->longest_end_ns = resumed_tx_ns;
        }
    } else {
        o->last_lost_tx_ns = resumed_tx_ns;
    }
    o->missing = 0;
}

/* Frames settle in order: one still missing when OUTAGE_REORDER later ones have
 * come back is lost, not late. */
static void settle(outage_t *o)
{
    const uint32_t slot = (uint32_t)(o->base % OUTAGE_REORDER);
    if (o->tx_ns[slot] != 0) {
        close_gap(o, o->tx_ns[slot]);
        o->last_tx_ns  = o->tx_ns[slot];
        o->settled_any = true;
        o->tx_ns[slot] = 0;
    } else {
        o->missing++;
    }
    o->base++;
}

bool outage_received(outage_t *o, uint32_t seq, uint64_t tx_ns)
{
    /* The frame carries 32 bits of a number that a long run at 10 Gb/s wraps. */
    const int64_t full = (int64_t)o->top + (int32_t)(seq - (uint32_t)o->top);
    if (full < (int64_t)o->base) {
        return false; /* A duplicate, or later than any reordering */
    }
    const uint64_t number = (uint64_t)full;
    while (o->base < o->top && number - o->base >= OUTAGE_REORDER) {
        settle(o);
    }
    if (number - o->base >= OUTAGE_REORDER) { /* None of the frames in between came back */
        const uint64_t skipped = number - o->base - (OUTAGE_REORDER - 1);
        o->missing += skipped;
        o->base += skipped;
    }
    if (o->tx_ns[number % OUTAGE_REORDER] != 0) {
        return false;
    }
    o->tx_ns[number % OUTAGE_REORDER] = tx_ns;
    if (number >= o->top) {
        o->top = number + 1;
    }
    return true;
}

void outage_finish(outage_t *o, uint64_t frames_sent)
{
    while (o->base < o->top) {
        settle(o);
    }
    /* What went out after the last frame to return: an outage with no end. */
    o->unreturned = frames_sent > o->top ? frames_sent - o->top : 0;
    o->frames_lost += o->unreturned;
}

typedef enum {
    BURST_WHOLE,     /* Went out unbroken and came back */
    BURST_TOO_LONG,  /* The device lost part of it */
    BURST_UNDECIDED, /* Came back, but every try had a gap of the test master's own */
} burst_verdict_t;

/* What the trials know of the test master, from one to the next. */
typedef struct {
    uint64_t longest; /* No longer burst went out unbroken */
    bool     gaps;    /* Every try at some length had a gap */
} burst_search_t;

/* Send a burst until one goes out with no gap of the test master's own. The device
 * empties its buffers in a gap: a burst that came back in spite of one may still be too
 * long, but one that lost frames would have lost them without it too. */
static int judge_burst(rfc2544_ctx_t *ctx, uint32_t frame_size, uint64_t frames,
                       burst_search_t *search, burst_verdict_t *verdict, burst_result_t *result)
{
    burst_outcome_t seen     = {0};
    bool            unbroken = false;
    bool            lost     = false;
    for (uint32_t i = 0; i < BURST_TRIES && !unbroken && !ctx->cancel_requested; i++) {
        int ret = run_burst(ctx, frame_size, frames, &seen);
        if (ret < 0) {
            return ret;
        }
        result->bursts_resent += i > 0;
        result->frames_sent += seen.frames_sent;
        result->frames_recv += seen.frames_returned;
        result->host_drops += seen.host_drops;
        /* A test master that is always too slow sends a short burst inside the gap that
         * run_burst lets through. */
        unbroken = !seen.spaced_out &&
                   (!search->gaps || seen.line_share_pct >= 100.0 * (1.0 - BURST_SEARCH_SHARE));
        const bool lossy = seen.frames_returned < seen.frames_sent;
        lost             = unbroken ? lossy : lost || lossy;
    }
    if (!unbroken && !search->gaps) {
        search->gaps           = true;
        result->line_share_pct = seen.line_share_pct;
    }
    *verdict = lost ? BURST_TOO_LONG : unbroken ? BURST_WHOLE : BURST_UNDECIDED;
    return 0;
}

/* The longest burst that went out unbroken and came back whole. *bounded: a longer one
 * may too, but this computer could not send it without a gap. */
static int longest_whole_burst(rfc2544_ctx_t *ctx, uint32_t frame_size, burst_search_t *search,
                               uint64_t *whole, bool *bounded, burst_result_t *result)
{
    uint64_t low       = 0;
    uint64_t high      = search->longest + 1;
    uint64_t next      = search->longest;
    bool     undecided = false;
    while (high - low > 1 && (double)(high - low) > (double)low * BURST_SEARCH_SHARE) {
        burst_verdict_t verdict;
        int             ret = judge_burst(ctx, frame_size, next, search, &verdict, result);
        if (ret < 0 || ctx->cancel_requested) {
            return ret;
        }
        if (verdict == BURST_WHOLE) {
            low = next;
        } else {
            high      = next;
            undecided = verdict == BURST_UNDECIDED;
        }
        next = low + (high - low) / 2;
    }
    if (undecided && high < search->longest) {
        search->longest = high;
    }
    *whole   = low;
    *bounded = undecided;
    return 0;
}

int rfc2544_back_to_back_test(rfc2544_ctx_t *ctx, uint32_t frame_size, uint32_t trials,
                              burst_result_t *result)
{
    if (!ctx || !result || trials == 0) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    result->frame_size    = frame_size;
    result->longest_tried = calc_max_pps(ctx->line_rate, frame_size) * BURST_LONGEST_SEC;

    burst_search_t search = {.longest = result->longest_tried};
    uint64_t       total  = 0;
    for (uint32_t i = 0; i < trials && !ctx->cancel_requested; i++) {
        uint64_t whole   = 0;
        bool     bounded = false;
        int      ret     = longest_whole_burst(ctx, frame_size, &search, &whole, &bounded, result);
        if (ret < 0) {
            return ret;
        }
        if (ctx->cancel_requested) {
            return 0;
        }
        result->lower_bound = result->lower_bound || bounded;
        if (bounded && whole == 0) {
            result->generator_limited = result->trials == 0;
            return 0;
        }
        result->trials++;
        total += whole;
        result->min_burst  = i == 0 || whole < result->min_burst ? whole : result->min_burst;
        result->max_burst  = whole > result->max_burst ? whole : result->max_burst;
        result->mean_burst = (double)total / result->trials;
        rfc2544_log(LOG_INFO, "Back-to-back %u of %u: %s%" PRIu64 " frames came back whole", i + 1,
                    trials, result->lower_bound ? "at least " : "", whole);
    }
    return 0;
}

/* The highest rate the device forwards without loss, in percent of line rate.
 * Sections 26.5 and 26.6 both begin by determining it. */
static int find_throughput(rfc2544_ctx_t *ctx, uint32_t frame_size, double *throughput_pct,
                           bool *generator_limited, bool *unanswered)
{
    throughput_result_t result;
    uint32_t            count = 0;
    int                 ret   = rfc2544_throughput_test(ctx, frame_size, &result, &count);
    if (ret < 0) {
        return ret;
    }
    *unanswered        = count > 0 && result.frames_tested > 0 && result.frames_received == 0;
    *generator_limited = count > 0 && result.generator_limited;
    /* The test master's own limit is not the device's throughput. */
    *throughput_pct = count > 0 && !*generator_limited ? result.offered_rate_pct : 0.0;
    return 0;
}

/* Whether this computer stood still before the device had recovered, which hides when it
 * did. A device that never recovered is reported as that. */
static bool paused_in_recovery(const stream_outcome_t *seen)
{
    return seen->outage.unreturned == 0 && seen->gave_up_ns != 0 &&
           seen->gave_up_ns <= seen->outage.last_lost_tx_ns;
}

int rfc2544_system_recovery_test(rfc2544_ctx_t *ctx, uint32_t frame_size, uint32_t trials,
                                 recovery_result_t *result)
{
    if (!ctx || !result || trials == 0) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    result->frame_size   = frame_size;
    result->overload_sec = RECOVERY_OVERLOAD_SEC;
    result->watch_sec    = ctx->config.trial_duration_sec;

    int ret = find_throughput(ctx, frame_size, &result->throughput_pct, &result->generator_limited,
                              &result->unanswered);
    if (ret < 0 || result->throughput_pct <= 0.0 || result->generator_limited) {
        return ret;
    }

    /* 110 % of the throughput or the most the line carries, whichever is lower,
     * then half of that. */
    const double overload     = result->throughput_pct * RECOVERY_OVERLOAD_SHARE;
    result->overload_rate_pct = overload < 100.0 ? overload : 100.0;
    result->reduced_rate_pct  = result->overload_rate_pct * RECOVERY_REDUCED_SHARE;

    const stream_plan_t plan = {
        .first_rate_pct  = result->overload_rate_pct,
        .first_sec       = result->overload_sec,
        .second_rate_pct = result->reduced_rate_pct,
        .second_sec      = result->watch_sec,
    };
    double total_ms = 0;
    for (uint32_t i = 0; i < trials && !ctx->cancel_requested; i++) {
        stream_outcome_t seen;
        ret = run_outage_stream(ctx, frame_size, &plan, &seen);
        if (ret == 0 && paused_in_recovery(&seen) && !ctx->cancel_requested) {
            rfc2544_log(LOG_WARN, "This computer paused in recovery %u; running it again", i + 1);
            result->frames_sent += seen.frames_sent;
            result->frames_returned += seen.frames_returned;
            ret = run_outage_stream(ctx, frame_size, &plan, &seen);
        }
        if (ret < 0) {
            return ret;
        }
        result->trials++;
        if (seen.first_offered_pct > 0) {
            result->overload_rate_pct = seen.first_offered_pct;
        }
        result->frames_sent += seen.frames_sent;
        result->frames_returned += seen.frames_returned;
        result->host_drops += seen.host_drops;
        result->generator_limited = result->generator_limited || seen.first_rate_short;
        const double gap_ms       = (seen.longest_send_gap_ns + seen.card_wait_ns) / 1e6;
        result->resolution_ms     = gap_ms > result->resolution_ms ? gap_ms : result->resolution_ms;
        if (seen.outage.unreturned > 0) {
            result->unrecovered++;
            continue;
        }

        /* From the instant the rate dropped to the last frame lost after it. */
        const uint64_t last = seen.outage.last_lost_tx_ns;
        if (paused_in_recovery(&seen)) {
            result->paused           = true;
            result->recovery_time_ms = 0;
            result->recovery_min_ms  = 0;
            result->recovery_max_ms  = 0;
            return 0;
        }
        const double   ms        = last > seen.changed_ns ? (last - seen.changed_ns) / 1e6 : 0.0;
        const uint32_t recovered = result->trials - result->unrecovered;
        const bool     shortest  = recovered == 1 || ms < result->recovery_min_ms;
        total_ms += ms;
        result->recovery_min_ms  = shortest ? ms : result->recovery_min_ms;
        result->recovery_max_ms  = ms > result->recovery_max_ms ? ms : result->recovery_max_ms;
        result->recovery_time_ms = total_ms / recovered;
        rfc2544_log(LOG_INFO, "Recovery %u of %u: %.3f ms after the rate fell to %.2f%%", i + 1,
                    trials, ms, result->reduced_rate_pct);
    }
    return 0;
}

int rfc2544_reset_test(rfc2544_ctx_t *ctx, uint32_t frame_size, reset_result_t *result)
{
    if (!ctx || !result) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));
    result->frame_size = frame_size;

    int ret = find_throughput(ctx, frame_size, &result->throughput_pct, &result->generator_limited,
                              &result->unanswered);
    if (ret < 0 || result->throughput_pct <= 0.0 || result->generator_limited) {
        return ret;
    }

    ret = rfc2544_prepare_platform(ctx);
    if (ret < 0) {
        return ret;
    }
    ctx->link_changes = -1; /* A device on the same cable takes the link down when it restarts */

    rfc2544_log(LOG_INFO, "Sending at %.2f%% of line rate: reset the device now",
                result->throughput_pct);

    const stream_plan_t plan = {
        .first_rate_pct = result->throughput_pct,
        .first_sec      = RESET_WAIT_SEC,
        .stop_after_gap = true,
    };
    stream_outcome_t seen;
    ret = run_outage_stream(ctx, frame_size, &plan, &seen);
    if (ret < 0) {
        return ret;
    }

    result->frames_sent       = seen.frames_sent;
    result->frames_returned   = seen.frames_returned;
    result->frames_lost       = seen.outage.frames_lost;
    result->host_drops        = seen.host_drops;
    result->generator_limited = seen.first_rate_short;
    result->longest_gap_ms    = seen.outage.longest_ns / 1e6;
    result->resolution_ms     = (seen.longest_send_gap_ns + seen.card_wait_ns) / 1e6;
    result->resumed           = seen.outage.unreturned == 0;
    result->reset_seen        = seen.outage.longest_ns >= OUTAGE_MIN_NS || !result->resumed;

    if (!result->reset_seen) {
        rfc2544_log(LOG_WARN, "No reset seen in %d seconds", RESET_WAIT_SEC);
    } else if (!result->resumed) {
        rfc2544_log(LOG_WARN, "Forwarding stopped and did not resume");
    } else {
        rfc2544_log(LOG_INFO, "Forwarding stopped for %.3f ms", result->longest_gap_ms);
    }
    return 0;
}
