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
#include <math.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define BURST_LONGEST_SEC       2      /* Section 26.4: a trial is at least 2 s long */
#define BURST_TRIES             4      /* Before pauses in the burst are the test master's limit */
#define BURST_SEARCH_SHARE      0.01   /* How close the search for the longest burst comes to it */
#define BURST_PROVEN_SHARE      0.98   /* Of what came back whole, for a figure and no bound */
#define BURST_FORWARD_SHARE     0.999  /* Of line rate, while no burst has shown what it is */
#define BURST_FORWARD_MOST      0.9999 /* No burst of 2 s tells more from line rate */
#define BURST_EARLY_SHARE       0.5    /* Of a burst that came back, for a loss before it is due */
#define RECOVERY_OVERLOAD_SEC   60     /* At least this long (section 26.5) */
#define RECOVERY_OVERLOAD_SHARE 1.1
#define RECOVERY_REDUCED_SHARE  0.5
#define RESET_WAIT_SEC          300 /* How long to wait for the operator's reset */

/* Below this share of a burst that came back, what is left of it is no figure. A device with
 * a limit returned the rest only because this computer paused: nine tenths of the result
 * would be this computer's. */
#define BURST_LIMITED_SHARE 0.1
/* The same where the longest burst came back. No limit was found, and what went out between
 * two pauses is true of the device however short it is. A hundredth is 20 ms of line rate;
 * a computer that cannot send that long without a pause tests nothing. */
#define BURST_LEAST_SHARE 0.01
/* The line runs by the card's clock. Ethernet allows each 100 ppm, so in this share of the
 * time a pause cannot be told from the difference between the two. */
#define BURST_CLOCKS_SHARE 0.0002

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

static void miss(outage_t *o, uint64_t count)
{
    if (o->frames_lost == 0 && o->missing == 0) {
        o->first_lost = o->base;
    }
    o->missing += count;
    o->base += count;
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
        o->base++;
    } else {
        miss(o, 1);
    }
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
        miss(o, number - o->base - (OUTAGE_REORDER - 1));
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
    o->first_lost = o->frames_lost > 0 ? o->first_lost : o->top;
    o->frames_lost += o->unreturned;
}

/* What the bursts have shown so far. */
typedef struct {
    double   forward_share; /* The device forwards at most this share of line rate */
    uint64_t shown_by;      /* The longest burst that lost frames twice, which shows it */
    uint64_t lost_once;     /* A longer one that lost frames, and what it shows */
    double   lost_once_share;
    uint64_t first_lost;    /* The first frame that any burst lost, from 1; 0 if none did */
    bool     paused;
} burst_search_t;

/*
 * A device that forwards the share f of line rate fills its buffers by 1 - f of a frame for
 * each that arrives, and empties them by at most f for each that a pause leaves out. So a
 * pause lets f / (1 - f) more frames through.
 */
static double pause_cost(double forward_share)
{
    return forward_share / (1.0 - forward_share);
}

/* While no burst lost frames, idle time that the clocks can explain is no pause: a plain
 * cable would else never get a figure. For a device with a limit it may as well be hidden,
 * and is taken off, up to what a device at BURST_FORWARD_SHARE makes of it. */
static burst_cost_t burst_cost(const burst_search_t *search)
{
    const double of_pause = pause_cost(search->forward_share);
    const double doubt    = BURST_CLOCKS_SHARE * fmin(of_pause, pause_cost(BURST_FORWARD_SHARE));
    return (burst_cost_t){.of_pause  = of_pause,
                          .of_clocks = search->shown_by == 0 ? doubt : -doubt,
                          .forgiven  = BURST_CLOCKS_SHARE * of_pause};
}

/* What one trial has found. */
typedef struct {
    uint64_t whole;     /* The longest burst that came back whole */
    uint64_t proven;    /* What is left of one without the pauses and the clocks' doubt */
    uint64_t forgiving; /* What is left without the pauses alone */
} burst_found_t;

static bool falls_short(const burst_found_t *found)
{
    return (double)found->proven < (double)found->whole * BURST_PROVEN_SHARE;
}

/* The clocks take off more than the pauses do, so a burst without a pause is no better. */
static bool clocks_hide_it(const burst_found_t *found)
{
    return found->forgiving - found->proven > found->whole - found->forgiving;
}

/* What came back of a burst that lost frames is no less than f of it, but for the part of
 * a frame that does not count. The longest is nearest to f: a burst just above the limit
 * loses next to nothing. Frames lost elsewhere make f too low and a pause too cheap, so f
 * takes two bursts of one length, and the better of them. Returns whether to send this one
 * again for that. */
static bool learn_from_loss(burst_search_t *search, const burst_outcome_t *seen)
{
    if (seen->host_drops > 0) {
        return false;
    }
    if (search->first_lost == 0 || seen->first_lost < search->first_lost) {
        search->first_lost = seen->first_lost + 1;
    }
    const double share =
        fmin(BURST_FORWARD_MOST, (double)(seen->frames_returned + 1) / (double)seen->frames_sent);
    if (seen->frames_sent == search->shown_by) {
        search->forward_share = fmax(search->forward_share, share);
    } else if (seen->frames_sent > search->shown_by) {
        if (seen->frames_sent != search->lost_once) {
            search->lost_once       = seen->frames_sent;
            search->lost_once_share = share;
            return true;
        }
        search->shown_by      = seen->frames_sent;
        search->forward_share = fmax(search->lost_once_share, share);
    }
    return false;
}

/* Send a burst until it loses frames or the test master's pauses take next to nothing of
 * what it proves. A pause only helps the device, so a burst that lost frames is too long. A
 * burst that would set f is sent twice; if the second comes back whole, the first loss was
 * not the device's limit. */
static int judge_burst(rfc2544_ctx_t *ctx, uint32_t frame_size, uint64_t frames,
                       burst_search_t *search, bool *whole, burst_found_t *found,
                       burst_result_t *result)
{
    *whole            = true;
    uint32_t tries    = 0;
    bool     repeated = false;
    while (tries < BURST_TRIES && !ctx->cancel_requested) {
        burst_outcome_t seen;
        const int       ret = run_burst(ctx, frame_size, frames, burst_cost(search), &seen);
        if (ret < 0) {
            return ret;
        }
        result->bursts_resent += tries > 0;
        result->frames_sent += seen.frames_sent;
        result->frames_recv += seen.frames_returned;
        result->host_drops += seen.host_drops;
        if (seen.frames_returned < seen.frames_sent) {
            if (learn_from_loss(search, &seen) && !repeated) {
                repeated = true;
                continue;
            }
            *whole = false;
            return 0;
        }
        tries++;
        const burst_found_t now = {
            .whole = frames, .proven = seen.proven, .forgiving = seen.forgiving};
        found->proven    = now.proven > found->proven ? now.proven : found->proven;
        found->forgiving = now.forgiving > found->forgiving ? now.forgiving : found->forgiving;
        if (!falls_short(&now) || clocks_hide_it(&now)) {
            return 0;
        }
        if (!search->paused) {
            search->paused         = true;
            result->line_share_pct = seen.line_share_pct;
        }
    }
    return 0;
}

/* The longest burst that came back whole, and how much of one came back whole without the
 * help of this computer's pauses. */
static int longest_whole_burst(rfc2544_ctx_t *ctx, uint32_t frame_size, uint64_t longest,
                               burst_search_t *search, burst_found_t *found, burst_result_t *result)
{
    uint64_t low  = 0;
    uint64_t high = longest + 1;
    uint64_t next = longest;
    memset(found, 0, sizeof(*found));
    while (high - low > 1 && (double)(high - low) > (double)low * BURST_SEARCH_SHARE) {
        bool      came_back;
        const int ret = judge_burst(ctx, frame_size, next, search, &came_back, found, result);
        if (ret < 0 || ctx->cancel_requested) {
            return ret;
        }
        if (came_back) {
            low = next;
        } else {
            high = next;
        }
        next = low + (high - low) / 2;
    }
    found->whole = low;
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

    burst_search_t search = {.forward_share = BURST_FORWARD_SHARE};
    uint64_t       total  = 0;
    bool           hidden = false; /* By the clocks in one trial, by pauses in another */
    bool           paused = false;
    for (uint32_t i = 0; i < trials && !ctx->cancel_requested; i++) {
        burst_found_t found;
        const int     ret =
            longest_whole_burst(ctx, frame_size, result->longest_tried, &search, &found, result);
        if (ret < 0) {
            return ret;
        }
        if (ctx->cancel_requested) {
            return 0;
        }
        const bool bounded     = falls_short(&found);
        const bool by_clocks   = bounded && clocks_hide_it(&found);
        hidden                 = hidden || by_clocks;
        paused                 = paused || (bounded && !by_clocks);
        result->lower_bound    = hidden || paused;
        result->near_line_rate = hidden && !paused;
        const double least =
            found.whole == result->longest_tried ? BURST_LEAST_SHARE : BURST_LIMITED_SHARE;
        if ((double)found.proven < (double)found.whole * least) {
            result->generator_limited = result->trials == 0;
            result->trials_without    = trials - result->trials;
            break;
        }
        /* The longest burst is no limit of the device, and is shown as what was tried. */
        const uint64_t shown =
            found.whole == result->longest_tried && !bounded ? found.whole : found.proven;
        result->trials++;
        total += shown;
        result->min_burst  = i == 0 || shown < result->min_burst ? shown : result->min_burst;
        result->max_burst  = shown > result->max_burst ? shown : result->max_burst;
        result->mean_burst = (double)total / result->trials;
        rfc2544_log(LOG_INFO, "Back-to-back %u of %u: %s%" PRIu64 " frames came back whole", i + 1,
                    trials, result->lower_bound ? "at least " : "", shown);
    }
    /* A buffer that takes max_burst frames is not full after a few of them. */
    if ((double)search.first_lost < (double)result->max_burst * BURST_EARLY_SHARE) {
        result->early_loss = search.first_lost;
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
    ctx->links.count = 0; /* A device on the same cable takes the link down when it restarts */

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
