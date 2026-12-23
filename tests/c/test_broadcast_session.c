/*
 * test_broadcast_session.c - a reflector answers a broadcast frame once, to its
 * test master, in its session, and no other broadcast at all (ADR-0017)
 *
 * This is the worker's path. test_xdp_reflect.c runs the same cases through the
 * XDP program and requires the same bytes.
 */

#include <stdio.h>

#include "broadcast_session_cases.h"

static int failures;

static void expect(const char *what, bool ok)
{
    if (!ok) {
        fprintf(stderr, "FAIL: %s\n", what);
        failures++;
    }
}

int main(void)
{
    const reflector_config_t c = session_config();
    uint8_t                  in[SESSION_FRAME];
    uint8_t                  out[SESSION_FRAME];
    sig_type_t               type;

    session_frame(in);
    memcpy(out, in, sizeof(in));
    expect("the session's broadcast frame is answered",
           reflect_frame(out, SESSION_FRAME, &c, &type) && type == SIG_TYPE_BROADCAST);
    expect("the answer goes to the test master, marked", session_answered(in, out));

    /* Two paired reflectors on one segment: neither answers the other's answer,
     * even one that is addressed to it. */
    memcpy(out, session_own, 6);
    reflector_config_t open_filters = c;
    open_filters.filter_dst_mac     = false;
    open_filters.filter_oui         = false;
    open_filters.sig_filter         = SIG_FILTER_ALL;
    expect("an answer is not answered", !reflect_frame(out, SESSION_FRAME, &open_filters, &type));

    for (size_t i = 0; i < sizeof(unanswered) / sizeof(unanswered[0]); i++) {
        reflector_config_t changed = open_filters;
        changed.broadcast_session  = !unanswered[i].no_session;
        changed.broadcast_until_ns = unanswered[i].too_late ? 1 : UINT64_MAX;
        memcpy(out, in, sizeof(in));
        out[unanswered[i].offset] = unanswered[i].value;
        uint8_t before[SESSION_FRAME];
        memcpy(before, out, sizeof(before));
        expect(unanswered[i].name, !reflect_frame(out, SESSION_FRAME, &changed, &type) &&
                                       memcmp(before, out, sizeof(before)) == 0);
    }
    for (uint32_t len = 0; len < SESSION_BODY + BROADCAST_MIN_PAYLOAD; len++) {
        memcpy(out, in, sizeof(in));
        expect("a frame cut short is not answered", !reflect_frame(out, len, &c, &type));
    }
    /* Any port is one the operator allowed; only the worker serves that. */
    reflector_config_t any_port = c;
    any_port.ito_port           = 0;
    memcpy(out, in, sizeof(in));
    out[ETH_HDR_LEN + IP_HDR_MIN_LEN + 3]++;
    expect("a reflector on every port answers on any",
           reflect_frame(out, SESSION_FRAME, &any_port, &type));

    /* The value OpenSSL's SipHash gives for this key and message, 128 bits long. */
    static const uint8_t        want[16] = {0xd6, 0x26, 0xb2, 0x66, 0x90, 0x5e, 0xf3, 0x58,
                                            0x82, 0x63, 0x4d, 0xf6, 0x85, 0x32, 0xc1, 0x25};
    const stem_broadcast_tags_t tags =
        stem_broadcast_tags(&c.broadcast_key, in + SESSION_BODY + BROADCAST_STAMP_OFFSET);
    expect("the tags are SipHash-2-4 with a 128-bit result",
           tags.frame == stem_little_endian(want, 8) &&
               tags.answer == stem_little_endian(want + 8, 8));
    if (failures == 0) {
        fprintf(stderr, "PASS: test_broadcast_session\n");
    }
    return failures > 0 ? 1 : 0;
}
