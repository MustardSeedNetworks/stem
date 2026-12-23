/*
 * In-kernel reflection (ADR-0014 §3): an XDP program answers the reflector's
 * test frames with XDP_TX, so no frame makes a trip to userspace.
 *
 * The program (src/bpf/stem_xdp_reflect.bpf.c) mirrors the userspace worker
 * exactly: the AF_XDP redirect filter (stem_xsk_prog.h), then is_ito_packet,
 * get_ito_signature_type and reflect_netally_packet or
 * reflect_packet_with_mode (core.c). A differential fuzz target holds the two
 * to identical verdicts and bytes (tests/c/fuzz_xdp_reflect.c).
 *
 * The configuration and the counters below are its ABI with the loader
 * (src/reflector/xdp_reflect.c); the BPF target includes this file too.
 */

#ifndef STEM_XDP_REFLECT_H
#define STEM_XDP_REFLECT_H

#include <linux/types.h>

#include "stem_broadcast.h"
#include "stem_reflect_defs.h"

/* What the reflector's configuration says about matching and answering. The
 * program reads it from its .data.cfg map, which the loader fills before the
 * load (and a test may rewrite between runs). */
struct stem_xdp_reflect_cfg {
    __u8                 mac[6]; /* the interface's own address, for filter_dst_mac */
    __u8                 oui[3];
    __u8                 filter_dst_mac;
    __u8                 filter_oui;
    __u8                 software_checksum;
    __u8                 reflect_mode;      /* reflect_mode_t */
    __u8                 sig_filter;        /* sig_filter_t */
    __u16                port;              /* UDP destination port, host order, never 0 */
    __u8                 broadcast_session; /* answer this paired session's broadcast frames */
    __u8                 broadcast_peer[6];
    stem_broadcast_key_t broadcast_key;
    __u64                broadcast_until_ns; /* bpf_ktime_get_ns; no answer after it */
};

/* The program's counters: one per-CPU array entry each, so every increment is
 * its own map lookup. One value at a per-signature offset would be pointer
 * arithmetic that differs by path, which the verifier refuses without
 * CAP_PERFMON. The names mean what core.c's worker means by them: received
 * counts every frame the AF_XDP filter would have handed to a worker,
 * reflected every frame answered with XDP_TX. */
enum stem_xdp_counter {
    STEM_XDP_RECEIVED,
    STEM_XDP_REFLECTED,
    STEM_XDP_BYTES_RECEIVED,
    STEM_XDP_BYTES_REFLECTED,
    /* Frames the program could not answer in full (a checksum span longer
     * than it can sum), dropped rather than sent with a wrong checksum. */
    STEM_XDP_DROPPED,
    STEM_XDP_BYTES_BROADCAST, /* of the frames SIG_TYPE_BROADCAST counts */
    STEM_XDP_SIG_FIRST,       /* then one per sig_type_t */
};

#define STEM_XDP_COUNTERS (STEM_XDP_SIG_FIRST + SIG_TYPE_COUNT)

/* The counters summed over every CPU, as the loader reports them. */
struct stem_xdp_reflect_stats {
    __u64 received;
    __u64 reflected;
    __u64 bytes_received;
    __u64 bytes_reflected;
    __u64 dropped;
    __u64 bytes_broadcast;
    __u64 sig[SIG_TYPE_COUNT];
};

/* The longest UDP datagram the program checksums: sixteen 256-byte blocks and
 * a remainder below 256. An XDP frame without frags fits in one page, so every
 * frame the program can see is shorter. */
#define STEM_XDP_REFLECT_CSUM_BLOCK  256
#define STEM_XDP_REFLECT_CSUM_BLOCKS 16
#define STEM_XDP_REFLECT_MAX_CSUM_LEN \
    (STEM_XDP_REFLECT_CSUM_BLOCK * STEM_XDP_REFLECT_CSUM_BLOCKS + STEM_XDP_REFLECT_CSUM_BLOCK - 1)

#ifndef __bpf__

#include <stdbool.h>

#include "reflector.h"

struct stem_xdp_reflect;

/* Load the program with the reflector's `config`. On failure nothing is
 * loaded, the negated errno is returned and `fail` names the step. */
int stem_xdp_reflect_load(struct stem_xdp_reflect **out, const reflector_config_t *config,
                          stem_xdp_failure_t *fail);

/* Attach the loaded program to `ifindex`: native, then generic, or generic
 * only when `native` is false. The attachment is a BPF link, so the kernel
 * detaches the program when its descriptor closes. */
int stem_xdp_reflect_attach(struct stem_xdp_reflect *r, int ifindex, bool native,
                            stem_xdp_attach_t *attach, stem_xdp_failure_t *fail);

/* Replace the configuration of a loaded program. */
int stem_xdp_reflect_set_config(const struct stem_xdp_reflect *r, const reflector_config_t *config);

int stem_xdp_reflect_prog_fd(const struct stem_xdp_reflect *r);

/* The counters summed over every CPU, since the load or the last reset. */
int stem_xdp_reflect_read_stats(const struct stem_xdp_reflect *r,
                                struct stem_xdp_reflect_stats *out);
int stem_xdp_reflect_reset_stats(struct stem_xdp_reflect *r);

/* Detach and unload; NULL is allowed. */
void stem_xdp_reflect_close(struct stem_xdp_reflect *r);

#endif /* !__bpf__ */

#endif /* STEM_XDP_REFLECT_H */
