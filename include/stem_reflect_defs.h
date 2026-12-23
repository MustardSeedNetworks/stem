/*
 * What the reflector matches and how it answers, shared by the userspace
 * reflector (reflector.h) and the in-kernel XDP program
 * (src/bpf/stem_xdp_reflect.bpf.c), so the two cannot drift apart.
 *
 * Portable: no system headers, so the BPF target can include it.
 */

#ifndef STEM_REFLECT_DEFS_H
#define STEM_REFLECT_DEFS_H

#include "stem_signatures.h"

// NOLINTBEGIN(cppcoreguidelines-macro-to-enum,modernize-macro-to-enum)
/* ITO packet signatures (NetAlly/Fluke/NETSCOUT), at UDP payload offset 5 */
#define ITO_SIG_PROBEOT "PROBEOT"
#define ITO_SIG_DATAOT  "DATA:OT"
#define ITO_SIG_LATENCY "LATENCY"
#define ITO_SIG_LEN     7
#define ITO_SIG_OFFSET  5
/* A NetAlly reply flips the low TOS bit (reflect_netally_packet). */
#define ITO_TOS_WIGGLE 0x01

/* Mustard Seed Networks signature (sent by Seed), at UDP payload offset 0 */
#define CUSTOM_SIG_MSN "MSNSEED"
#define CUSTOM_SIG_LEN 7

/* Ethernet + 20-byte IPv4 + UDP + the 5-byte ITO header and its signature. */
#define MIN_ITO_PACKET_LEN 54
// NOLINTEND(cppcoreguidelines-macro-to-enum,modernize-macro-to-enum)

/* Reflection mode */
typedef enum {
    REFLECT_MODE_MAC    = 0,
    REFLECT_MODE_MAC_IP = 1,
    REFLECT_MODE_ALL    = 2
} reflect_mode_t;

/* Signature filter mode */
typedef enum {
    SIG_FILTER_ALL     = 0,
    SIG_FILTER_ITO     = 1,
    SIG_FILTER_RFC2544 = 2,
    SIG_FILTER_Y1564   = 3,
    SIG_FILTER_CUSTOM  = 4,
    SIG_FILTER_MSN     = 5,
    SIG_FILTER_PROBEOT = 6,
    SIG_FILTER_DATAOT  = 7,
    SIG_FILTER_LATENCY = 8
} sig_filter_t;

/* Packet signature types */
typedef enum {
    SIG_TYPE_PROBEOT   = 0,
    SIG_TYPE_DATAOT    = 1,
    SIG_TYPE_LATENCY   = 2,
    SIG_TYPE_RFC2544   = 3,
    SIG_TYPE_Y1564     = 4,
    SIG_TYPE_MSN       = 5,
    SIG_TYPE_UNKNOWN   = 6,
    SIG_TYPE_BROADCAST = 7, /* A paired session's broadcast frame (ADR-0017) */
    SIG_TYPE_COUNT     = 8
} sig_type_t;

#endif /* STEM_REFLECT_DEFS_H */
