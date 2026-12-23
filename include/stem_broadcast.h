/*
 * stem_broadcast.h - how the broadcast frames of a paired session are marked
 * (ADR-0017), for the test master, the reflector's worker and its XDP program
 *
 * A broadcast frame reaches every host on the segment, so a number in it proves
 * nothing about who sent it. Each frame carries a tag that only the holder of the
 * session's key can make, over its sequence number and timestamp. The answer
 * carries another one: the answer is unicast, so nobody who saw the frame knows it,
 * and an answer that the reflector did not send is not counted.
 *
 * Both tags are one SipHash-2-4 with a 128-bit result (Aumasson and Bernstein,
 * 2012), a keyed function made for short input: the first half marks the frame and
 * the second half the answer. Of the five bytes there is room for, one forgery
 * in 2^40 is right: a chance of some 0.1 % in a minute of forging at 10 Gbps.
 */

#ifndef STEM_BROADCAST_H
#define STEM_BROADCAST_H

#include "stem_signatures.h"

/* In the payload: the signature, then the sequence number and timestamp that the
 * tag covers, then the tag. */
#define BROADCAST_STAMP_OFFSET BROADCAST_SIG_LEN
#define BROADCAST_STAMP_LEN    12
#define BROADCAST_TAG_OFFSET   (BROADCAST_STAMP_OFFSET + BROADCAST_STAMP_LEN)
#define BROADCAST_TAG_LEN      5
#define BROADCAST_MIN_PAYLOAD  (BROADCAST_TAG_OFFSET + BROADCAST_TAG_LEN)
#define BROADCAST_KEY_LEN      16

/* The XDP program has no C library, so these are the compiler's own types. */
typedef unsigned char      stem_byte_t;
typedef unsigned long long stem_word_t; /* 64 bits */

typedef struct {
    stem_word_t half[2];
} stem_broadcast_key_t;

typedef struct {
    stem_word_t frame;
    stem_word_t answer;
} stem_broadcast_tags_t;

/* The kernel's verifier takes these loops only without the loop. */
#ifdef __bpf__
#define STEM_UNROLL _Pragma("unroll")
#else
#define STEM_UNROLL
#endif

#define STEM_BROADCAST_INLINE static inline __attribute__((always_inline))

STEM_BROADCAST_INLINE stem_word_t stem_little_endian(const stem_byte_t *p, int len)
{
    stem_word_t word = 0;
    STEM_UNROLL
    for (int i = 0; i < len; i++) {
        word |= (stem_word_t)p[i] << (8 * i);
    }
    return word;
}

STEM_BROADCAST_INLINE stem_word_t stem_rotate(stem_word_t x, int bits)
{
    return x << bits | x >> (64 - bits);
}

STEM_BROADCAST_INLINE void stem_sip_rounds(stem_word_t v[4], int rounds)
{
    STEM_UNROLL
    for (int i = 0; i < rounds; i++) {
        v[0] += v[1];
        v[1] = stem_rotate(v[1], 13) ^ v[0];
        v[0] = stem_rotate(v[0], 32);
        v[2] += v[3];
        v[3] = stem_rotate(v[3], 16) ^ v[2];
        v[0] += v[3];
        v[3] = stem_rotate(v[3], 21) ^ v[0];
        v[2] += v[1];
        v[1] = stem_rotate(v[1], 17) ^ v[2];
        v[2] = stem_rotate(v[2], 32);
    }
}

STEM_BROADCAST_INLINE stem_broadcast_key_t stem_broadcast_key(const stem_byte_t *key)
{
    return (stem_broadcast_key_t){{stem_little_endian(key, 8), stem_little_endian(key + 8, 8)}};
}

/* The tags of a frame whose sequence number and timestamp are at `stamp`. */
STEM_BROADCAST_INLINE stem_broadcast_tags_t stem_broadcast_tags(const stem_broadcast_key_t *key,
                                                                const stem_byte_t          *stamp)
{
    const stem_word_t words[2] = {
        stem_little_endian(stamp, 8),
        stem_little_endian(stamp + 8, 4) | (stem_word_t)BROADCAST_STAMP_LEN << 56,
    };
    stem_word_t v[4] = {
        key->half[0] ^ 0x736f6d6570736575ULL,
        key->half[1] ^ 0x646f72616e646f6dULL ^ 0xee,
        key->half[0] ^ 0x6c7967656e657261ULL,
        key->half[1] ^ 0x7465646279746573ULL,
    };
    STEM_UNROLL
    for (int i = 0; i < 2; i++) {
        v[3] ^= words[i];
        stem_sip_rounds(v, 2);
        v[0] ^= words[i];
    }
    stem_broadcast_tags_t tags;
    v[2] ^= 0xee;
    stem_sip_rounds(v, 4);
    tags.frame = v[0] ^ v[1] ^ v[2] ^ v[3];
    v[1] ^= 0xdd;
    stem_sip_rounds(v, 4);
    tags.answer = v[0] ^ v[1] ^ v[2] ^ v[3];
    return tags;
}

STEM_BROADCAST_INLINE void stem_put_tag(stem_byte_t *at, stem_word_t tag)
{
    STEM_UNROLL
    for (int i = 0; i < BROADCAST_TAG_LEN; i++) {
        at[i] = (stem_byte_t)(tag >> (8 * i));
    }
}

STEM_BROADCAST_INLINE int stem_has_tag(const stem_byte_t *at, stem_word_t tag)
{
    const stem_word_t mask = (1ULL << (8 * BROADCAST_TAG_LEN)) - 1;
    return stem_little_endian(at, BROADCAST_TAG_LEN) == (tag & mask);
}

#endif /* STEM_BROADCAST_H */
