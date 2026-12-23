/*
 * broadcast_session_cases.h - what a reflector does with broadcast frames in a
 * paired session (ADR-0017), for the worker's path (test_broadcast_session.c)
 * and for both paths together (test_xdp_reflect.c).
 */

#ifndef BROADCAST_SESSION_CASES_H
#define BROADCAST_SESSION_CASES_H

#include <string.h>

#include "reflector.h"

#define SESSION_FRAME 128
#define SESSION_BODY  (ETH_HDR_LEN + IP_HDR_MIN_LEN + UDP_HDR_LEN)

static const uint8_t session_own[6]                 = {0x02, 0, 0, 0, 0, 0x01};
static const uint8_t session_peer[6]                = {0x02, 0, 0, 0, 0, 0x02};
static const uint8_t session_key[BROADCAST_KEY_LEN] = {0, 1, 2,  3,  4,  5,  6,  7,
                                                       8, 9, 10, 11, 12, 13, 14, 15};

static inline reflector_config_t session_config(void)
{
    /* The filters are the ones an operator is likeliest to have on. */
    reflector_config_t c = {.ito_port           = ITO_UDP_PORT,
                            .filter_dst_mac     = true,
                            .filter_oui         = true,
                            .oui                = {0x00, 0xc0, 0x17},
                            .reflect_mode       = REFLECT_MODE_ALL,
                            .sig_filter         = SIG_FILTER_ITO,
                            .broadcast_session  = true,
                            .broadcast_until_ns = UINT64_MAX};
    c.broadcast_key      = stem_broadcast_key(session_key);
    memcpy(c.mac, session_own, 6);
    memcpy(c.broadcast_peer, session_peer, 6);
    return c;
}

/* A broadcast frame of the session, as its test master sends it. */
static inline void session_frame(uint8_t f[SESSION_FRAME])
{
    memset(f, 0, SESSION_FRAME);
    memset(f, 0xff, 6);
    memcpy(f + 6, session_peer, 6);
    f[12]                       = 0x08;
    static const uint8_t ip[20] = {
        0x45, 0, 0, SESSION_FRAME - ETH_HDR_LEN, 0, 0, 0, 0, 64, 17, 0, 0, 10, 0, 0, 1, 10,
        0,    0, 2};
    static const uint8_t ports[4] = {0xc3, 0x50, ITO_UDP_PORT >> 8, ITO_UDP_PORT & 0xff};
    memcpy(f + ETH_HDR_LEN, ip, sizeof(ip));
    memcpy(f + ETH_HDR_LEN + IP_HDR_MIN_LEN, ports, sizeof(ports));
    f[ETH_HDR_LEN + IP_HDR_MIN_LEN + 5] = SESSION_FRAME - ETH_HDR_LEN - IP_HDR_MIN_LEN;
    f[ETH_HDR_LEN + IP_HDR_MIN_LEN + 6] = 0x12;
    for (int i = 0; i < BROADCAST_SIG_LEN; i++) {
        f[SESSION_BODY + i] = (uint8_t)BROADCAST_SIGNATURE[i];
    }
    for (int i = 0; i < BROADCAST_STAMP_LEN; i++) {
        f[SESSION_BODY + BROADCAST_STAMP_OFFSET + i] = (uint8_t)i;
    }
    const stem_broadcast_key_t key = stem_broadcast_key(session_key);
    stem_put_tag(f + SESSION_BODY + BROADCAST_TAG_OFFSET,
                 stem_broadcast_tags(&key, f + SESSION_BODY + BROADCAST_STAMP_OFFSET).frame);
}

/* One change to the frame or the configuration, after which it is not answered. */
typedef struct {
    const char *name;
    uint32_t    offset; /* The byte changed, and what is written there */
    uint8_t     value;
    bool        no_session;
    bool        too_late;
} unanswered_t;

static const unanswered_t unanswered[] = {
    {"no session", 0, 0xff, true, false},
    {"multicast, not broadcast", 1, 0x00, false, false},
    {"another sender", 11, 0x03, false, false},
    {"the session's time is over", 0, 0xff, false, true},
    {"another sequence number", SESSION_BODY + BROADCAST_STAMP_OFFSET, 0x80, false, false},
    {"another timestamp", SESSION_BODY + BROADCAST_STAMP_OFFSET + 11, 0x80, false, false},
    {"another tag", SESSION_BODY + BROADCAST_TAG_OFFSET, 0, false, false},
    {"another tag, in its last byte", SESSION_BODY + BROADCAST_TAG_OFFSET + 4, 0, false, false},
    {"the first of several fragments", ETH_HDR_LEN + 6, 0x20, false, false},
    {"another port", ETH_HDR_LEN + IP_HDR_MIN_LEN + 3, 0x03, false, false},
    {"a later fragment", ETH_HDR_LEN + 7, 1, false, false},
    {"another signature", SESSION_BODY, 'X', false, false},
    {"already an answer", SESSION_BODY + BROADCAST_KIND_OFFSET, 'R', false, false},
};

/* The answer is to the test master alone, from this reflector, and is marked. */
static inline bool session_answered(const uint8_t *in, const uint8_t *out)
{
    static const uint8_t addresses[8] = {10, 0, 0, 2, 10, 0, 0, 1};
    uint8_t              want[SESSION_FRAME];
    memcpy(want, in, SESSION_FRAME);
    memcpy(want, session_peer, 6);
    memcpy(want + 6, session_own, 6);
    memcpy(want + ETH_HDR_LEN + 12, addresses, sizeof(addresses));
    uint8_t *udp = want + ETH_HDR_LEN + IP_HDR_MIN_LEN;
    memcpy(udp, in + ETH_HDR_LEN + IP_HDR_MIN_LEN + 2, 2);
    memcpy(udp + 2, in + ETH_HDR_LEN + IP_HDR_MIN_LEN, 2);
    udp[6] = udp[7]                            = 0;
    want[SESSION_BODY + BROADCAST_KIND_OFFSET] = 'R';
    const stem_broadcast_key_t key             = stem_broadcast_key(session_key);
    stem_put_tag(want + SESSION_BODY + BROADCAST_TAG_OFFSET,
                 stem_broadcast_tags(&key, in + SESSION_BODY + BROADCAST_STAMP_OFFSET).answer);
    return memcmp(want, out, SESSION_FRAME) == 0;
}

#endif /* BROADCAST_SESSION_CASES_H */
