/*
 * stem_pattern.h - the known content of a test's frames, to tell a changed frame from a good one
 *
 * The bits are the pseudo-random pattern 2^23 - 1 of ITU-T O.150 (clause 5.6). A frame's number
 * gives the place in the pattern where its own piece begins, so a lost frame costs the receiver
 * nothing: there is no pattern to find again.
 */

#ifndef STEM_PATTERN_H
#define STEM_PATTERN_H

#include <stdint.h>

/* The longest piece: more than any frame that Stem sends. */
#define PATTERN_MAX_PIECE 9216U

/* Before the first use; every later call does nothing. */
void pattern_prepare(void);

/* The piece that frame `seq` carries when each has room for `len` bytes. */
const uint8_t *pattern_piece(uint32_t seq, uint32_t len);

/* How many bits of `data` are not those of the piece of frame `seq`. */
uint32_t pattern_wrong_bits(const uint8_t *data, uint32_t len, uint32_t seq);

#endif /* STEM_PATTERN_H */
