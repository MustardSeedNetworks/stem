/*
 * test_xdp_reflect.c - the in-kernel reflection program under BPF_PROG_TEST_RUN
 *
 * Each case is an input frame, a configuration, and the verdict and output
 * frame expected (ADR-0014 Tests). Every case is also run through the
 * userspace worker (xdp_reflect_oracle.h), and the two must agree byte for
 * byte; the reflected cases are then checked against the frame itself (the
 * swapped fields, the TOS bit, valid checksums), so the two paths cannot
 * agree on a wrong answer. A seeded sweep of mutated frames ends the run.
 *
 * Loading the program needs CAP_BPF and CAP_NET_ADMIN. Without them the run
 * is skipped, unless STEM_REQUIRE_BPF is set: the CI job that has them sets
 * it, so a lost capability fails there rather than passing as a skip.
 */

#include <errno.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "broadcast_session_cases.h"
#include "test_framework.h"
#include "xdp_reflect_oracle.h"

#define PORT        3842
#define UDP_OFF     34
#define PAYLOAD_OFF 42
#define SWEEP_RUNS  20000

static struct stem_xdp_reflect *prog;

static const uint8_t own_mac[6]  = {0x02, 0x00, 0x00, 0x00, 0x00, 0x01};
static const uint8_t peer_mac[6] = {0x00, 0xc0, 0x17, 0xaa, 0xbb, 0xcc};

typedef struct {
    uint8_t  b[ORACLE_MAX_FRAME];
    uint32_t len;
} frame_t;

static uint16_t inet_sum(const uint8_t *p, uint32_t len, uint32_t sum)
{
    for (uint32_t i = 0; i + 1 < len; i += 2) {
        sum += (uint32_t)(p[i] << 8 | p[i + 1]);
    }
    if (len & 1) {
        sum += (uint32_t)p[len - 1] << 8;
    }
    while (sum >> 16) {
        sum = (sum & 0xffff) + (sum >> 16);
    }
    return (uint16_t)sum;
}

static uint16_t udp_sum(const frame_t *f)
{
    uint32_t udp_len = (uint32_t)(f->b[UDP_OFF + 4] << 8 | f->b[UDP_OFF + 5]);
    uint32_t pseudo  = inet_sum(f->b + 26, 8, 0) + IPPROTO_UDP + udp_len;
    return inet_sum(f->b + UDP_OFF, udp_len, pseudo);
}

static void put16(uint8_t *p, uint32_t v)
{
    p[0] = (uint8_t)(v >> 8);
    p[1] = (uint8_t)v;
}

/* A NetAlly-style IPv4 UDP test frame to the reflector, checksums valid, with
 * `sig` at payload offset `sig_off`. */
static frame_t make_frame(uint32_t payload_len, const char *sig, uint32_t sig_off)
{
    frame_t f = {.len = PAYLOAD_OFF + payload_len};
    memcpy(f.b, own_mac, 6);
    memcpy(f.b + 6, peer_mac, 6);
    put16(f.b + 12, 0x0800);
    uint8_t *ip = f.b + 14;
    ip[0]       = 0x45;
    put16(ip + 2, 20 + 8 + payload_len);
    put16(ip + 4, 0x1234);
    ip[8]                         = 64;
    ip[9]                         = IPPROTO_UDP;
    static const uint8_t addrs[8] = {10, 0, 0, 1, 10, 0, 0, 2};
    memcpy(ip + 12, addrs, sizeof(addrs));
    put16(ip + 10, (uint16_t)~inet_sum(ip, 20, 0));
    uint8_t *udp = f.b + UDP_OFF;
    put16(udp, 50000);
    put16(udp + 2, PORT);
    put16(udp + 4, 8 + payload_len);
    for (uint32_t i = 0; i < payload_len; i++) {
        f.b[PAYLOAD_OFF + i] = (uint8_t)(i * 7);
    }
    if (sig) {
        memcpy(f.b + PAYLOAD_OFF + sig_off, sig, strlen(sig));
    }
    uint16_t c = (uint16_t)~udp_sum(&f);
    put16(udp + 6, c ? c : 0xffff);
    return f;
}

static frame_t probeot(void)
{
    return make_frame(64, ITO_SIG_PROBEOT, ITO_SIG_OFFSET);
}

/* `f` with a VLAN tag between the addresses and the EtherType. */
static frame_t with_tag(frame_t f, uint32_t tpid, uint32_t tci)
{
    memmove(f.b + 16, f.b + 12, f.len - 12);
    put16(f.b + 12, tpid);
    put16(f.b + 14, tci);
    f.len += 4;
    return f;
}

static reflector_config_t base_config(void)
{
    reflector_config_t c = {.ito_port     = PORT,
                            .filter_oui   = true,
                            .oui          = {0x00, 0xc0, 0x17},
                            .reflect_mode = REFLECT_MODE_ALL,
                            .sig_filter   = SIG_FILTER_ALL};
    memcpy(c.mac, own_mac, 6);
    return c;
}

/* Run `in` through both paths. Returns the kernel's verdict, or -1 when the
 * two disagree on the verdict, the bytes or whether the frame counts as
 * received: a worker counts each one that its filter hands it. `out` gets the
 * kernel's frame. */
static int run_both(const frame_t *in, const reflector_config_t *c, frame_t *out)
{
    if (stem_xdp_reflect_set_config(prog, c) != 0) {
        printf("\n    set_config failed\n");
        return -1;
    }
    struct stem_xdp_reflect_stats before;
    struct stem_xdp_reflect_stats after;
    if (stem_xdp_reflect_read_stats(prog, &before) != 0) {
        return -1;
    }
    frame_t user = *in;
    int     uv   = oracle_userspace(user.b, user.len, c);
    int     kv   = oracle_kernel(stem_xdp_reflect_prog_fd(prog), in->b, in->len, out->b, &out->len);
    if (stem_xdp_reflect_read_stats(prog, &after) != 0) {
        return -1;
    }
    bool counted = after.received != before.received;
    bool same    = kv == uv && counted == (uv != XDP_PASS) && out->len == user.len &&
                memcmp(out->b, user.b, user.len) == 0;
    if (!same) {
        printf("\n    kernel verdict %d, userspace %d, counted %d\n", kv, uv, counted);
        test_hexdump("kernel", out->b, out->len);
        test_hexdump("user", user.b, user.len);
        return -1;
    }
    return kv;
}

/* A reflected frame: addresses swapped as the mode says, the NetAlly TOS bit
 * flipped, and checksums that verify. */
static bool reflected_ok(const frame_t *in, const frame_t *out, reflect_mode_t mode, bool netally)
{
    bool ok = memcmp(out->b, in->b + 6, 6) == 0 && memcmp(out->b + 6, in->b, 6) == 0;
    if (mode == REFLECT_MODE_MAC) {
        return ok && memcmp(out->b + 12, in->b + 12, in->len - 12) == 0;
    }
    ok = ok && memcmp(out->b + 26, in->b + 30, 4) == 0 && memcmp(out->b + 30, in->b + 26, 4) == 0;
    ok = ok && out->b[15] == (uint8_t)(in->b[15] ^ (netally ? ITO_TOS_WIGGLE : 0));
    ok = ok && inet_sum(out->b + 14, 20, 0) == 0xffff;
    if (mode == REFLECT_MODE_MAC_IP) {
        return ok && memcmp(out->b + UDP_OFF, in->b + UDP_OFF, 4) == 0;
    }
    ok = ok && memcmp(out->b + UDP_OFF, in->b + UDP_OFF + 2, 2) == 0 &&
         memcmp(out->b + UDP_OFF + 2, in->b + UDP_OFF, 2) == 0;
    return ok && udp_sum(out) == 0xffff;
}

/* Neither XDP rung takes a link whose frames outgrow one XDP frame: AF_XDP
 * would drop them unseen, and the program would drop a long NetAlly frame
 * that AF_PACKET answers (D-STEM-106). Needs no CAP_BPF. */
TEST(jumbo_mtu_takes_neither_xdp_rung)
{
    static const struct {
        int  mtu;
        bool fits;
    } cases[]            = {{0, true}, {1500, true}, {3818, true}, {3819, false}, {9000, false}};
    reflector_config_t c = base_config();
    c.frame_size         = FRAME_SIZE;
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        c.mtu                   = cases[i].mtu;
        stem_xdp_failure_t fail = {.stage = STEM_XDP_STAGE_NONE};
        int                rc   = xdp_check_mtu(&c, &fail);
        ASSERT_EQ(cases[i].fits ? 0 : -EMSGSIZE, rc);
        ASSERT_EQ(cases[i].fits ? STEM_XDP_STAGE_NONE : STEM_XDP_STAGE_MTU, fail.stage);
    }
}

TEST(each_signature_is_reflected_and_counted)
{
    static const struct {
        const char *sig;
        uint32_t    off;
        sig_type_t  bucket;
        bool        netally;
    } cases[] = {
        {ITO_SIG_PROBEOT, ITO_SIG_OFFSET, SIG_TYPE_PROBEOT, true},
        {ITO_SIG_DATAOT, ITO_SIG_OFFSET, SIG_TYPE_DATAOT, true},
        {ITO_SIG_LATENCY, ITO_SIG_OFFSET, SIG_TYPE_LATENCY, true},
        {RFC2544_SIGNATURE, 0, SIG_TYPE_RFC2544, false},
        {Y1564_SIGNATURE, 0, SIG_TYPE_Y1564, false},
        {Y1731_SIGNATURE, 0, SIG_TYPE_MSN, false},
        {MEF_SIGNATURE, 0, SIG_TYPE_MSN, false},
        {TSN_SIGNATURE, 0, SIG_TYPE_MSN, false},
        {TRAFFICGEN_SIGNATURE, 0, SIG_TYPE_MSN, false},
    };
    reflector_config_t c = base_config();
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        struct stem_xdp_reflect_stats before;
        struct stem_xdp_reflect_stats after;
        ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &before));
        frame_t in = make_frame(64, cases[i].sig, cases[i].off);
        frame_t out;
        ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
        ASSERT_TRUE(reflected_ok(&in, &out, REFLECT_MODE_ALL, cases[i].netally));
        ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &after));
        ASSERT_EQ(before.sig[cases[i].bucket] + 1, after.sig[cases[i].bucket]);
        ASSERT_EQ(before.reflected + 1, after.reflected);
        ASSERT_EQ(before.bytes_reflected + in.len, after.bytes_reflected);
    }
}

TEST(frames_not_answered)
{
    enum {
        PASS = XDP_PASS,
        DROP = XDP_DROP
    };
    frame_t wrong_port = probeot();
    put16(wrong_port.b + UDP_OFF + 2, PORT + 1);
    frame_t no_sig    = make_frame(64, NULL, 0);
    frame_t other_oui = probeot();
    other_oui.b[6]    = 0x02;
    frame_t short_run = probeot();
    short_run.len     = 50; /* the port is visible, the signature is not */
    frame_t no_udp    = probeot();
    no_udp.len        = 40;
    frame_t options   = probeot();
    options.b[14]     = 0x46;
    frame_t later     = probeot();
    put16(later.b + 20, 0x0001); /* fragment offset 8 bytes */
    frame_t two_tags     = with_tag(probeot(), 0x8100, 100);
    two_tags             = with_tag(two_tags, 0x88a8, 200);
    frame_t tagged_short = with_tag(probeot(), 0x8100, 100);
    tagged_short.len     = 45;
    frame_t tagged_other = with_tag(wrong_port, 0x8100, 100);
    frame_t ipv6         = probeot();
    put16(ipv6.b + 12, 0x86dd);
    frame_t arp = probeot();
    put16(arp.b + 12, 0x0806);
    frame_t tcp     = probeot();
    tcp.b[23]       = IPPROTO_TCP;
    frame_t two_way = make_frame(64, TWOWAY_SIGNATURE, 0);

    const struct {
        const char *name;
        frame_t    *f;
        int         verdict;
    } cases[] = {
        {"wrong port", &wrong_port, PASS},
        {"no signature on the port", &no_sig, DROP},
        {"source OUI not NetAlly", &other_oui, DROP},
        {"too short for a signature", &short_run, DROP},
        {"shorter than a UDP header", &no_udp, PASS},
        {"IPv4 options", &options, PASS},
        {"later fragment", &later, PASS},
        {"two VLAN tags", &two_tags, PASS},
        {"VLAN tagged, shorter than a UDP header", &tagged_short, PASS},
        {"VLAN tagged, wrong port", &tagged_other, PASS},
        {"IPv6", &ipv6, PASS},
        {"ARP", &arp, PASS},
        {"TCP", &tcp, PASS},
        {"two-way test, where each end sends its own", &two_way, DROP},
    };
    reflector_config_t c = base_config();
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        frame_t out;
        int     v = run_both(cases[i].f, &c, &out);
        if (v != cases[i].verdict) {
            printf("\n    case: %s\n", cases[i].name);
        }
        ASSERT_EQ(cases[i].verdict, v);
        ASSERT_MEM_EQ(cases[i].f->b, out.b, cases[i].f->len);
    }
}

TEST(first_fragment_is_answered)
{
    frame_t in = probeot();
    put16(in.b + 20, 0x2000); /* more fragments, offset 0: the UDP header is here */
    put16(in.b + 24, 0);
    put16(in.b + 24, (uint16_t)~inet_sum(in.b + 14, 20, 0));
    reflector_config_t c = base_config();
    frame_t            out;
    ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
}

TEST(filters)
{
    reflector_config_t c = base_config();
    frame_t            out;

    c.filter_oui      = false;
    frame_t other_oui = probeot();
    other_oui.b[6]    = 0x02;
    ASSERT_EQ(XDP_TX, run_both(&other_oui, &c, &out));

    c            = base_config();
    c.sig_filter = SIG_FILTER_RFC2544;
    frame_t ito  = probeot();
    ASSERT_EQ(XDP_DROP, run_both(&ito, &c, &out));
    frame_t rfc = make_frame(64, RFC2544_SIGNATURE, 0);
    ASSERT_EQ(XDP_TX, run_both(&rfc, &c, &out));

    c              = base_config();
    c.sig_filter   = SIG_FILTER_PROBEOT;
    frame_t dataot = make_frame(64, ITO_SIG_DATAOT, ITO_SIG_OFFSET);
    ASSERT_EQ(XDP_DROP, run_both(&dataot, &c, &out));
    c.sig_filter = SIG_FILTER_MSN;
    ASSERT_EQ(XDP_DROP, run_both(&ito, &c, &out));
#define ANSWERED_ON_MSN(sig)                          \
    {                                                 \
        frame_t ours = make_frame(64, sig, 0);        \
        ASSERT_EQ(XDP_TX, run_both(&ours, &c, &out)); \
    }
    STEM_TEST_SIGNATURES(ANSWERED_ON_MSN)
#undef ANSWERED_ON_MSN
}

/* A promiscuous port, or one that belongs to a bridge, sees frames to other hosts:
 * they go on to the stack, and are neither answered nor counted. */
TEST(frames_to_other_hosts_go_on)
{
    reflector_config_t c        = base_config();
    frame_t            frames[] = {probeot(), make_frame(64, RFC2544_SIGNATURE, 0),
                                   with_tag(probeot(), 0x8100, 0xa064)};
    c.filter_oui                = false;
    for (size_t i = 0; i < sizeof(frames) / sizeof(frames[0]); i++) {
        frame_t out;
        ASSERT_EQ(XDP_TX, run_both(&frames[i], &c, &out));
        for (size_t byte = 0; byte < sizeof(own_mac); byte++) {
            frame_t other = frames[i];
            other.b[byte] ^= 0x40;
            ASSERT_EQ(XDP_PASS, run_both(&other, &c, &out));
        }
    }
}

/* One forged frame must not draw an answer from every reflector on a segment, so
 * neither path answers a group address. */
TEST(group_addresses_are_never_answered)
{
    static const uint8_t groups[][6] = {
        {0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, /* broadcast */
        {0x01, 0x00, 0x5e, 0x00, 0x00, 0x01}, /* IPv4 multicast */
        {0x01, 0x80, 0xc2, 0x00, 0x00, 0x00}, /* a bridge's own */
        {0x33, 0x33, 0x00, 0x00, 0x00, 0x01}, /* IPv6 multicast */
    };
    for (size_t i = 0; i < sizeof(groups) / sizeof(groups[0]); i++) {
        reflector_config_t c = base_config();
        c.sig_filter         = SIG_FILTER_ALL;
        frame_t frames[]     = {probeot(), make_frame(64, RFC2544_SIGNATURE, 0)};
        for (size_t f = 0; f < sizeof(frames) / sizeof(frames[0]); f++) {
            frame_t out;
            ASSERT_EQ(XDP_TX, run_both(&frames[f], &c, &out)); /* The same frame, to one host */
            memcpy(frames[f].b, groups[i], sizeof(groups[i]));
            ASSERT_EQ(XDP_DROP, run_both(&frames[f], &c, &out));
        }
    }
}

/* The paired session's broadcast frames, and those that are not, get the same
 * answer from both paths (ADR-0017). */
TEST(broadcast_session)
{
    reflector_config_t c  = session_config();
    frame_t            in = {.len = SESSION_FRAME};
    session_frame(in.b);
    frame_t                       out;
    struct stem_xdp_reflect_stats before;
    struct stem_xdp_reflect_stats after;
    ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &before));
    ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
    ASSERT_TRUE(session_answered(in.b, out.b));
    ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &after));
    ASSERT_EQ(before.sig[SIG_TYPE_BROADCAST] + 1, after.sig[SIG_TYPE_BROADCAST]);
    ASSERT_EQ(before.bytes_broadcast + in.len, after.bytes_broadcast);
    ASSERT_EQ(before.bytes_reflected + in.len, after.bytes_reflected);
    for (size_t i = 0; i < sizeof(unanswered) / sizeof(unanswered[0]); i++) {
        reflector_config_t changed = c;
        changed.broadcast_session  = !unanswered[i].no_session;
        changed.broadcast_until_ns = unanswered[i].too_late ? 1 : UINT64_MAX;
        frame_t f                  = in;
        f.b[unanswered[i].offset]  = unanswered[i].value;
        int verdict                = run_both(&f, &changed, &out);
        ASSERT_TRUE(verdict == XDP_DROP || verdict == XDP_PASS);
    }
}

TEST(reflect_modes)
{
    const reflect_mode_t modes[] = {REFLECT_MODE_MAC, REFLECT_MODE_MAC_IP, REFLECT_MODE_ALL};
    for (size_t i = 0; i < sizeof(modes) / sizeof(modes[0]); i++) {
        reflector_config_t c = base_config();
        c.reflect_mode       = modes[i];
        frame_t in           = probeot();
        frame_t out;
        ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
        ASSERT_TRUE(reflected_ok(&in, &out, modes[i], true));

        frame_t rfc = make_frame(64, RFC2544_SIGNATURE, 0);
        ASSERT_EQ(XDP_TX, run_both(&rfc, &c, &out));
        ASSERT_TRUE(reflected_ok(&rfc, &out, modes[i], false));
    }
}

/* A tagged frame gets the answer of the untagged one, with the tag in its place,
 * and counts with it. */
TEST(the_answer_keeps_the_vlan_tag)
{
    static const uint32_t tpids[]  = {0x8100, 0x88a8};
    const reflect_mode_t  modes[]  = {REFLECT_MODE_MAC, REFLECT_MODE_MAC_IP, REFLECT_MODE_ALL};
    const frame_t         frames[] = {probeot(), make_frame(1400, ITO_SIG_LATENCY, ITO_SIG_OFFSET),
                                      make_frame(64, RFC2544_SIGNATURE, 0)};
    for (size_t i = 0; i < 2 * 3 * 3; i++) {
        reflector_config_t c     = base_config();
        c.reflect_mode           = modes[i / 2 % 3];
        const frame_t *untagged  = &frames[i / 6];
        const uint32_t tci       = 0xa064; /* priority 5, ID 100 */
        frame_t        in        = with_tag(*untagged, tpids[i % 2], tci);
        frame_t        plain_out = {0};
        frame_t        out       = {0};
        ASSERT_EQ(XDP_TX, run_both(untagged, &c, &plain_out));
        struct stem_xdp_reflect_stats before;
        struct stem_xdp_reflect_stats after;
        ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &before));
        ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
        ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &after));
        frame_t want = with_tag(plain_out, tpids[i % 2], tci);
        ASSERT_EQ(want.len, out.len);
        ASSERT_MEM_EQ(want.b, out.b, want.len);
        ASSERT_EQ(before.bytes_reflected + in.len, after.bytes_reflected);
    }
}

/* The worker rewrites NetAlly checksums in full, so a reply is correct even
 * when the request's checksum was not (absent, wrong, an odd length). */
TEST(netally_checksums_are_recomputed)
{
    reflector_config_t c = base_config();
    frame_t            out;

    frame_t zero = probeot();
    put16(zero.b + UDP_OFF + 6, 0);
    ASSERT_EQ(XDP_TX, run_both(&zero, &c, &out));
    ASSERT_EQ(0xffff, udp_sum(&out));

    frame_t bad = probeot();
    bad.b[UDP_OFF + 7] ^= 0x5a;
    bad.b[24] ^= 0x33;
    ASSERT_EQ(XDP_TX, run_both(&bad, &c, &out));
    ASSERT_EQ(0xffff, udp_sum(&out));
    ASSERT_EQ(0xffff, inet_sum(out.b + 14, 20, 0));

    for (uint32_t payload = 13; payload < 600; payload += 37) {
        frame_t odd = make_frame(payload, ITO_SIG_LATENCY, ITO_SIG_OFFSET);
        ASSERT_EQ(XDP_TX, run_both(&odd, &c, &out));
        ASSERT_TRUE(reflected_ok(&odd, &out, REFLECT_MODE_ALL, true));
    }
}

/* Each 256-byte block, and each remainder tier, of the program's sum. */
TEST(long_frames)
{
    reflector_config_t c = base_config();
    for (uint32_t payload = 200; payload + PAYLOAD_OFF <= ORACLE_MAX_FRAME; payload += 251) {
        frame_t in = make_frame(payload, ITO_SIG_DATAOT, ITO_SIG_OFFSET);
        frame_t out;
        ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
        ASSERT_TRUE(reflected_ok(&in, &out, REFLECT_MODE_ALL, true));
    }
    frame_t longest = make_frame(ORACLE_MAX_FRAME - PAYLOAD_OFF, ITO_SIG_DATAOT, ITO_SIG_OFFSET);
    frame_t out;
    ASSERT_EQ(XDP_TX, run_both(&longest, &c, &out));
    ASSERT_TRUE(reflected_ok(&longest, &out, REFLECT_MODE_ALL, true));
}

/* Stem's own signatures follow software_checksum: off, the swap keeps a valid
 * checksum valid and a wrong one wrong; on, both are rewritten. */
TEST(software_checksum)
{
    reflector_config_t c   = base_config();
    frame_t            bad = make_frame(100, Y1564_SIGNATURE, 0);
    bad.b[UDP_OFF + 7] ^= 0x5a;
    frame_t out;

    ASSERT_EQ(XDP_TX, run_both(&bad, &c, &out));
    ASSERT_NE(0xffff, udp_sum(&out));

    c.software_checksum = true;
    ASSERT_EQ(XDP_TX, run_both(&bad, &c, &out));
    ASSERT_EQ(0xffff, udp_sum(&out));
}

/* A UDP length past the frame: the IP checksum is rewritten, the UDP one is
 * not, as in packet.c. */
TEST(udp_length_past_the_frame)
{
    reflector_config_t c  = base_config();
    frame_t            in = probeot();
    put16(in.b + UDP_OFF + 4, 2000);
    frame_t out;
    ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
    ASSERT_EQ(0xffff, inet_sum(out.b + 14, 20, 0));
}

TEST(counters_reset_to_a_baseline)
{
    reflector_config_t c = base_config();
    ASSERT_EQ(0, stem_xdp_reflect_reset_stats(prog));
    frame_t in      = probeot();
    frame_t no_sig  = make_frame(64, NULL, 0);
    frame_t passing = probeot();
    put16(passing.b + UDP_OFF + 2, 9);
    frame_t out;
    ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
    ASSERT_EQ(XDP_TX, run_both(&in, &c, &out));
    ASSERT_EQ(XDP_DROP, run_both(&no_sig, &c, &out));
    ASSERT_EQ(XDP_PASS, run_both(&passing, &c, &out));

    struct stem_xdp_reflect_stats s;
    ASSERT_EQ(0, stem_xdp_reflect_read_stats(prog, &s));
    ASSERT_EQ(3, s.received);
    ASSERT_EQ(2, s.reflected);
    ASSERT_EQ(2 * in.len + no_sig.len, s.bytes_received);
    ASSERT_EQ(2 * in.len, s.bytes_reflected);
    ASSERT_EQ(2, s.sig[SIG_TYPE_PROBEOT]);
    ASSERT_EQ(0, s.dropped);
}

static uint32_t sweep_rand(uint32_t *state)
{
    *state ^= *state << 13;
    *state ^= *state >> 17;
    *state ^= *state << 5;
    return *state;
}

/* Valid frames of every signature and configuration, each with a few bytes
 * changed at random: the two paths must agree on all of them. */
TEST(seeded_differential_sweep)
{
    static const char *const sigs[] = {
        ITO_SIG_PROBEOT, ITO_SIG_DATAOT, ITO_SIG_LATENCY, RFC2544_SIGNATURE,
        Y1564_SIGNATURE, TSN_SIGNATURE,  MEF_SIGNATURE,   NULL};
    uint32_t seed = 0x5eed1234;
    for (int run = 0; run < SWEEP_RUNS; run++) {
        uint32_t           r = sweep_rand(&seed);
        reflector_config_t c = base_config();
        c.reflect_mode       = (reflect_mode_t)(r % 3);
        c.sig_filter         = (sig_filter_t)((r >> 2) % 9);
        c.software_checksum  = (r >> 6) & 1;
        c.filter_oui         = (r >> 8) & 1;

        uint32_t    s       = (r >> 9) % (sizeof(sigs) / sizeof(sigs[0]));
        uint32_t    payload = 12 + sweep_rand(&seed) % 1500;
        const char *sig     = sigs[s];
        frame_t     in      = make_frame(payload, sig, s < 3 ? ITO_SIG_OFFSET : 0);
        if (sweep_rand(&seed) % 3 == 0) {
            in = with_tag(in, (r >> 20) & 1 ? 0x8100 : 0x88a8, sweep_rand(&seed));
        }
        int flips = (int)(sweep_rand(&seed) % 4);
        for (int i = 0; i < flips; i++) {
            uint32_t at = sweep_rand(&seed) % in.len;
            in.b[at] ^= (uint8_t)(1u << (sweep_rand(&seed) % 8));
        }
        if (sweep_rand(&seed) % 8 == 0) {
            in.len = ORACLE_MIN_FRAME + sweep_rand(&seed) % in.len;
            in.len = in.len > ORACLE_MAX_FRAME ? ORACLE_MAX_FRAME : in.len;
        }
        frame_t out;
        int     v = run_both(&in, &c, &out);
        if (v < 0) {
            printf("    run %d\n", run);
        }
        ASSERT_TRUE(v >= 0);
    }
}

int main(int argc, char **argv)
{
    TEST_SUITE("In-kernel XDP reflection (BPF_PROG_TEST_RUN)");

    RUN_TEST(jumbo_mtu_takes_neither_xdp_rung);

    reflector_config_t c = base_config();
    stem_xdp_failure_t fail;
    int                rc = stem_xdp_reflect_load(&prog, &c, &fail);
    if (rc == -EPERM || rc == -EACCES) {
        if (argc > 1 && strcmp(argv[1], "--require-bpf") == 0) {
            printf("FAIL: loading needs CAP_BPF and CAP_NET_ADMIN, which this job must have\n");
            return EXIT_FAILURE;
        }
        printf("SKIP: loading needs CAP_BPF and CAP_NET_ADMIN\n");
        TEST_SUMMARY();
        return TEST_EXIT_STATUS();
    }
    if (rc != 0) {
        printf("FAIL: the program did not load: errno %d\n", -rc);
        return EXIT_FAILURE;
    }

    RUN_TEST(each_signature_is_reflected_and_counted);
    RUN_TEST(frames_not_answered);
    RUN_TEST(first_fragment_is_answered);
    RUN_TEST(filters);
    RUN_TEST(frames_to_other_hosts_go_on);
    RUN_TEST(group_addresses_are_never_answered);
    RUN_TEST(broadcast_session);
    RUN_TEST(reflect_modes);
    RUN_TEST(the_answer_keeps_the_vlan_tag);
    RUN_TEST(netally_checksums_are_recomputed);
    RUN_TEST(long_frames);
    RUN_TEST(software_checksum);
    RUN_TEST(udp_length_past_the_frame);
    RUN_TEST(counters_reset_to_a_baseline);
    RUN_TEST(seeded_differential_sweep);

    stem_xdp_reflect_close(prog);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
