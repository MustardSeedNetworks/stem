// SPDX-License-Identifier: BUSL-1.1
/*
 * The reflector's in-kernel answer path (ADR-0014 §3): match a test frame,
 * swap its addresses in place and send it back out with XDP_TX, in the NAPI
 * poll that received it.
 *
 * Every decision mirrors the userspace worker, step for step, so a frame gets
 * the same verdict and the same bytes on either path:
 *
 *  - the AF_XDP redirect filter (stem_xsk_prog.h) picks the reflector's
 *    frames: unfragmented IPv4 UDP with a 20-byte header, to the port, with
 *    at most one VLAN tag, which stays in place. Everything else, IPv6
 *    included, passes to the stack: no worker ever sees those frames.
 *  - is_ito_packet (packet.c) decides whether to answer. A frame on the port
 *    that it rejects is dropped, as the worker drops it.
 *  - get_ito_signature_type picks the statistics bucket and the NetAlly
 *    path: reflect_netally_packet (netally.c) flips the TOS bit and forces
 *    the checksums; the rest go through reflect_packet_with_mode with the
 *    configured software_checksum.
 *  - Checksums are recomputed in full, as packet.c does, not updated
 *    incrementally: the two agree only on frames whose checksums were
 *    already right, and the worker writes a correct checksum on every frame.
 *
 * The license string is not GPL, so only helpers open to every program are
 * used. The program needs CAP_BPF and CAP_NET_ADMIN, not CAP_PERFMON: its only
 * pointer comparisons are packet bounds checks.
 */

#include "stem_xdp_reflect.h"

#include <linux/bpf.h>
#include <linux/if_ether.h>
#include <linux/in.h>
#include <linux/ip.h>
#include <linux/udp.h>

#include <bpf/bpf_endian.h>
#include <bpf/bpf_helpers.h>

/* Offsets in a frame the redirect filter accepted: a 20-byte IPv4 header. They
 * count from `l3`, which is the frame's start, or VLAN_LEN past it when a VLAN
 * tag moved everything after the addresses. */
#define IP_OFF      ETH_HLEN
#define UDP_OFF     (IP_OFF + 20)
#define PAYLOAD_OFF (UDP_OFF + 8)

#define VLAN_LEN 4

#define IPV4_NO_OPTIONS 0x45
#define IP_FRAG_OFFSET  0x1fff
#define IP_MORE_FRAGS   0x2000
#define CSUM_EMPTY      0xffff

struct stem_xdp_reflect_cfg cfg SEC(".data.cfg");

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, STEM_XDP_COUNTERS);
    __type(key, __u32);
    __type(value, __u64);
} stem_reflect_counters SEC(".maps");

static __always_inline void count(__u32 counter, __u64 n)
{
    __u64 *value = bpf_map_lookup_elem(&stem_reflect_counters, &counter);
    if (value) {
        *value += n;
    }
}

static __always_inline bool bytes_equal(const __u8 *p, const char *sig, int len)
{
#pragma unroll
    for (int i = 0; i < len; i++) {
        if (p[i] != (__u8)sig[i]) {
            return false;
        }
    }
    return true;
}

/* A signature is compared without its terminator, as packet.c's memcmp does. */
#define MATCH(p, sig) bytes_equal((p), (sig), sizeof(sig) - 1)

static __always_inline bool is_test_master_signature(const __u8 *sig)
{
#define MATCH_SIGNATURE(s) \
    if (MATCH(sig, s)) {   \
        return true;       \
    }
    STEM_TEST_SIGNATURES(MATCH_SIGNATURE)
#undef MATCH_SIGNATURE
    return false;
}

/* is_ito_packet's signature decision, for the configured filter. */
static __always_inline bool signature_matches(const __u8 *ito_sig, const __u8 *custom_sig,
                                              __u8 filter)
{
    bool any_ito = filter == SIG_FILTER_ALL || filter == SIG_FILTER_ITO;
    if (any_ito || filter == SIG_FILTER_PROBEOT || filter == SIG_FILTER_DATAOT ||
        filter == SIG_FILTER_LATENCY) {
        bool matches = (any_ito || filter == SIG_FILTER_PROBEOT) && MATCH(ito_sig, ITO_SIG_PROBEOT);
        matches =
            matches || ((any_ito || filter == SIG_FILTER_DATAOT) && MATCH(ito_sig, ITO_SIG_DATAOT));
        matches = matches ||
                  ((any_ito || filter == SIG_FILTER_LATENCY) && MATCH(ito_sig, ITO_SIG_LATENCY));
        if (matches) {
            return true;
        }
    }
    bool custom = filter == SIG_FILTER_ALL || filter == SIG_FILTER_CUSTOM;
    if (custom && is_test_master_signature(custom_sig)) {
        return true;
    }
    if (filter == SIG_FILTER_RFC2544 && MATCH(custom_sig, RFC2544_SIGNATURE)) {
        return true;
    }
    if (filter == SIG_FILTER_Y1564 && MATCH(custom_sig, Y1564_SIGNATURE)) {
        return true;
    }
    return (custom || filter == SIG_FILTER_MSN) && MATCH(custom_sig, CUSTOM_SIG_MSN);
}

/* get_ito_signature_type. */
static __always_inline sig_type_t signature_type(const __u8 *ito_sig, const __u8 *custom_sig)
{
    if (MATCH(ito_sig, ITO_SIG_PROBEOT)) {
        return SIG_TYPE_PROBEOT;
    }
    if (MATCH(ito_sig, ITO_SIG_DATAOT)) {
        return SIG_TYPE_DATAOT;
    }
    if (MATCH(ito_sig, ITO_SIG_LATENCY)) {
        return SIG_TYPE_LATENCY;
    }
    if (MATCH(custom_sig, RFC2544_SIGNATURE)) {
        return SIG_TYPE_RFC2544;
    }
    if (MATCH(custom_sig, Y1564_SIGNATURE)) {
        return SIG_TYPE_Y1564;
    }
    if (MATCH(custom_sig, CUSTOM_SIG_MSN)) {
        return SIG_TYPE_MSN;
    }
    return SIG_TYPE_UNKNOWN;
}

/* The ones' complement sum of 16-bit words, folded. Words are summed in
 * memory order, which gives the same bytes as packet.c's host-order sum. */
static __always_inline __u16 csum_fold(__u64 sum)
{
#pragma unroll
    for (int i = 0; i < 4; i++) {
        sum = (sum & 0xffff) + (sum >> 16);
    }
    return (__u16)sum;
}

static __always_inline void ipv4_checksum(struct iphdr *ip)
{
    const __u16 *word = (const __u16 *)ip;
    __u64        sum  = 0;

    ip->check = 0;
#pragma unroll
    for (int i = 0; i < (int)(sizeof(*ip) / sizeof(*word)); i++) {
        sum += word[i];
    }
    ip->check = (__u16)~csum_fold(sum);
}

/* Sum `len` bytes from `p` with bpf_csum_diff when they lie within the frame.
 * `len` must be a multiple of 4 and a constant. */
#define CSUM_SPAN(p, end, len, sum)                                  \
    do {                                                             \
        if ((p) + (len) > (end)) {                                   \
            return false;                                            \
        }                                                            \
        (sum) += (__u32)bpf_csum_diff(NULL, 0, (void *)(p), len, 0); \
        (p) += (len);                                                \
    } while (0)

/* packet.c's calculate_udp_checksum over the first `udp_len` bytes of the
 * datagram, which the caller has checked lie within the frame. False only if
 * the verifier's view of the bounds disagrees, which cannot happen. */
static __always_inline bool udp_checksum(const struct iphdr *ip, struct udphdr *udp,
                                         const __u8 *end, __u32 udp_len)
{
    const __u8 *p   = (const __u8 *)udp;
    __u64       sum = (ip->saddr & 0xffff) + (ip->saddr >> 16) + (ip->daddr & 0xffff) +
                (ip->daddr >> 16) + bpf_htons(IPPROTO_UDP) + bpf_htons((__u16)udp_len);

    udp->check   = 0;
    __u32 blocks = udp_len / STEM_XDP_REFLECT_CSUM_BLOCK;
    for (__u32 i = 0; i < STEM_XDP_REFLECT_CSUM_BLOCKS && i < blocks; i++) {
        CSUM_SPAN(p, end, STEM_XDP_REFLECT_CSUM_BLOCK, sum);
    }
    __u32 rest = udp_len % STEM_XDP_REFLECT_CSUM_BLOCK;
    if (rest & 128) {
        CSUM_SPAN(p, end, 128, sum);
    }
    if (rest & 64) {
        CSUM_SPAN(p, end, 64, sum);
    }
    if (rest & 32) {
        CSUM_SPAN(p, end, 32, sum);
    }
    if (rest & 16) {
        CSUM_SPAN(p, end, 16, sum);
    }
    if (rest & 8) {
        CSUM_SPAN(p, end, 8, sum);
    }
    if (rest & 4) {
        CSUM_SPAN(p, end, 4, sum);
    }
    if (rest & 2) {
        if (p + 2 > end) {
            return false;
        }
        sum += *(const __u16 *)p;
        p += 2;
    }
    if (rest & 1) {
        if (p + 1 > end) {
            return false;
        }
        /* packet.c adds the odd byte as the high byte of a word. */
        sum += bpf_htons((__u16)(*p << 8));
    }

    __u16 check = (__u16)~csum_fold(sum);
    udp->check  = check == 0 ? CSUM_EMPTY : check;
    return true;
}

static __always_inline void swap_bytes(__u8 *a, __u8 *b, int len)
{
#pragma unroll
    for (int i = 0; i < len; i++) {
        __u8 t = a[i];
        a[i]   = b[i];
        b[i]   = t;
    }
}

/* answer_broadcast, packet.c. The caller checked the port and the headers. */
static __always_inline bool answer_broadcast(struct ethhdr *eth, struct iphdr *ip,
                                             struct udphdr *udp, __u8 *l3, const __u8 *end)
{
    __u8 *payload = l3 + PAYLOAD_OFF;
    if (payload + BROADCAST_MIN_PAYLOAD > end || (ip->frag_off & bpf_htons(IP_MORE_FRAGS)) != 0) {
        return false;
    }
#pragma unroll
    for (int i = 0; i < ETH_ALEN; i++) {
        if (eth->h_dest[i] != 0xff) {
            return false;
        }
    }
    if (!bytes_equal(eth->h_source, (const char *)cfg.broadcast_peer, ETH_ALEN) ||
        !MATCH(payload, BROADCAST_SIGNATURE)) {
        return false;
    }
    const stem_broadcast_key_t  key  = cfg.broadcast_key;
    const stem_broadcast_tags_t tags = stem_broadcast_tags(&key, payload + BROADCAST_STAMP_OFFSET);
    if (!stem_has_tag(payload + BROADCAST_TAG_OFFSET, tags.frame) ||
        bpf_ktime_get_ns() >= cfg.broadcast_until_ns) {
        return false;
    }

#pragma unroll
    for (int i = 0; i < ETH_ALEN; i++) {
        eth->h_dest[i]   = cfg.broadcast_peer[i];
        eth->h_source[i] = cfg.mac[i];
    }
    swap_bytes((__u8 *)&ip->saddr, (__u8 *)&ip->daddr, sizeof(ip->saddr));
    swap_bytes((__u8 *)&udp->source, (__u8 *)&udp->dest, sizeof(udp->source));
    udp->check                     = 0;
    payload[BROADCAST_KIND_OFFSET] = BROADCAST_ANSWER_SIGNATURE[BROADCAST_KIND_OFFSET];
    stem_put_tag(payload + BROADCAST_TAG_OFFSET, tags.answer);
    return true;
}

SEC("xdp")
int stem_xdp_reflect(struct xdp_md *ctx)
{
    __u8       *data = (__u8 *)(long)ctx->data;
    const __u8 *end  = (const __u8 *)(long)ctx->data_end;

    /* The AF_XDP redirect filter. */
    if (data + PAYLOAD_OFF > end) {
        return XDP_PASS;
    }
    struct ethhdr *eth     = (struct ethhdr *)data;
    __u8          *l3      = data;
    __u32          tag_len = 0; /* l3 - data, which would need CAP_PERFMON */
    if (eth->h_proto == bpf_htons(ETH_P_8021Q) || eth->h_proto == bpf_htons(ETH_P_8021AD)) {
        l3 += VLAN_LEN;
        tag_len = VLAN_LEN;
        if (l3 + PAYLOAD_OFF > end) {
            return XDP_PASS;
        }
    }
    struct iphdr  *ip  = (struct iphdr *)(l3 + IP_OFF);
    struct udphdr *udp = (struct udphdr *)(l3 + UDP_OFF);
    if (((struct ethhdr *)l3)->h_proto != bpf_htons(ETH_P_IP) || l3[IP_OFF] != IPV4_NO_OPTIONS ||
        ip->protocol != IPPROTO_UDP || (ip->frag_off & bpf_htons(IP_FRAG_OFFSET)) != 0 ||
        udp->dest != bpf_htons(cfg.port)) {
        return XDP_PASS;
    }

    /* The port may be promiscuous, or belong to a bridge: another host's frame is
     * none of the reflector's, so it goes on and is not counted. */
    bool to_group = (eth->h_dest[0] & 0x01) != 0; /* is_group_address, packet.c */
    if (!to_group && !bytes_equal(eth->h_dest, (const char *)cfg.mac, ETH_ALEN)) {
        return XDP_PASS;
    }

    /* data_end - data would be a pointer subtraction, which needs CAP_PERFMON.
     * Without frags the buffer is the frame. */
    __u32 len = (__u32)bpf_xdp_get_buff_len(ctx);
    count(STEM_XDP_RECEIVED, 1);
    count(STEM_XDP_BYTES_RECEIVED, len);

    /* is_ito_packet: the port and the headers are already checked. */
    if (l3 + MIN_ITO_PACKET_LEN > end) {
        return XDP_DROP;
    }
    if (to_group) {
        if (cfg.broadcast_session && answer_broadcast(eth, ip, udp, l3, end)) {
            count(STEM_XDP_SIG_FIRST + SIG_TYPE_BROADCAST, 1);
            count(STEM_XDP_BYTES_BROADCAST, len);
            count(STEM_XDP_REFLECTED, 1);
            count(STEM_XDP_BYTES_REFLECTED, len);
            return XDP_TX;
        }
        return XDP_DROP;
    }
    if (cfg.filter_oui && !bytes_equal(eth->h_source, (const char *)cfg.oui, sizeof(cfg.oui))) {
        return XDP_DROP;
    }
    const __u8 *ito_sig    = l3 + PAYLOAD_OFF + ITO_SIG_OFFSET;
    const __u8 *custom_sig = l3 + PAYLOAD_OFF;
    if (!signature_matches(ito_sig, custom_sig, cfg.sig_filter)) {
        return XDP_DROP;
    }

    sig_type_t type = signature_type(ito_sig, custom_sig);
    bool  netally = type == SIG_TYPE_PROBEOT || type == SIG_TYPE_DATAOT || type == SIG_TYPE_LATENCY;
    __u8  mode    = cfg.reflect_mode;
    bool  checksum = netally || cfg.software_checksum;
    __u32 udp_len  = bpf_ntohs(udp->len);
    bool  udp_csum = mode != REFLECT_MODE_MAC && mode != REFLECT_MODE_MAC_IP && checksum &&
                    udp_len <= len - tag_len - UDP_OFF;

    /* Decided before the frame changes: a datagram longer than the sum covers
     * would go out with a wrong checksum. No frame without frags is that long. */
    if (udp_csum && udp_len > STEM_XDP_REFLECT_MAX_CSUM_LEN) {
        count(STEM_XDP_DROPPED, 1);
        return XDP_DROP;
    }
    count(STEM_XDP_SIG_FIRST + type, 1);

    /* reflect_netally_packet, then reflect_packet_with_mode. */
    if (netally && mode != REFLECT_MODE_MAC) {
        ip->tos ^= ITO_TOS_WIGGLE;
    }
    swap_bytes(eth->h_dest, eth->h_source, ETH_ALEN);
    if (mode != REFLECT_MODE_MAC) {
        swap_bytes((__u8 *)&ip->saddr, (__u8 *)&ip->daddr, sizeof(ip->saddr));
        if (mode != REFLECT_MODE_MAC_IP) {
            swap_bytes((__u8 *)&udp->source, (__u8 *)&udp->dest, sizeof(udp->source));
        }
        if (checksum) {
            ipv4_checksum(ip);
        }
        if (udp_csum && !udp_checksum(ip, udp, end, udp_len)) {
            return XDP_ABORTED;
        }
    }

    count(STEM_XDP_REFLECTED, 1);
    count(STEM_XDP_BYTES_REFLECTED, len);
    return XDP_TX;
}

char stem_license[] SEC("license") = "BUSL-1.1";
