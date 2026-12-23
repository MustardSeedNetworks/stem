/**
 * @file pacing.c
 * @brief Rate Control and Packet Pacing
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 *
 * Implements software-based rate limiting for accurate RFC 2544 testing.
 * Uses high-resolution timing to achieve precise packet rates.
 */

#include <math.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include <sched.h>
#include <unistd.h>

#include "platform_config.h"
#include "rfc2544.h"

/*
 * A generator the host held up owes the frames it did not send. Sent at once
 * they are a burst the configured rate never had, and a queue on the path drops
 * it: Stem lost 1.8 % at a queue where evenly paced frames lost none (#1683).
 */

/* Frames that fall due within this long may leave together. A slow stream then
 * sends one at a time; a fast one still shares a transmit kick, a system call,
 * between several. */
#define BURST_NS 50000ULL

/* A late pacer sends at this many times its rate until it has caught up. Beside
 * an evenly paced stream, on a queue 9 % faster than the two, 1.25 lost next to
 * nothing and 1.5 lost 0.4 %. */
#define CATCH_UP_SPEED 1.25

/* Lateness beyond this is not made up. */
#define CATCH_UP_MAX_NS (10ULL * 1000000ULL)

/* ============================================================================
 * Pacing Context
 * ============================================================================ */

struct pacing_ctx {
    /* Target rate */
    uint64_t line_rate_bps; /* Original line rate (for rate changes) */
    uint64_t target_bps;    /* Target bits per second */
    double   frame_size;    /* Frame size, or a mix's mean, for rate calculation */

    /* Timing */
    uint64_t interval_ns;   /* Whole nanoseconds between packets */
    double   interval_frac; /* The rest of the interval, below 1 ns */
    double   frac_owed;     /* Fractions carried since the last whole nanosecond */
    uint64_t next_tx_ns;    /* When the next frame is due */
    uint64_t catch_up_ns;   /* A late pacer sends nothing before this; 0 when on time */
    uint64_t start_ns;      /* Start timestamp */
    uint64_t last_claim_ns; /* When slots were last claimed */
    double   made_up_ns;    /* Time made up by sending faster than the rate */

    /* Statistics */
    uint64_t packets_sent;
    uint64_t bytes_sent;
    uint64_t pacing_delays; /* Number of times we had to wait */
    uint64_t overruns;      /* Number of times we fell behind */

    /* Mode */
    bool enabled;
    bool use_busy_wait; /* Use busy-wait for precision */
};
typedef struct pacing_ctx pacing_ctx_t;

/* ============================================================================
 * High-Resolution Timing
 * ============================================================================ */

static inline uint64_t get_time_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * NS_PER_SEC + ts.tv_nsec;
}

/* Busy-wait until target time (high precision but CPU intensive) */
static inline void busy_wait_until(uint64_t target_ns)
{
    while (get_time_ns() < target_ns) {
        /* Spin - could add pause instruction for power efficiency */
        __asm__ volatile("" ::: "memory");
    }
}

/* Sleep-based wait (lower precision but CPU friendly) */
static inline void sleep_wait_until(uint64_t target_ns)
{
    uint64_t now = get_time_ns();
    if (now >= target_ns) {
        return;
    }

    uint64_t delta = target_ns - now;

    /* Sleep for most of the time, then busy-wait for precision */
    if (delta > 50000) { /* > 50us */
        struct timespec ts;
        ts.tv_sec  = 0;
        ts.tv_nsec = delta - 10000; /* Sleep, leaving 10us margin */
        nanosleep(&ts, NULL);
    }

    /* Busy-wait for final precision */
    busy_wait_until(target_ns);
}

/* ============================================================================
 * Pacing API
 * ============================================================================ */

/* The interval between frames at rate_pct of line rate; the wire carries 8 bytes
 * of preamble and 12 of inter-frame gap with every frame. Rounded to whole
 * nanoseconds or whole frames a second, a rate came out up to 0.4 % high at
 * 10 Gb/s and 3 % low at a few frames a second, and neither is the CIR. */
static void set_rate(pacing_ctx_t *ctx, double rate_pct)
{
    ctx->target_bps          = (uint64_t)(ctx->line_rate_bps * rate_pct / 100.0);
    const double wire_bits   = (ctx->frame_size + 20.0) * 8.0;
    const double interval_ns = ctx->target_bps > 0
                                   ? wire_bits * (double)NS_PER_SEC / (double)ctx->target_bps
                                   : (double)NS_PER_SEC;
    ctx->interval_ns         = (uint64_t)interval_ns;
    ctx->interval_frac       = interval_ns - (double)ctx->interval_ns;
}

/**
 * Create pacing context
 *
 * @param line_rate_bps Line rate in bits per second
 * @param frame_size Frame size in bytes, or a mixed stream's mean frame size
 * @param rate_pct Target rate as percentage of line rate
 * @return Pacing context, or NULL on error
 */
pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct)
{
    pacing_ctx_t *ctx = calloc(1, sizeof(pacing_ctx_t));
    if (!ctx) {
        return NULL;
    }

    ctx->line_rate_bps = line_rate_bps; /* Store for rate changes */
    ctx->frame_size    = frame_size;
    ctx->enabled       = true;
    ctx->use_busy_wait = false; /* Default to sleep-based for CPU efficiency */

    set_rate(ctx, rate_pct);

    /* Initialize timing */
    ctx->start_ns   = get_time_ns();
    ctx->next_tx_ns = ctx->start_ns;

    return ctx;
}

/**
 * Update target rate
 *
 * @param ctx Pacing context
 * @param rate_pct New rate as percentage of line rate
 */
void pacing_set_rate(pacing_ctx_t *ctx, double rate_pct)
{
    if (!ctx || rate_pct <= 0.0 || rate_pct > 100.0) {
        return;
    }

    set_rate(ctx, rate_pct);
}

/**
 * Enable/disable busy-wait mode
 *
 * @param ctx Pacing context
 * @param enable true for busy-wait (high precision), false for sleep-based
 */
void pacing_set_busy_wait(pacing_ctx_t *ctx, bool enable)
{
    if (ctx) {
        ctx->use_busy_wait = enable;
    }
}

static uint64_t next_send_ns(const pacing_ctx_t *ctx)
{
    return ctx->catch_up_ns > ctx->next_tx_ns ? ctx->catch_up_ns : ctx->next_tx_ns;
}

/**
 * Report whether the next send slot has come. A trial polls for replies until
 * it has, rather than sleeping in pacing_wait, so each reply is timestamped as
 * it arrives instead of when the pacer next wakes (#1681).
 *
 * @param ctx Pacing context
 * @return true when pacing_wait would return without waiting
 */
bool pacing_due(const pacing_ctx_t *ctx)
{
    return !ctx || !ctx->enabled || get_time_ns() >= next_send_ns(ctx);
}

/* Frames due at one per interval since from_ns, counting the one due then. */
static uint32_t frames_due(uint64_t from_ns, uint64_t now, double interval_ns, uint32_t most)
{
    const double due = (double)(now - from_ns) / interval_ns + 1.0;
    return due < (double)most ? (uint32_t)due : most;
}

/**
 * Wait until a send slot has come and claim what may be sent now, up to max.
 * On time, that is the frames due, which is one unless several fall due within
 * BURST_NS. A pacer that is later than that makes the time up at CATCH_UP_SPEED
 * times its rate, on a schedule of its own, so what it owes does not leave as a
 * burst. The caller sends the slots claimed for one kick of the transmit ring: a
 * kick each held the AF_XDP generator near 150 kpps (D-STEM-114).
 *
 * @param ctx Pacing context
 * @param max Most slots to claim, at least 1
 * @param now_ns Output: current timestamp in nanoseconds
 * @return Slots claimed, from 1 to max
 */
uint32_t pacing_wait(pacing_ctx_t *ctx, uint32_t max, uint64_t *now_ns)
{
    if (!ctx || !ctx->enabled) {
        *now_ns = get_time_ns();
        return max;
    }

    uint64_t       now  = get_time_ns();
    const uint64_t send = next_send_ns(ctx);
    if (now < send) {
        ctx->pacing_delays++;
        if (ctx->use_busy_wait) {
            busy_wait_until(send);
        } else {
            sleep_wait_until(send);
        }
        now = get_time_ns();
    }

    const double   interval_ns = (double)ctx->interval_ns + ctx->interval_frac;
    const uint32_t burst       = frames_due(0, BURST_NS, interval_ns, max);
    uint32_t       claimed;
    if (now - ctx->next_tx_ns <= BURST_NS) {
        claimed          = frames_due(ctx->next_tx_ns, now, interval_ns, burst);
        ctx->catch_up_ns = 0;
    } else {
        if (now - ctx->next_tx_ns > CATCH_UP_MAX_NS) {
            ctx->overruns++;
            ctx->next_tx_ns = now - CATCH_UP_MAX_NS;
        }
        const double catch_up_interval_ns = interval_ns / CATCH_UP_SPEED;
        if (now - ctx->catch_up_ns > BURST_NS) {
            /* Newly late, or held up again while catching up. */
            claimed          = burst;
            ctx->catch_up_ns = now;
        } else {
            claimed = frames_due(ctx->catch_up_ns, now, catch_up_interval_ns, burst);
        }
        ctx->catch_up_ns += (uint64_t)(catch_up_interval_ns * claimed);
    }

    /* What left sooner after the last claim than the rate allows was late and is
     * being made up. */
    const double ahead_ns = interval_ns * claimed - (double)(now - ctx->last_claim_ns);
    if (ctx->catch_up_ns != 0 && ahead_ns > 0) {
        ctx->made_up_ns += ahead_ns;
    }
    ctx->last_claim_ns = now;

    ctx->frac_owed += ctx->interval_frac * claimed;
    const uint64_t whole_ns = (uint64_t)ctx->frac_owed;
    ctx->frac_owed -= (double)whole_ns;
    ctx->next_tx_ns += ctx->interval_ns * claimed + whole_ns;

    *now_ns = now;
    return claimed;
}

/**
 * Record that packets were sent (for statistics)
 *
 * @param ctx Pacing context
 * @param packets Number of packets sent
 * @param bytes Number of bytes sent
 */
void pacing_record_tx(pacing_ctx_t *ctx, uint32_t packets, uint32_t bytes)
{
    if (!ctx) {
        return;
    }

    ctx->packets_sent += packets;
    ctx->bytes_sent += bytes;
}

/**
 * Get current achieved rate
 *
 * @param ctx Pacing context
 * @param pps Output: packets per second
 * @param mbps Output: megabits per second
 */
void pacing_get_rate(const pacing_ctx_t *ctx, double *pps, double *mbps)
{
    if (!ctx) {
        if (pps) {
            *pps = 0;
        }
        if (mbps) {
            *mbps = 0;
        }
        return;
    }

    uint64_t now     = get_time_ns();
    double   elapsed = (double)(now - ctx->start_ns) / NS_PER_SEC;

    if (elapsed > 0) {
        if (pps) {
            *pps = ctx->packets_sent / elapsed;
        }
        if (mbps) {
            *mbps = (ctx->bytes_sent * 8.0) / (elapsed * 1e6);
        }
    }
}

/**
 * Get pacing statistics
 *
 * @param ctx Pacing context
 * @param delays Output: number of pacing delays
 * @param overruns Output: number of overruns (fell behind)
 */
void pacing_get_stats(const pacing_ctx_t *ctx, uint64_t *delays, uint64_t *overruns)
{
    if (!ctx) {
        return;
    }

    if (delays) {
        *delays = ctx->pacing_delays;
    }
    if (overruns) {
        *overruns = ctx->overruns;
    }
}

/**
 * Frames sent ahead of the rate since the last reset, to make up lost time. A
 * queue or a policer that would have passed an even stream can have dropped at
 * most this many more frames for them.
 */
uint64_t pacing_frames_made_up(const pacing_ctx_t *ctx)
{
    if (!ctx) {
        return 0;
    }
    const double interval_ns = (double)ctx->interval_ns + ctx->interval_frac;
    return interval_ns > 0 ? (uint64_t)ceil(ctx->made_up_ns / interval_ns) : 0;
}

/**
 * Reset pacing context for new test
 *
 * @param ctx Pacing context
 */
void pacing_reset(pacing_ctx_t *ctx)
{
    if (!ctx) {
        return;
    }

    ctx->start_ns      = get_time_ns();
    ctx->next_tx_ns    = ctx->start_ns;
    ctx->catch_up_ns   = 0;
    ctx->last_claim_ns = ctx->start_ns;
    ctx->made_up_ns    = 0;
    ctx->frac_owed     = 0;
    ctx->packets_sent  = 0;
    ctx->bytes_sent    = 0;
    ctx->pacing_delays = 0;
    ctx->overruns      = 0;
}

/**
 * Destroy pacing context
 *
 * @param ctx Pacing context
 */
void pacing_destroy(pacing_ctx_t *ctx)
{
    free(ctx);
}

/* ============================================================================
 * Rate Calculator
 * ============================================================================ */

/**
 * Calculate maximum theoretical packet rate
 *
 * @param line_rate_bps Line rate in bits per second
 * @param frame_size Frame size in bytes
 * @return Maximum packets per second
 */
uint64_t calc_max_pps(uint64_t line_rate_bps, uint32_t frame_size)
{
    /* Wire size = frame + preamble (8) + SFD (in preamble) + IFG (12) */
    uint32_t wire_size = frame_size + 20;
    return line_rate_bps / (wire_size * 8);
}

/**
 * Calculate line rate utilization
 *
 * @param achieved_pps Achieved packets per second
 * @param frame_size Frame size in bytes
 * @param line_rate_bps Line rate in bits per second
 * @return Utilization as percentage (0-100)
 */
double calc_utilization(uint64_t achieved_pps, uint32_t frame_size, uint64_t line_rate_bps)
{
    /* Protect against division by zero */
    if (line_rate_bps == 0) {
        return 0.0;
    }

    uint32_t wire_size    = frame_size + 20;
    uint64_t achieved_bps = achieved_pps * wire_size * 8;
    return 100.0 * achieved_bps / line_rate_bps;
}

/* ============================================================================
 * Trial Timer
 * ============================================================================ */

struct trial_timer {
    uint64_t start_ns;
    uint64_t duration_ns;
    uint64_t warmup_ns;
    bool     in_warmup;
    bool     expired;
};
typedef struct trial_timer trial_timer_t;

/**
 * Create trial timer
 *
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @return Timer, or NULL on error
 */
trial_timer_t *trial_timer_create(uint32_t duration_sec, uint32_t warmup_sec)
{
    trial_timer_t *timer = calloc(1, sizeof(trial_timer_t));
    if (!timer) {
        return NULL;
    }

    timer->duration_ns = (uint64_t)duration_sec * NS_PER_SEC;
    timer->warmup_ns   = (uint64_t)warmup_sec * NS_PER_SEC;
    timer->in_warmup   = (warmup_sec > 0);
    timer->expired     = false;

    return timer;
}

/**
 * Start the timer
 *
 * @param timer Trial timer
 */
void trial_timer_start(trial_timer_t *timer)
{
    if (!timer) {
        return;
    }

    timer->start_ns  = get_time_ns();
    timer->in_warmup = (timer->warmup_ns > 0);
    timer->expired   = false;
}

/**
 * Check timer status
 *
 * @param timer Trial timer
 * @return true if trial time has expired
 */
bool trial_timer_expired(trial_timer_t *timer)
{
    if (!timer || timer->expired) {
        return true;
    }

    uint64_t elapsed = get_time_ns() - timer->start_ns;

    /* Check if warmup period ended */
    if (timer->in_warmup && elapsed >= timer->warmup_ns) {
        timer->in_warmup = false;
    }

    /* Check if trial expired */
    if (elapsed >= timer->warmup_ns + timer->duration_ns) {
        timer->expired = true;
        return true;
    }

    return false;
}

/**
 * Check if still in warmup period
 *
 * @param timer Trial timer
 * @return true if in warmup period
 */
bool trial_timer_in_warmup(const trial_timer_t *timer)
{
    return timer ? timer->in_warmup : false;
}

/**
 * Get elapsed time in seconds
 *
 * @param timer Trial timer
 * @return Elapsed seconds (excluding warmup)
 */
double trial_timer_elapsed(const trial_timer_t *timer)
{
    if (!timer) {
        return 0;
    }

    uint64_t elapsed = get_time_ns() - timer->start_ns;

    if (elapsed <= timer->warmup_ns) {
        return 0;
    }

    return (double)(elapsed - timer->warmup_ns) / NS_PER_SEC;
}

/**
 * Destroy timer
 *
 * @param timer Trial timer
 */
void trial_timer_destroy(trial_timer_t *timer)
{
    free(timer);
}
