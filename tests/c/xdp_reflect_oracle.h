/*
 * xdp_reflect_oracle.h - run one frame through the userspace reflector and
 * through the in-kernel program, for test_xdp_reflect.c and
 * fuzz_xdp_reflect.c.
 *
 * The userspace side is what an AF_XDP worker does: the redirect filter of
 * stem_xsk_prog.h hands it the frame, and reflect_frame (packet.c) answers it
 * or not. The kernel side is BPF_PROG_TEST_RUN of the embedded program, which
 * needs CAP_BPF and CAP_NET_ADMIN.
 */

#ifndef XDP_REFLECT_ORACLE_H
#define XDP_REFLECT_ORACLE_H

#include <errno.h>
#include <stdint.h>
#include <string.h>

#include <linux/bpf.h>
#include <netinet/in.h>

#include <bpf/bpf.h>
#include <bpf/libbpf.h>

#include "reflector.h"
#include "stem_xdp_reflect.h"

/* BPF_PROG_TEST_RUN takes an XDP frame of at least an Ethernet header and at
 * most a page less the headroom and the skb_shared_info tail. */
#define ORACLE_MIN_FRAME 14
#define ORACLE_MAX_FRAME 3456

/* stem_xsk_prog.h's filter: unfragmented IPv4 UDP, 20-byte header, to `port`, with
 * at most one VLAN tag, to `mac` or a group address. */
static inline bool oracle_xsk_filter_accepts(const uint8_t *f, uint32_t len, uint16_t port,
                                             const uint8_t *mac)
{
    if ((f[0] & 0x01) == 0 && memcmp(f, mac, 6) != 0) {
        return false;
    }
    if (len >= 46 && ((f[12] == 0x81 && f[13] == 0x00) || (f[12] == 0x88 && f[13] == 0xa8))) {
        f += 4;
        len -= 4;
    }
    return len >= 42 && f[12] == 0x08 && f[13] == 0x00 && f[14] == 0x45 && f[23] == IPPROTO_UDP &&
           (((f[20] << 8) | f[21]) & 0x1fff) == 0 && ((f[36] << 8) | f[37]) == port;
}

/* The worker's verdict in XDP terms; the frame is reflected in place on TX. */
static inline int oracle_userspace(uint8_t *frame, uint32_t len, const reflector_config_t *config)
{
    if (!oracle_xsk_filter_accepts(frame, len, config->ito_port, config->mac)) {
        return XDP_PASS;
    }
    sig_type_t type;
    return reflect_frame(frame, len, config, &type) ? XDP_TX : XDP_DROP;
}

/* The program's verdict, with the frame as it left it in `out` (at least
 * ORACLE_MAX_FRAME bytes). A negative value is the run's errno. */
static inline int oracle_kernel(int prog_fd, const uint8_t *in, uint32_t len, uint8_t *out,
                                uint32_t *out_len)
{
    struct bpf_test_run_opts opts = {.sz            = sizeof(opts),
                                     .data_in       = in,
                                     .data_size_in  = len,
                                     .data_out      = out,
                                     .data_size_out = ORACLE_MAX_FRAME,
                                     .repeat        = 1};
    int                      err  = bpf_prog_test_run_opts(prog_fd, &opts);
    if (err) {
        return err < 0 ? err : -errno;
    }
    *out_len = opts.data_size_out;
    return (int)opts.retval;
}

#endif /* XDP_REFLECT_ORACLE_H */
