/*
 * integrity.c - compares the content of the frames that come back (stem_integrity.h)
 */

#include <string.h>

#include <arpa/inet.h>

#include "stem_integrity.h"
#include "stem_pattern.h"
#include "stem_signatures.h"

enum {
    PROTOCOL_AT = 23,
    PORTS_AT    = 34,
    PAYLOAD_AT  = 42,
    UDP         = 17
};

/* As rfc2544_payload_t */
enum {
    NUMBER_AT = RFC2544_SIG_LEN,
    TIME_AT   = NUMBER_AT + 4,
    STAMP_LEN = TIME_AT + 8
};
#define PATTERN_AT (2U * STAMP_LEN)

/* Half of the numbers after which the pattern's pieces come again */
#define NEAR (1U << 19)

static uint32_t differing_bits(const uint8_t *a, const uint8_t *b, uint32_t len)
{
    uint32_t bits = 0;
    for (uint32_t i = 0; i < len; i++) {
        bits += (uint32_t)__builtin_popcount((unsigned)(a[i] ^ b[i]));
    }
    return bits;
}

static uint32_t word_at(const uint8_t *data)
{
    uint32_t word;
    memcpy(&word, data, sizeof(word));
    return ntohl(word);
}

void integrity_fill(uint8_t *payload, uint32_t payload_len, uint32_t seq)
{
    const uint32_t len = payload_len - PATTERN_AT;
    memcpy(payload + STAMP_LEN, payload, STAMP_LEN);
    memcpy(payload + PATTERN_AT, pattern_piece(seq, len), len);
}

/* The rest of the traffic between the two ends, such as a paired session, has other ports. */
static bool is_of_this_trial(const integrity_tally_t *tally, const uint8_t *frame, uint32_t len)
{
    if (!frame || len < PAYLOAD_AT || frame[PROTOCOL_AT] != UDP) {
        return false;
    }
    const uint32_t ports = word_at(frame + PORTS_AT);
    return ports == ((uint32_t)tally->remote_port << 16 | tally->local_port) ||
           ports == ((uint32_t)tally->local_port << 16 | tally->remote_port);
}

static uint64_t time_of(const uint8_t *stamp)
{
    return (uint64_t)word_at(stamp + TIME_AT) << 32 | word_at(stamp + TIME_AT + 4);
}

static bool was_sent(const integrity_tally_t *tally, uint32_t seq)
{
    return (uint32_t)((uint32_t)tally->sent - 1 - seq) < tally->sent;
}

/* Of two numbers with the same piece of the pattern, one at most is this near to the last. */
static bool fits(const integrity_tally_t *tally, uint32_t seq)
{
    const uint32_t ahead  = seq - tally->newest;
    const uint32_t behind = tally->newest - seq;
    return was_sent(tally, seq) && (ahead < NEAR || behind < NEAR);
}

bool integrity_read(const integrity_tally_t *tally, const uint8_t *frame, uint32_t len,
                    integrity_frame_t *out)
{
    if (!is_of_this_trial(tally, frame, len)) {
        return false;
    }
    const uint8_t *first  = frame + PAYLOAD_AT;
    const uint8_t *second = first + STAMP_LEN;
    const uint32_t first_wrong =
        differing_bits(first, (const uint8_t *)RFC2544_SIGNATURE, NUMBER_AT);
    *out = (integrity_frame_t){.readable = false};
    if (len != PAYLOAD_AT + tally->payload_len) {
        /* A frame of the test before this one may be on its way still. */
        out->sent_ns = first_wrong == 0 && len >= PAYLOAD_AT + STAMP_LEN ? time_of(first) : 0;
        return out->sent_ns != 0;
    }
    const uint32_t second_wrong =
        differing_bits(second, (const uint8_t *)RFC2544_SIGNATURE, NUMBER_AT);
    const uint64_t times[] = {time_of(first), time_of(second)};
    if ((first_wrong == 0) != (second_wrong == 0)) {
        out->sent_ns = first_wrong == 0 ? times[0] : times[1];
    } else {
        out->sent_ns = times[0] > times[1] ? times[0] : times[1];
    }

    const uint32_t pattern_len = tally->payload_len - PATTERN_AT;
    const uint32_t other       = word_at(second + NUMBER_AT);
    out->seq                   = word_at(first + NUMBER_AT);
    uint32_t wrong             = pattern_wrong_bits(first + PATTERN_AT, pattern_len, out->seq);
    if (other == out->seq) {
        /* Both copies damaged in the same way: what else is wrong cannot be told. */
        out->numbered = was_sent(tally, out->seq);
        out->readable = out->numbered;
    } else {
        /* One copy is damaged, and the pattern shows which. Where it fits both, their places in
         * the trial do. A damaged number must not get into the window of those seen. */
        const uint32_t as_other = pattern_wrong_bits(first + PATTERN_AT, pattern_len, other);
        if (as_other < wrong || (as_other == wrong && !fits(tally, out->seq))) {
            wrong    = as_other;
            out->seq = other;
        }
        /* Half the bits are wrong at any place but the right one. */
        out->readable = wrong < pattern_len * 8 / 4;
        out->numbered = out->readable && fits(tally, out->seq);
    }
    out->wrong_bits = wrong + first_wrong + second_wrong +
                      differing_bits(first + NUMBER_AT, second + NUMBER_AT, STAMP_LEN - NUMBER_AT);
    return true;
}

port_count_t counted_between(port_count_t before, port_count_t after)
{
    if (!before.known || !after.known || after.frames < before.frames) {
        return (port_count_t){.known = false};
    }
    return (port_count_t){.known = true, .frames = after.frames - before.frames};
}

loss_verdict_t judge_loss(uint64_t missing, port_count_t own, uint64_t *lost)
{
    *lost = 0;
    if (missing == 0) {
        return LOSS_NONE;
    }
    if (!own.known) {
        return LOSS_CANNOT_TELL;
    }
    if (missing <= own.frames) {
        return LOSS_PERHAPS_HERE;
    }
    *lost = missing - own.frames;
    return LOSS_ON_THE_WAY;
}
