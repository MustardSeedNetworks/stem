/*
 * pattern.c - the pseudo-random pattern in a test's frames (stem_pattern.h)
 */

#include <string.h>

#include <pthread.h>

#include "stem_pattern.h"

/* The bytes at which a piece can begin. The whole pattern is one bit shorter. */
#define PATTERN_STARTS (1U << 20)

#define STAGES     23
#define FIRST_TAP  18
#define STAGE_MASK ((1U << STAGES) - 1)

static uint8_t        pattern[PATTERN_STARTS + PATTERN_MAX_PIECE];
static pthread_once_t made = PTHREAD_ONCE_INIT;

/* A shift register of 23 stages whose 18th and 23rd are added and fed back to the first. What
 * leaves the last one is inverted, so the longest run of zeros is 23 bits. */
static void make_pattern(void)
{
    uint32_t stages = STAGE_MASK;
    for (uint32_t i = 0; i < sizeof(pattern); i++) {
        uint32_t byte = 0;
        for (int bit = 0; bit < 8; bit++) {
            const uint32_t last = stages >> (STAGES - 1) & 1;
            const uint32_t back = (stages >> (FIRST_TAP - 1) & 1) ^ last;
            byte                = byte << 1 | (last ^ 1);
            stages              = (stages << 1 | back) & STAGE_MASK;
        }
        pattern[i] = (uint8_t)byte;
    }
}

void pattern_prepare(void)
{
    (void)pthread_once(&made, make_pattern);
}

const uint8_t *pattern_piece(uint32_t seq, uint32_t len)
{
    /* An odd step, or numbers less than PATTERN_STARTS apart could have the same piece. */
    return pattern + (uint64_t)seq * (len | 1) % PATTERN_STARTS;
}

uint32_t pattern_wrong_bits(const uint8_t *data, uint32_t len, uint32_t seq)
{
    const uint8_t *want = pattern_piece(seq, len);
    if (memcmp(data, want, len) == 0) {
        return 0;
    }
    uint32_t wrong = 0;
    for (uint32_t i = 0; i < len; i++) {
        wrong += (uint32_t)__builtin_popcount((unsigned)(data[i] ^ want[i]));
    }
    return wrong;
}
