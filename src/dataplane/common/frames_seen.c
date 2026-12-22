/*
 * frames_seen.c - which frames of a run have already come back
 */

#include <stdlib.h>
#include <string.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

/*
 * A path that duplicates some frames hides the loss of others unless each is
 * counted once (stem#2534). The window slides, so its size does not depend on
 * the length of the run, and it follows the frame number past the 32 bits a
 * frame carries: 48 minutes of small frames at 1 Gb/s.
 */
struct frames_seen {
    uint64_t bits[FRAMES_SEEN_WINDOW / 64];
    uint64_t top; /* One past the highest number seen */
};

frames_seen_t *frames_seen_create(void)
{
    return calloc(1, sizeof(frames_seen_t));
}

bool frames_seen_first(frames_seen_t *seen, uint32_t seq)
{
    const int64_t full = (int64_t)seen->top + (int32_t)(seq - (uint32_t)seen->top);
    if (full < 0 || full + (int64_t)FRAMES_SEEN_WINDOW <= (int64_t)seen->top) {
        return true; /* Older than the window: too late to tell */
    }
    const uint64_t number = (uint64_t)full;
    const uint64_t slot   = number % FRAMES_SEEN_WINDOW;
    const uint64_t mask   = 1ULL << (slot % 64);
    if (number >= seen->top) {
        if (number - seen->top >= FRAMES_SEEN_WINDOW) {
            memset(seen->bits, 0, sizeof(seen->bits));
        } else {
            for (uint64_t n = seen->top; n < number; n++) {
                const uint64_t skipped = n % FRAMES_SEEN_WINDOW;
                seen->bits[skipped / 64] &= ~(1ULL << (skipped % 64));
            }
        }
        seen->bits[slot / 64] |= mask;
        seen->top = number + 1;
        return true;
    }
    if (seen->bits[slot / 64] & mask) {
        return false;
    }
    seen->bits[slot / 64] |= mask;
    return true;
}
