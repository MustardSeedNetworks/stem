/*
 * bench_reflect.c - packets-per-second microbenchmark for the reflect hot path
 *
 * stem exists to measure network performance, so a throughput regression in the
 * reflect path is a correctness regression. Nothing else in the suite measures
 * per-packet cost: tests/c/ covers behaviour, tests/load/ drives the HTTP API,
 * and the sanitizer targets cover memory safety. Each case is a whole call of
 * reflect_frame(), which the worker makes for every frame it receives.
 *
 * Output is one machine-readable record per case on stdout:
 *
 *     BENCH <case-name> <packets-per-second>
 *
 * scripts/bench-compare.sh runs this for two builds on the same machine and
 * compares the rates. Absolute numbers are not meaningful across runners --
 * they vary with CPU model, frequency scaling and noisy neighbours -- so
 * nothing here is compared against a recorded constant.
 *
 * Copyright (c) 2025 Mustard Seed Networks. All rights reserved.
 */

#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <time.h>

#include "reflector.h"

/* A full-size-ish frame keeps the per-packet cost dominated by header work
 * rather than by the memcpy of a jumbo payload. */
#define FRAME_LEN   128
#define IPV4_OFFSET 14
#define UDP_OFFSET  34

/* Iterations per repeat, and repeats per case. The best (fastest) repeat is
 * reported: on a shared runner the slow repeats are noise from other tenants,
 * and the floor is the most stable estimator of the code's own cost. */
#define ITERATIONS 1000000
#define REPEATS    7

static uint64_t now_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

/* Both ends have the same addresses and ports, so an answer is a frame that the
 * reflector answers again. */
static const uint8_t mac[6]  = {0x00, 0xc0, 0x17, 0x57, 0x01, 0x7c};
static const uint8_t ip[4]   = {10, 44, 40, 23};
static const uint8_t port[2] = {0x0f, 0x02};
static const uint8_t vlan[4] = {0x81, 0x00, 0xa0, 0x64};

static void build_frame(uint8_t frame[FRAME_LEN], const char *signature, size_t len, size_t offset)
{
    memset(frame, 0, FRAME_LEN);
    memcpy(frame, mac, sizeof(mac));
    memcpy(frame + 6, mac, sizeof(mac));
    frame[12]              = 0x08; /* IPv4 */
    frame[IPV4_OFFSET]     = 0x45; /* v4, IHL 5 */
    frame[IPV4_OFFSET + 3] = FRAME_LEN - IPV4_OFFSET;
    frame[IPV4_OFFSET + 8] = 64;   /* TTL */
    frame[IPV4_OFFSET + 9] = 17;   /* UDP */
    memcpy(frame + IPV4_OFFSET + 12, ip, sizeof(ip));
    memcpy(frame + IPV4_OFFSET + 16, ip, sizeof(ip));
    memcpy(frame + UDP_OFFSET, port, sizeof(port));
    memcpy(frame + UDP_OFFSET + 2, port, sizeof(port));
    frame[UDP_OFFSET + 5] = FRAME_LEN - UDP_OFFSET;
    memcpy(frame + UDP_OFFSET + UDP_HDR_LEN + offset, signature, len);
}

/*
 * Runs one case REPEATS times and reports the best packets-per-second.
 *
 * The frame is rebuilt from `seed` before each repeat so every repeat does
 * identical work regardless of what the previous one wrote into the buffer.
 * False is a case that did not measure what it says.
 */
static bool run_case(const char *name, const uint8_t *seed, uint32_t len,
                     const reflector_config_t *config)
{
    double   best_pps = 0.0;
    uint64_t sink     = 0;
    uint64_t answered = 0;

    for (int r = 0; r < REPEATS; r++) {
        uint8_t    frame[FRAME_LEN + VLAN_HDR_LEN];
        sig_type_t type;
        memcpy(frame, seed, len);

        const uint64_t start = now_ns();
        for (int i = 0; i < ITERATIONS; i++) {
            answered += reflect_frame(frame, len, config, &type);
        }
        const uint64_t elapsed = now_ns() - start;

        /* Consume the reflected frame so the optimiser cannot treat the loop
         * as dead. Done after the timer stops, so it is not measured. */
        for (uint32_t b = 0; b < len; b++) {
            sink += frame[b];
        }

        /* A zero-duration repeat would mean the loop was optimised away; treat
         * it as a failed measurement rather than dividing by zero. */
        if (elapsed == 0) {
            continue;
        }
        const double pps = (double)ITERATIONS * 1e9 / (double)elapsed;
        if (pps > best_pps) {
            best_pps = pps;
        }
    }

    /* A frame that is turned away costs less, and would hide a slower answer. */
    if (answered != (uint64_t)REPEATS * ITERATIONS) {
        fprintf(stderr, "%s: only %llu frames were answered\n", name, (unsigned long long)answered);
        return false;
    }
    printf("BENCH %s %.0f\n", name, best_pps);
    /* sink is folded into stderr rather than stdout so it cannot disturb the
     * machine-readable records, while still being observably used. */
    if (sink == 0) {
        fprintf(stderr, "%s: reflected frame summed to zero\n", name);
    }
    return true;
}

int main(void)
{
    uint8_t test[FRAME_LEN];
    uint8_t probe[FRAME_LEN];
    uint8_t tagged[FRAME_LEN + VLAN_HDR_LEN];

    build_frame(test, RFC2544_SIGNATURE, RFC2544_SIG_LEN, 0);
    build_frame(probe, ITO_SIG_PROBEOT, ITO_SIG_LEN, ITO_SIG_OFFSET);
    memcpy(tagged, test, ETH_TYPE_OFFSET);
    memcpy(tagged + ETH_TYPE_OFFSET, vlan, sizeof(vlan));
    memcpy(tagged + ETH_TYPE_OFFSET + sizeof(vlan), test + ETH_TYPE_OFFSET,
           FRAME_LEN - ETH_TYPE_OFFSET);

    reflector_config_t config = {.ito_port     = (uint16_t)(port[0] << 8 | port[1]),
                                 .sig_filter   = SIG_FILTER_ALL,
                                 .reflect_mode = REFLECT_MODE_ALL};
    memcpy(config.mac, mac, sizeof(mac));

    bool measured = run_case("frame_all", test, FRAME_LEN, &config);
    measured      = run_case("frame_all_vlan", tagged, sizeof(tagged), &config) && measured;
    measured      = run_case("frame_all_probeot", probe, FRAME_LEN, &config) && measured;
    config.software_checksum = true;
    measured                 = run_case("frame_all_csum", test, FRAME_LEN, &config) && measured;
    config.software_checksum = false;
    config.reflect_mode      = REFLECT_MODE_MAC_IP;
    measured                 = run_case("frame_mac_ip", test, FRAME_LEN, &config) && measured;
    config.reflect_mode      = REFLECT_MODE_MAC;
    measured                 = run_case("frame_mac", test, FRAME_LEN, &config) && measured;
    return measured ? 0 : 1;
}
