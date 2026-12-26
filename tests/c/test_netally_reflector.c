// SPDX-License-Identifier: BUSL-1.1

#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "reflector.h"
#include "stem_signatures.h"

#define FRAME_LEN          66
#define RFC2544_PACKET_LEN 60
#define IPV4_OFFSET        14
#define UDP_OFFSET         34

static int failures = 0;

#define REFLECTOR_MAC {0x02, 0, 0, 0, 0, 1}
static const reflector_config_t reflector = {
    .mac = REFLECTOR_MAC, .ito_port = ITO_UDP_PORT, .sig_filter = SIG_FILTER_ALL};

static void check_bytes(const char *name, const uint8_t *got, const uint8_t *want, size_t len)
{
    if (memcmp(got, want, len) != 0) {
        fprintf(stderr, "FAIL: %s\n", name);
        failures++;
    }
}

static void build_probe(uint8_t frame[FRAME_LEN])
{
    const uint8_t reflector_mac[6] = REFLECTOR_MAC;
    const uint8_t tester_mac[6]    = {0x00, 0xc0, 0x17, 0x57, 0x01, 0x7c};
    const uint8_t tester_ip[4]     = {10, 44, 10, 183};
    const uint8_t reflector_ip[4]  = {10, 44, 40, 23};

    memset(frame, 0, FRAME_LEN);
    memcpy(frame, reflector_mac, sizeof(reflector_mac));
    memcpy(frame + 6, tester_mac, sizeof(tester_mac));
    frame[12]              = 0x08;
    frame[13]              = 0x00;
    frame[IPV4_OFFSET]     = 0x45;
    frame[IPV4_OFFSET + 1] = 0x20;
    frame[IPV4_OFFSET + 9] = 17;
    memcpy(frame + IPV4_OFFSET + 12, tester_ip, sizeof(tester_ip));
    memcpy(frame + IPV4_OFFSET + 16, reflector_ip, sizeof(reflector_ip));
    frame[UDP_OFFSET]     = 0xc3;
    frame[UDP_OFFSET + 1] = 0x50;
    frame[UDP_OFFSET + 2] = 0x0f;
    frame[UDP_OFFSET + 3] = 0x02;
    memcpy(frame + UDP_OFFSET + UDP_HDR_LEN + ITO_SIG_OFFSET, "PROBEOT", ITO_SIG_LEN);
}

static void test_netally_handshake_reflection(void)
{
    uint8_t frame[FRAME_LEN];
    uint8_t original[FRAME_LEN];

    build_probe(frame);
    memcpy(original, frame, sizeof(original));
    reflect_netally_packet(frame, sizeof(frame), REFLECT_MODE_MAC_IP);

    check_bytes("destination MAC", frame, original + 6, 6);
    check_bytes("source MAC", frame + 6, original, 6);
    check_bytes("source IP", frame + IPV4_OFFSET + 12, original + IPV4_OFFSET + 16, 4);
    check_bytes("destination IP", frame + IPV4_OFFSET + 16, original + IPV4_OFFSET + 12, 4);
    check_bytes("UDP ports remain unchanged", frame + UDP_OFFSET, original + UDP_OFFSET, 4);
    if (frame[IPV4_OFFSET + 1] != (uint8_t)(original[IPV4_OFFSET + 1] ^ 0x01)) {
        fprintf(stderr, "FAIL: IPv4 ToS handshake bit was not toggled\n");
        failures++;
    }
}

static void test_netally_honors_all_mode(void)
{
    uint8_t frame[FRAME_LEN];
    uint8_t original[FRAME_LEN];

    build_probe(frame);
    memcpy(original, frame, sizeof(original));
    reflect_netally_packet(frame, sizeof(frame), REFLECT_MODE_ALL);

    check_bytes("source UDP port", frame + UDP_OFFSET, original + UDP_OFFSET + 2, 2);
    check_bytes("destination UDP port", frame + UDP_OFFSET + 2, original + UDP_OFFSET, 2);
}

static void test_netally_mac_mode_does_not_invalidate_ip_checksum(void)
{
    uint8_t frame[FRAME_LEN];
    uint8_t original[FRAME_LEN];

    build_probe(frame);
    memcpy(original, frame, sizeof(original));
    reflect_netally_packet(frame, sizeof(frame), REFLECT_MODE_MAC);

    if (frame[IPV4_OFFSET + 1] != original[IPV4_OFFSET + 1]) {
        fprintf(stderr, "FAIL: MAC-only reflection changed IPv4 ToS without updating checksum\n");
        failures++;
    }
}

static void test_netally_rejects_truncated_ipv4_options(void)
{
    uint8_t frame[FRAME_LEN];

    build_probe(frame);
    frame[IPV4_OFFSET] = 0x4f;

    reflector_config_t config = reflector;
    config.sig_filter         = SIG_FILTER_ITO;

    if (is_ito_packet(frame, sizeof(frame), &config)) {
        fprintf(stderr, "FAIL: truncated IPv4 options packet was accepted\n");
        failures++;
    }

    reflect_netally_packet(frame, sizeof(frame), REFLECT_MODE_MAC_IP);
}

static void test_individual_ito_signature_filters(void)
{
    uint8_t frame[FRAME_LEN];
    build_probe(frame);

    reflector_config_t config = reflector;
    config.sig_filter         = SIG_FILTER_PROBEOT;
    if (!is_ito_packet(frame, sizeof(frame), &config)) {
        fprintf(stderr, "FAIL: PROBEOT filter rejected PROBEOT packet\n");
        failures++;
    }

    config.sig_filter = SIG_FILTER_DATAOT;
    if (is_ito_packet(frame, sizeof(frame), &config)) {
        fprintf(stderr, "FAIL: DATA:OT filter accepted PROBEOT packet\n");
        failures++;
    }
}

static void test_rfc2544_minimum_frame_signature(void)
{
    uint8_t frame[FRAME_LEN];
    build_probe(frame);
    memset(frame + UDP_OFFSET + UDP_HDR_LEN, 0, FRAME_LEN - UDP_OFFSET - UDP_HDR_LEN);
    for (size_t i = 0; i < RFC2544_SIG_LEN; i++) {
        frame[UDP_OFFSET + UDP_HDR_LEN + i] = (uint8_t)RFC2544_SIGNATURE[i];
    }

    reflector_config_t config = reflector;
    config.sig_filter         = SIG_FILTER_RFC2544;
    if (!is_ito_packet(frame, RFC2544_PACKET_LEN, &config)) {
        fprintf(stderr, "FAIL: RFC 2544 filter rejected the minimum frame\n");
        failures++;
    }
}

/* A test stream whose signature the reflector does not know gets nothing back
 * (#1531), so every signature the test master writes must be reflected. */
static void test_reflects_every_test_master_signature(void)
{
    static const char *const signatures[] = {
#define SIGNATURE_ENTRY(sig) sig,
        STEM_TEST_SIGNATURES(SIGNATURE_ENTRY)
#undef SIGNATURE_ENTRY
    };
    static const sig_filter_t filters[] = {SIG_FILTER_ALL, SIG_FILTER_CUSTOM, SIG_FILTER_MSN};

    for (size_t s = 0; s < sizeof(signatures) / sizeof(signatures[0]); s++) {
        uint8_t frame[FRAME_LEN];
        build_probe(frame);
        uint8_t *payload = frame + UDP_OFFSET + UDP_HDR_LEN;
        memset(payload, 0, FRAME_LEN - UDP_OFFSET - UDP_HDR_LEN);
        /* The test master space-pads the 7-byte field (custom_create_packet_template). */
        memset(payload, ' ', 7);
        memcpy(payload, signatures[s], strlen(signatures[s]));

        for (size_t f = 0; f < sizeof(filters) / sizeof(filters[0]); f++) {
            reflector_config_t config = reflector;
            config.sig_filter         = filters[f];
            if (!is_ito_packet(frame, sizeof(frame), &config)) {
                fprintf(stderr, "FAIL: filter %d rejected test master signature '%s'\n",
                        (int)filters[f], signatures[s]);
                failures++;
            }
        }
    }
}

/* Puts `tag` between the addresses and the EtherType. */
static void add_tag(uint8_t *tagged, const uint8_t *frame, uint32_t len, const uint8_t tag[4])
{
    memcpy(tagged, frame, 12);
    memcpy(tagged + 12, tag, 4);
    memcpy(tagged + 16, frame + 12, len - 12);
}

/* A tagged frame gets the answer that it would get without its tag, with the tag
 * back in its place: ID 100 with priority 5, and an 802.1ad tag. */
static void test_the_answer_keeps_the_vlan_tag(void)
{
    static const uint8_t     tags[][4] = {{0x81, 0x00, 0xa0, 0x64}, {0x88, 0xa8, 0x0f, 0xfe}};
    static const char *const names[]   = {"PROBEOT", RFC2544_SIGNATURE};
    const reflect_mode_t     modes[]   = {REFLECT_MODE_MAC, REFLECT_MODE_MAC_IP, REFLECT_MODE_ALL};
    for (size_t i = 0; i < 2 * 2 * 3; i++) {
        const uint8_t     *tag    = tags[i % 2];
        reflector_config_t config = reflector;
        config.reflect_mode       = modes[i / 4];
        uint8_t plain[FRAME_LEN];
        build_probe(plain);
        plain[UDP_OFFSET + 5] = FRAME_LEN - UDP_OFFSET;
        if (i / 2 % 2 == 1) {
            memcpy(plain + UDP_OFFSET + UDP_HDR_LEN, names[1], strlen(names[1]));
        }
        uint8_t tagged[FRAME_LEN + 4];
        add_tag(tagged, plain, sizeof(plain), tag);

        sig_type_t plain_type;
        sig_type_t tagged_type;
        bool       answered = reflect_frame(plain, sizeof(plain), &config, &plain_type) &&
                        reflect_frame(tagged, sizeof(tagged), &config, &tagged_type);
        if (!answered || plain_type != tagged_type) {
            fprintf(stderr, "FAIL: tagged frame %zu not answered like the untagged one\n", i);
            failures++;
            continue;
        }
        uint8_t want[FRAME_LEN + 4];
        add_tag(want, plain, sizeof(plain), tag);
        check_bytes("tagged answer", tagged, want, sizeof(want));

        /* The checksum that a sender on the same host left to its card. */
        complete_udp_checksum(plain, sizeof(plain));
        complete_udp_checksum(tagged, sizeof(tagged));
        add_tag(want, plain, sizeof(plain), tag);
        check_bytes("tagged answer with its checksum", tagged, want, sizeof(want));
    }
}

/* Only one tag is understood; a frame that is left alone keeps every byte. */
static void test_tagged_frames_left_alone(void)
{
    static const uint8_t tag[4] = {0x81, 0x00, 0x00, 0x64};
    uint8_t              plain[FRAME_LEN];
    uint8_t              once[FRAME_LEN + 4];
    uint8_t              twice[FRAME_LEN + 8];
    build_probe(plain);
    add_tag(once, plain, sizeof(plain), tag);
    add_tag(twice, once, sizeof(once), tag);
    uint8_t    before[sizeof(twice)];
    sig_type_t type;

    memcpy(before, twice, sizeof(twice));
    if (reflect_frame(twice, sizeof(twice), &reflector, &type)) {
        fprintf(stderr, "FAIL: a frame with two tags was answered\n");
        failures++;
    }
    check_bytes("frame with two tags", twice, before, sizeof(twice));

    for (uint32_t len = 0; len < 54; len++) {
        memcpy(before, once, sizeof(once));
        if (reflect_frame(once, len, &reflector, &type)) {
            fprintf(stderr, "FAIL: a tagged frame cut to %u bytes was answered\n", len);
            failures++;
        }
        check_bytes("tagged frame cut short", once, before, sizeof(once));
    }
}

/* The port also receives what is sent to other hosts. */
static void test_frames_to_other_hosts_left_alone(void)
{
    uint8_t    frame[FRAME_LEN];
    sig_type_t type;
    build_probe(frame);
    frame[5] ^= 1;
    if (reflect_frame(frame, sizeof(frame), &reflector, &type)) {
        fprintf(stderr, "FAIL: a frame to another host was answered\n");
        failures++;
    }
    frame[5] ^= 1;
    if (!reflect_frame(frame, sizeof(frame), &reflector, &type)) {
        fprintf(stderr, "FAIL: the same frame to the reflector was not answered\n");
        failures++;
    }
}

/* The MSN profile answers Stem's tests and nothing else. */
static void test_msn_filter_answers_only_stem(void)
{
    static const struct {
        const char *sig;
        size_t      off;
    } strangers[] = {
        {ITO_SIG_PROBEOT, ITO_SIG_OFFSET},
        {ITO_SIG_DATAOT, ITO_SIG_OFFSET},
        {ITO_SIG_LATENCY, ITO_SIG_OFFSET},
        {BROADCAST_SIGNATURE, 0},
        {BROADCAST_ANSWER_SIGNATURE, 0},
        {TWOWAY_SIGNATURE, 0},
        {"MSNSEED", 0},
        {"RFC255", 0},
        {"", 0},
    };
    for (size_t s = 0; s < sizeof(strangers) / sizeof(strangers[0]); s++) {
        uint8_t frame[FRAME_LEN];
        build_probe(frame);
        uint8_t *payload = frame + UDP_OFFSET + UDP_HDR_LEN;
        memset(payload, 0, FRAME_LEN - UDP_OFFSET - UDP_HDR_LEN);
        memcpy(payload + strangers[s].off, strangers[s].sig, strlen(strangers[s].sig));

        reflector_config_t config = {0};
        config.ito_port           = ITO_UDP_PORT;
        config.sig_filter         = SIG_FILTER_MSN;
        if (is_ito_packet(frame, sizeof(frame), &config)) {
            fprintf(stderr, "FAIL: the MSN filter answered '%s'\n", strangers[s].sig);
            failures++;
        }
    }
}

int main(void)
{
    test_frames_to_other_hosts_left_alone();
    test_the_answer_keeps_the_vlan_tag();
    test_tagged_frames_left_alone();
    test_netally_handshake_reflection();
    test_netally_honors_all_mode();
    test_netally_mac_mode_does_not_invalidate_ip_checksum();
    test_netally_rejects_truncated_ipv4_options();
    test_individual_ito_signature_filters();
    test_rfc2544_minimum_frame_signature();
    test_reflects_every_test_master_signature();
    test_msn_filter_answers_only_stem();
    if (failures != 0) {
        return 1;
    }
    puts("NetAlly reflector compatibility tests passed");
    return 0;
}
