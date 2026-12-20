/*
 * fuzz_xdp_reflect.c - differential libFuzzer target: the in-kernel reflection
 * program against the userspace worker (ADR-0014 Tests).
 *
 *     make c-fuzz-xdp          # needs CAP_BPF and CAP_NET_ADMIN
 *
 * Each input is two configuration bytes and a frame. The frame goes through
 * the userspace path (the AF_XDP filter, then reflect_frame) and through the
 * program under BPF_PROG_TEST_RUN, and the two must return the same verdict
 * and leave the same bytes. A difference aborts, which libFuzzer reports as a
 * crash with the input saved.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "xdp_reflect_oracle.h"

static struct stem_xdp_reflect *prog;

int LLVMFuzzerInitialize(int *argc, char ***argv)
{
    (void)argc;
    (void)argv;
    reflector_config_t c = {.ito_port = ITO_UDP_PORT};
    stem_xdp_failure_t fail;
    int                rc = stem_xdp_reflect_load(&prog, &c, &fail);
    if (rc != 0) {
        /* A fuzzer that runs nothing must not pass as one that found nothing. */
        fprintf(stderr,
                "fuzz_xdp_reflect: the program did not load (errno %d); it needs CAP_BPF and "
                "CAP_NET_ADMIN\n",
                -rc);
        abort();
    }
    return 0;
}

int LLVMFuzzerTestOneInput(const uint8_t *data, size_t size)
{
    if (size < 2 + ORACLE_MIN_FRAME || size > 2 + ORACLE_MAX_FRAME) {
        return 0;
    }
    const uint8_t  control = data[0];
    const uint8_t  flags   = data[1];
    const uint32_t len     = (uint32_t)(size - 2);

    reflector_config_t c = {.ito_port          = ITO_UDP_PORT,
                            .reflect_mode      = (reflect_mode_t)(control % 3),
                            .sig_filter        = (sig_filter_t)((control >> 2) % 9),
                            .software_checksum = (control & 0x40) != 0,
                            .filter_dst_mac    = (control & 0x80) != 0,
                            .filter_oui        = (flags & 0x01) != 0,
                            .oui = {NETALLY_OUI_BYTE0, NETALLY_OUI_BYTE1, NETALLY_OUI_BYTE2}};
    memcpy(c.mac, "\x02\x00\x00\x00\x00\x01", 6);
    if (stem_xdp_reflect_set_config(prog, &c) != 0) {
        abort();
    }

    /* Exactly sized, so the userspace path's reads and writes stay under ASAN. */
    uint8_t *user = malloc(len);
    if (!user) {
        return 0;
    }
    memcpy(user, data + 2, len);
    int uv = oracle_userspace(user, len, &c);

    static uint8_t out[ORACLE_MAX_FRAME];
    uint32_t       out_len = 0;
    int            kv = oracle_kernel(stem_xdp_reflect_prog_fd(prog), data + 2, len, out, &out_len);
    if (kv < 0) {
        fprintf(stderr, "BPF_PROG_TEST_RUN failed: errno %d\n", -kv);
        abort();
    }
    if (kv != uv || out_len != len || memcmp(out, user, len) != 0) {
        fprintf(stderr, "verdict kernel %d userspace %d, length %u/%u\n", kv, uv, out_len, len);
        abort();
    }
    free(user);
    return 0;
}
