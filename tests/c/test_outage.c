/*
 * test_outage.c - when a numbered stream lost frames, and for how long
 *
 * The recovery and reset tests stand on this arithmetic (stem#2550), so each
 * case has an answer worked out by hand: frame n is sent at n microseconds.
 */

#include <stdio.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

#define US 1000ULL

typedef struct {
    const char *name;
    uint64_t    sent;
    uint64_t    lost_from, lost_to; /* Frames lost: [from, to) */
    uint32_t    swap;               /* Each frame comes back this far out of order; 0 for none */
    uint64_t    want_lost, want_longest_us, want_last_lost_us, want_unreturned, want_first_lost;
} outage_case_t;

static const outage_case_t cases[] = {
    {"nothing lost", 10000, 0, 0, 0, 0, 0, 0, 0, 0},
    {"one frame", 10000, 500, 501, 0, 1, 2, 500, 0, 500},
    {"5000 in a row", 10000, 2000, 7000, 0, 5000, 5001, 6999, 0, 2000},
    {"reordered, none lost", 10000, 0, 0, 100, 0, 0, 0, 0, 0},
    {"reordered around an outage", 10000, 2000, 7000, 100, 5000, 5001, 6999, 0, 2000},
    {"never resumed", 10000, 4000, 10000, 0, 6000, 0, 0, 6000, 4000},
};

static int failures;

static void expect(const char *name, const char *what, uint64_t got, uint64_t want)
{
    if (got != want) {
        fprintf(stderr, "FAIL: %s: %s = %llu, want %llu\n", name, what, (unsigned long long)got,
                (unsigned long long)want);
        failures++;
    }
}

/* The frame to deliver in place n, swapping neighbours `swap` apart. */
static uint64_t delivered(const outage_case_t *c, uint64_t n)
{
    if (c->swap == 0) {
        return n;
    }
    const uint64_t block = n / (2ULL * c->swap);
    const uint64_t in    = n % (2ULL * c->swap);
    const uint64_t moved = in < c->swap ? in + c->swap : in - c->swap;
    const uint64_t to    = block * 2ULL * c->swap + moved;
    return to < c->sent ? to : n;
}

static void run(const outage_case_t *c)
{
    static outage_t o;
    outage_init(&o);
    for (uint64_t n = 0; n < c->sent; n++) {
        const uint64_t frame = delivered(c, n);
        if (frame < c->lost_from || frame >= c->lost_to) {
            outage_received(&o, (uint32_t)frame, (frame + 1) * US);
        }
    }
    outage_finish(&o, c->sent);
    expect(c->name, "frames lost", o.frames_lost, c->want_lost);
    expect(c->name, "longest outage (us)", o.longest_ns / US, c->want_longest_us);
    expect(c->name, "unreturned", o.unreturned, c->want_unreturned);
    if (c->want_lost > 0) {
        expect(c->name, "first lost", o.first_lost, c->want_first_lost);
    }
    if (c->want_last_lost_us > 0) {
        /* Frame n goes out at n + 1 us, so that no send time is 0. */
        expect(c->name, "last lost frame sent (us)", o.last_lost_tx_ns / US,
               c->want_last_lost_us + 1);
    }
}

/* A duplicate is one frame, however often it comes back, and does not stand in
 * for one that was lost. */
static void duplicates_hide_nothing(void)
{
    static outage_t o;
    outage_init(&o);
    for (uint32_t n = 0; n < 3000; n++) {
        if (n != 1500) {
            outage_received(&o, n, (n + 1) * US);
            outage_received(&o, n, (n + 1) * US);
        }
    }
    outage_finish(&o, 3000);
    expect("duplicates", "frames lost", o.frames_lost, 1);
}

/* The number a frame carries wraps after 2^32 frames, five minutes at 14 Mpps. */
static void numbers_wrap(void)
{
    static outage_t o;
    outage_init(&o);
    const uint64_t start = (1ULL << 32) - 5000;
    o.base               = start;
    o.top                = start;
    for (uint64_t n = start; n < start + 10000; n++) {
        if (n < start + 4900 || n >= start + 5100) {
            outage_received(&o, (uint32_t)n, (n - start + 1) * US);
        }
    }
    outage_finish(&o, start + 10000);
    expect("32-bit wrap", "frames lost", o.frames_lost, 200);
    expect("32-bit wrap", "longest outage (us)", o.longest_ns / US, 201);
    expect("32-bit wrap", "unreturned", o.unreturned, 0);
}

int main(void)
{
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        run(&cases[i]);
    }
    duplicates_hide_nothing();
    numbers_wrap();
    if (failures == 0) {
        fprintf(stderr, "PASS: test_outage\n");
    }
    return failures > 0 ? 1 : 0;
}
