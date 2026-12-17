/*
 * test_reflector_worker.c - where a reflector worker runs, and the checksum it
 * completes for a same-host sender.
 *
 * The old placement asked every single-worker reflector for CPU 0 and ignored
 * the result; the lab's site 2 worker sat on its host's busiest CPU and site
 * 1's pin failed silently (ADR-0014). And a sender on the same host hands its
 * frame to a veth with only the pseudo-header checksum filled in: reflected
 * as-is, every reply was dropped by the receiver as corrupt.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <stdint.h>
#include <string.h>

#include <arpa/inet.h>

#include "reflector.h"
#include "test_framework.h"

#define FRAME_LEN   80
#define IPV4_OFFSET 14
#define UDP_OFFSET  34
#define UDP_LEN     (FRAME_LEN - UDP_OFFSET)

typedef struct {
    const char *name;
    int         allowed[8];
    int         allowed_count;
    int         worker_id;
    int         num_workers;
    int         want;
} placement_case_t;

static const placement_case_t placement_cases[] = {
    {"one worker is never pinned", {0, 1, 2, 3}, 4, 0, 1, -1},
    {"one worker in a container cpuset is never pinned", {1, 5}, 2, 0, 1, -1},
    {"CPU 0 is used last", {0, 1, 2, 3}, 4, 0, 2, 1},
    {"workers get distinct CPUs", {0, 1, 2, 3}, 4, 1, 2, 2},
    {"CPU 0 when the others are taken", {0, 1, 2, 3}, 4, 3, 4, 0},
    {"more workers than CPUs wrap", {1, 5}, 2, 2, 3, 1},
    {"only CPU 0 allowed", {0}, 1, 1, 2, 0},
    {"empty mask leaves placement alone", {0}, 0, 0, 2, -1},
};

TEST(worker_placement)
{
    for (size_t i = 0; i < sizeof(placement_cases) / sizeof(placement_cases[0]); i++) {
        const placement_case_t *tc = &placement_cases[i];
        cpu_set_t               allowed;
        CPU_ZERO(&allowed);
        for (int c = 0; c < tc->allowed_count; c++) {
            CPU_SET(tc->allowed[c], &allowed);
        }
        int got = pick_worker_cpu(&allowed, tc->worker_id, tc->num_workers);
        if (got != tc->want) {
            printf("    case '%s': got %d, want %d\n", tc->name, got, tc->want);
        }
        ASSERT_EQ(tc->want, got);
    }
}

/* RFC 1071 sum over the UDP pseudo-header and datagram, independent of the
 * reflector's own helper. */
static uint16_t reference_udp_checksum(const uint8_t *frame)
{
    uint32_t sum = 0;
    for (int i = 0; i < 8; i += 2) {
        sum += (uint32_t)(frame[IPV4_OFFSET + 12 + i] << 8 | frame[IPV4_OFFSET + 13 + i]);
    }
    sum += IPPROTO_UDP + UDP_LEN;
    for (int i = 0; i < UDP_LEN; i += 2) {
        if (i == 6) {
            continue;
        }
        sum += (uint32_t)(frame[UDP_OFFSET + i] << 8 | frame[UDP_OFFSET + i + 1]);
    }
    while (sum >> 16) {
        sum = (sum & 0xFFFF) + (sum >> 16);
    }
    uint16_t checksum = (uint16_t)~sum;
    return checksum == 0 ? 0xFFFF : checksum;
}

static void build_frame(uint8_t frame[FRAME_LEN])
{
    memset(frame, 0, FRAME_LEN);
    frame[12]               = 0x08;
    frame[13]               = 0x00;
    frame[IPV4_OFFSET]      = 0x45;
    frame[IPV4_OFFSET + 2]  = 0;
    frame[IPV4_OFFSET + 3]  = FRAME_LEN - IPV4_OFFSET;
    frame[IPV4_OFFSET + 9]  = IPPROTO_UDP;
    frame[IPV4_OFFSET + 12] = 10;
    frame[IPV4_OFFSET + 13] = 44;
    frame[IPV4_OFFSET + 14] = 40;
    frame[IPV4_OFFSET + 15] = 21;
    frame[IPV4_OFFSET + 16] = 10;
    frame[IPV4_OFFSET + 17] = 44;
    frame[IPV4_OFFSET + 18] = 40;
    frame[IPV4_OFFSET + 19] = 23;
    frame[UDP_OFFSET]       = 0x0f;
    frame[UDP_OFFSET + 1]   = 0x02;
    frame[UDP_OFFSET + 2]   = 0x0f;
    frame[UDP_OFFSET + 3]   = 0x02;
    frame[UDP_OFFSET + 5]   = UDP_LEN;
    memcpy(frame + UDP_OFFSET + UDP_HDR_LEN + ITO_SIG_OFFSET, "PROBEOT", ITO_SIG_LEN);
    for (int i = UDP_OFFSET + UDP_HDR_LEN + ITO_SIG_OFFSET + ITO_SIG_LEN; i < FRAME_LEN; i++) {
        frame[i] = (uint8_t)(i * 7);
    }
}

TEST(partial_checksum_completed)
{
    uint8_t frame[FRAME_LEN];
    build_frame(frame);
    /* What a same-host sender leaves: only a partial (pseudo-header) value. */
    frame[UDP_OFFSET + 6] = 0x12;
    frame[UDP_OFFSET + 7] = 0x34;

    reflect_netally_packet(frame, sizeof(frame), REFLECT_MODE_ALL);
    complete_udp_checksum(frame, sizeof(frame));

    uint16_t got = (uint16_t)(frame[UDP_OFFSET + 6] << 8 | frame[UDP_OFFSET + 7]);
    ASSERT_EQ(reference_udp_checksum(frame), got);
}

TEST(non_udp_left_alone)
{
    uint8_t frame[FRAME_LEN];
    build_frame(frame);
    frame[IPV4_OFFSET + 9] = 6; /* TCP */
    uint8_t before[FRAME_LEN];
    memcpy(before, frame, sizeof(before));
    complete_udp_checksum(frame, sizeof(frame));
    ASSERT_MEM_EQ(before, frame, FRAME_LEN);
}

TEST(udp_length_past_frame_left_alone)
{
    uint8_t frame[FRAME_LEN];
    build_frame(frame);
    frame[UDP_OFFSET + 4] = 0x01; /* claims 256+ bytes */
    uint8_t before[FRAME_LEN];
    memcpy(before, frame, sizeof(before));
    complete_udp_checksum(frame, sizeof(frame));
    ASSERT_MEM_EQ(before, frame, FRAME_LEN);
}

TEST(short_frame_left_alone)
{
    uint8_t frame[FRAME_LEN];
    build_frame(frame);
    uint8_t before[FRAME_LEN];
    memcpy(before, frame, sizeof(before));
    complete_udp_checksum(frame, UDP_OFFSET + 4);
    ASSERT_MEM_EQ(before, frame, FRAME_LEN);
}

int main(void)
{
    TEST_SUITE("Reflector worker placement and checksum completion");
    RUN_TEST(worker_placement);
    RUN_TEST(partial_checksum_completed);
    RUN_TEST(non_udp_left_alone);
    RUN_TEST(udp_length_past_frame_left_alone);
    RUN_TEST(short_frame_left_alone);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
