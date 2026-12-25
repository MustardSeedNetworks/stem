/*
 * fake_clock.h - a clock that is the test's own
 *
 * Every reading moves it on a little and every sleep by its length, so a trial
 * runs to the same timing on any host, however busy. Link with
 * C_FAKE_CLOCK_WRAPS.
 */

#ifndef STEM_TESTS_FAKE_CLOCK_H
#define STEM_TESTS_FAKE_CLOCK_H

#include <stdint.h>
#include <time.h>

#include <unistd.h>

/* How far a reading moves the clock; a test may set its own before including this. */
#ifndef CLOCK_READ_NS
#define CLOCK_READ_NS 200ULL
#endif
/* How late a sleep ends, as it does on a real computer. */
#ifndef SLEEP_LATE_NS
#define SLEEP_LATE_NS 0ULL
#endif
#define SECOND_NS 1000000000ULL

static uint64_t clock_ns = SECOND_NS;

int __wrap_clock_gettime(clockid_t id, struct timespec *ts)
{
    (void)id;
    clock_ns += CLOCK_READ_NS;
    ts->tv_sec  = (time_t)(clock_ns / SECOND_NS);
    ts->tv_nsec = (long)(clock_ns % SECOND_NS);
    return 0;
}

int __wrap_nanosleep(const struct timespec *req, struct timespec *rem)
{
    (void)rem;
    clock_ns += (uint64_t)req->tv_sec * SECOND_NS + (uint64_t)req->tv_nsec + SLEEP_LATE_NS;
    return 0;
}

int __wrap_usleep(useconds_t usec)
{
    clock_ns += (uint64_t)usec * 1000;
    return 0;
}

#endif /* STEM_TESTS_FAKE_CLOCK_H */
