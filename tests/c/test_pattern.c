/*
 * test_pattern.c - the known content of a test's frames is the pattern it is said to be
 *
 * A receiver can only call a bit wrong if both ends agree on every bit. The first tests hold
 * the pattern to what O.150 clause 5.6 says of it, not to this code's own output; the others
 * hold the count of wrong bits to a number that the test put in.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <stdint.h>

#include "../../include/stem_pattern.h"
#include "test_framework.h"

#define PATTERN_BITS ((1U << 23) - 1)

/* Bit n of the pattern: pieces of one byte are its bytes in order. */
static uint32_t bit(uint32_t n)
{
    return *pattern_piece(n / 8, 1) >> (7 - n % 8) & 1;
}

/* Inverted on its way out, so the sum of the 18th and 23rd stage is inverted too. */
TEST(each_bit_follows_from_the_18th_and_23rd_before_it)
{
    uint32_t wrong = 0;
    for (uint32_t n = 23; n < PATTERN_BITS; n++) {
        wrong += bit(n) != (bit(n - 18) ^ bit(n - 23) ^ 1);
    }
    ASSERT_EQ(0, wrong);
}

/* A shift register that repeats sooner would not pass every state once. */
TEST(the_pattern_has_its_full_length)
{
    uint32_t ones           = 0;
    uint32_t zeros_in_a_row = 0;
    uint32_t longest        = 0;
    for (uint32_t n = 0; n < PATTERN_BITS; n++) {
        ones += bit(n);
        zeros_in_a_row = bit(n) ? 0 : zeros_in_a_row + 1;
        longest        = zeros_in_a_row > longest ? zeros_in_a_row : longest;
    }
    ASSERT_EQ((1U << 22) - 1, ones);
    ASSERT_EQ(23, longest);
}

TEST(a_piece_starts_right_after_the_one_before_it)
{
    const uint8_t *first = pattern_piece(0, 1447);
    ASSERT_EQ(0, memcmp(first + 1447, pattern_piece(1, 1447), 1447));
    /* One byte is left out where the length is even. */
    ASSERT_EQ(0, memcmp(first + 5 * 1449, pattern_piece(5, 1448), 1448));
}

/* A frame's number is damaged one bit at a time, and lengths are often powers of two. */
TEST(no_two_numbers_in_a_million_have_the_same_piece)
{
    static const uint32_t lengths[] = {36, 1024, 4096, 8192};
    for (size_t i = 0; i < 4; i++) {
        for (uint32_t bit = 0; bit < 20; bit++) {
            ASSERT(pattern_piece(12, lengths[i]) != pattern_piece(12 ^ 1U << bit, lengths[i]));
        }
    }
}

/* The last place a piece can start leaves room for the longest one. */
TEST(the_highest_numbers_stay_inside_the_pattern)
{
    uint8_t frame[PATTERN_MAX_PIECE];
    memcpy(frame, pattern_piece((1U << 20) - 1, 1), sizeof(frame));
    ASSERT_EQ(0, memcmp(frame, pattern_piece((1U << 20) - 1, 1), sizeof(frame)));
    memcpy(frame, pattern_piece(UINT32_MAX, PATTERN_MAX_PIECE), sizeof(frame));
    ASSERT_EQ(0, pattern_wrong_bits(frame, sizeof(frame), UINT32_MAX));
}

TEST(wrong_bits_are_counted_one_by_one)
{
    uint8_t frame[1448];
    memcpy(frame, pattern_piece(77, sizeof(frame)), sizeof(frame));
    ASSERT_EQ(0, pattern_wrong_bits(frame, sizeof(frame), 77));

    frame[0] ^= 0x80;
    ASSERT_EQ(1, pattern_wrong_bits(frame, sizeof(frame), 77));
    frame[700] ^= 0xff;
    frame[1447] ^= 0x01;
    ASSERT_EQ(10, pattern_wrong_bits(frame, sizeof(frame), 77));
}

/* What another frame carried is no small damage: about half of the bits differ. */
TEST(another_frames_content_does_not_pass)
{
    const uint32_t wrong = pattern_wrong_bits(pattern_piece(8, 1448), 1448, 9);
    ASSERT(wrong > 1448 * 3 && wrong < 1448 * 5);
}

TEST(a_frame_without_room_has_nothing_wrong)
{
    ASSERT_EQ(0, pattern_wrong_bits(pattern_piece(3, 0), 0, 3));
}

int main(void)
{
    pattern_prepare();
    TEST_SUITE("Known content of the frames");
    RUN_TEST(each_bit_follows_from_the_18th_and_23rd_before_it);
    RUN_TEST(the_pattern_has_its_full_length);
    RUN_TEST(a_piece_starts_right_after_the_one_before_it);
    RUN_TEST(no_two_numbers_in_a_million_have_the_same_piece);
    RUN_TEST(the_highest_numbers_stay_inside_the_pattern);
    RUN_TEST(wrong_bits_are_counted_one_by_one);
    RUN_TEST(another_frames_content_does_not_pass);
    RUN_TEST(a_frame_without_room_has_nothing_wrong);
    TEST_SUMMARY();

    return TEST_EXIT_STATUS();
}
