/*
 * packet.c - Common packet validation and reflection logic
 *
 * Copyright (c) 2025 Kris Armstrong
 *
 * This module provides platform-agnostic packet inspection and reflection
 * logic for ITO (Integrated Test & Optimization) packets.
 */

#include <inttypes.h>
#include <stdio.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>

#include "reflector.h"
#ifdef __linux__
#include <netinet/in.h> /* IPPROTO_UDP */
#endif

/* Whether a payload starts with one of the signatures the Stem test master writes. */
static inline bool is_test_master_signature(const uint8_t *sig)
{
#define MATCH_SIGNATURE(s)                    \
    if (memcmp(sig, s, sizeof(s) - 1) == 0) { \
        return true;                          \
    }
    STEM_TEST_SIGNATURES(MATCH_SIGNATURE)
#undef MATCH_SIGNATURE
    return false;
}

/* Broadcast or multicast. Answering one would let a single frame, with a source
 * address anybody can forge, draw an answer from every reflector on the segment,
 * so none is answered, whatever the operator's filters say. */
static inline bool is_group_address(const uint8_t *mac)
{
    return (mac[0] & 0x01) != 0;
}

/*
 * Fast path packet validation for ITO packets
 *
 * Optimized with branch prediction hints and minimal validation overhead.
 * Checks (in order of increasing cost):
 * 1. Length check (54 bytes minimum) - LIKELY to pass
 * 2. Destination MAC match - LIKELY to fail (most traffic)
 * 3. Source MAC OUI check (optional) - Filter by vendor (e.g., NetAlly 00:c0:17)
 * 4. EtherType = IPv4 (0x0800) - LIKELY to pass if MAC matched
 * 5. IP Protocol = UDP (0x11) - LIKELY to pass
 * 6. UDP port check (optional) - Filter by port (e.g., 3842)
 * 7. ITO signature match - LIKELY to pass if UDP
 *
 * Returns: true if packet should be reflected, false otherwise
 */
ALWAYS_INLINE bool is_ito_packet(const uint8_t *data, uint32_t len,
                                 const reflector_config_t *config)
{
    static _Thread_local int debug_count = 0;

    /* Prefetch packet data for upcoming checks */
    PREFETCH_READ(data);
    PREFETCH_READ(data + 64); /* Prefetch UDP header area */

    /* Fast rejection: minimum length check - LIKELY to pass */
    if (unlikely(len < MIN_ITO_PACKET_LEN)) {
        /* cppcheck-suppress knownConditionTrueFalse ; debug_count is a
         * thread-local that persists across calls. */
        if (unlikely(debug_count++ < 3)) {
            DEBUG_LOG("Packet too short: %u bytes (need %d)", len, MIN_ITO_PACKET_LEN);
        }
        return false;
    }

    if (unlikely(is_group_address(&data[ETH_DST_OFFSET]))) {
        return false;
    }

    /* Another host's frame reaches a port that is promiscuous or belongs to a
     * bridge. Answering it would answer in that host's place. */
    if (unlikely(memcmp(&data[ETH_DST_OFFSET], config->mac, 6) != 0)) {
        /* cppcheck-suppress knownConditionTrueFalse ; debug_count is a
         * thread-local that persists across calls. */
        if (unlikely(debug_count++ < 3)) {
            DEBUG_LOG("MAC mismatch: got %02x:%02x:%02x:%02x:%02x:%02x, want "
                      "%02x:%02x:%02x:%02x:%02x:%02x",
                      data[0], data[1], data[2], data[3], data[4], data[5], config->mac[0],
                      config->mac[1], config->mac[2], config->mac[3], config->mac[4],
                      config->mac[5]);
        }
        return false;
    }

    /* Check source MAC OUI if filtering enabled (default: NetAlly 00:c0:17) */
    if (config->filter_oui) {
        if (unlikely(data[ETH_SRC_OFFSET] != config->oui[0] ||
                     data[ETH_SRC_OFFSET + 1] != config->oui[1] ||
                     data[ETH_SRC_OFFSET + 2] != config->oui[2])) {
            if (unlikely(debug_count++ < 3)) {
                DEBUG_LOG("OUI mismatch: got %02x:%02x:%02x, want %02x:%02x:%02x",
                          data[ETH_SRC_OFFSET], data[ETH_SRC_OFFSET + 1], data[ETH_SRC_OFFSET + 2],
                          config->oui[0], config->oui[1], config->oui[2]);
            }
            return false;
        }
    }

    /* Check EtherType = IPv4 (0x0800) - LIKELY to be IPv4 at this point */
    uint16_t ethertype = (data[ETH_TYPE_OFFSET] << 8) | data[ETH_TYPE_OFFSET + 1];
    if (unlikely(ethertype != ETH_P_IP)) {
        if (unlikely(debug_count++ < 3)) {
            DEBUG_LOG("Not IPv4: ethertype=0x%04x", ethertype);
        }
        return false;
    }

    /* Check IP version and header length - LIKELY to be valid IPv4 */
    uint8_t ver_ihl = data[ETH_HDR_LEN + IP_VER_IHL_OFFSET];
    uint8_t version = ver_ihl >> 4;
    uint8_t ihl     = ver_ihl & 0x0F;

    if (unlikely(version != 4 || ihl < 5)) {
        if (unlikely(debug_count++ < 3)) {
            DEBUG_LOG("Bad IP: version=%u, ihl=%u", version, ihl);
        }
        return false;
    }

    /* Check IP protocol = UDP - LIKELY to be UDP at this point */
    uint8_t ip_proto = data[ETH_HDR_LEN + IP_PROTO_OFFSET];
    if (unlikely(ip_proto != IPPROTO_UDP)) {
        if (unlikely(debug_count++ < 3)) {
            DEBUG_LOG("Not UDP: protocol=%u", ip_proto);
        }
        return false;
    }

    /* Calculate UDP payload offset */
    uint32_t ip_hdr_len         = ihl * 4;
    uint32_t udp_offset         = ETH_HDR_LEN + ip_hdr_len;
    uint32_t udp_payload_offset = udp_offset + UDP_HDR_LEN;

    if (unlikely(len < udp_payload_offset + ITO_SIG_OFFSET + ITO_SIG_LEN)) {
        return false;
    }

    /* Check destination UDP port if filtering enabled (default: 3842) */
    if (config->ito_port != 0) {
        uint16_t dst_port = (data[udp_offset + UDP_DST_PORT_OFFSET] << 8) |
                            data[udp_offset + UDP_DST_PORT_OFFSET + 1];
        if (unlikely(dst_port != config->ito_port)) {
            if (unlikely(debug_count++ < 3)) {
                DEBUG_LOG("Port mismatch: got %u, want %u", dst_port, config->ito_port);
            }
            return false;
        }
    }

    /* Check signatures based on filter mode */
    sig_filter_t filter = config->sig_filter;

    /*
     * ITO signatures are at offset 5 in UDP payload (5-byte ITO header)
     * RFC2544/Y.1564 signatures are at offset 0 (start of UDP payload)
     */
    const uint8_t *ito_sig    = &data[udp_payload_offset + ITO_SIG_OFFSET];
    const uint8_t *custom_sig = &data[udp_payload_offset]; /* Offset 0 for RFC2544/Y.1564 */

    if (unlikely(debug_count++ < 3)) {
        char sig_str[8];
        memcpy(sig_str, custom_sig, 7);
        /* cppcheck-suppress unreadVariable ; consumed by DEBUG_LOG below, which
           compiles to ((void)0) in the non-debug build (reflector.h), so
           cppcheck sees the terminator written and never read. */
        sig_str[7] = '\0';
        DEBUG_LOG("UDP payload signature (offset 0): '%s'", sig_str);
    }

    /* ITO signatures (NetAlly/Fluke/NETSCOUT) - at offset 5 */
    if (filter == SIG_FILTER_ALL || filter == SIG_FILTER_ITO || filter == SIG_FILTER_PROBEOT ||
        filter == SIG_FILTER_DATAOT || filter == SIG_FILTER_LATENCY) {
        bool matches = (filter == SIG_FILTER_ALL || filter == SIG_FILTER_ITO ||
                        filter == SIG_FILTER_PROBEOT) &&
                       memcmp(ito_sig, ITO_SIG_PROBEOT, ITO_SIG_LEN) == 0;
        matches = matches || ((filter == SIG_FILTER_ALL || filter == SIG_FILTER_ITO ||
                               filter == SIG_FILTER_DATAOT) &&
                              memcmp(ito_sig, ITO_SIG_DATAOT, ITO_SIG_LEN) == 0);
        matches = matches || ((filter == SIG_FILTER_ALL || filter == SIG_FILTER_ITO ||
                               filter == SIG_FILTER_LATENCY) &&
                              memcmp(ito_sig, ITO_SIG_LATENCY, ITO_SIG_LEN) == 0);
        if (matches) {
            DEBUG_LOG("ITO packet matched! len=%u", len);
            return true;
        }
    }

    /* Stem test master signatures - at offset 0 */
    if (filter == SIG_FILTER_ALL || filter == SIG_FILTER_CUSTOM || filter == SIG_FILTER_MSN) {
        if (is_test_master_signature(custom_sig)) {
            DEBUG_LOG("Test master packet matched! len=%u", len);
            return true;
        }
    }

    if (filter == SIG_FILTER_RFC2544 &&
        memcmp(custom_sig, RFC2544_SIGNATURE, RFC2544_SIG_LEN) == 0) {
        DEBUG_LOG("RFC2544 packet matched! len=%u", len);
        return true;
    }

    if (filter == SIG_FILTER_Y1564 && memcmp(custom_sig, Y1564_SIGNATURE, Y1564_SIG_LEN) == 0) {
        DEBUG_LOG("Y.1564 packet matched! len=%u", len);
        return true;
    }

    return false;
}

/*
 * Calculate IP header checksum (RFC 791)
 * Standard internet checksum algorithm for software fallback
 */
static uint16_t calculate_ip_checksum(const uint8_t *iph, uint32_t ihl_bytes)
{
    uint32_t sum   = 0;
    uint32_t count = ihl_bytes;

    /* Sum all 16-bit words, skipping checksum field */
    /* Use memcpy for safe unaligned access */
    for (uint32_t i = 0; i < count / 2; i++) {
        if (i != 5) { /* Skip checksum field at offset 10 (word 5) */
            uint16_t word;
            memcpy(&word, iph + i * 2, sizeof(word));
            sum += ntohs(word);
        }
    }

    /* Fold 32-bit sum to 16 bits */
    while (sum >> 16) {
        sum = (sum & 0xFFFF) + (sum >> 16);
    }

    return htons((uint16_t)~sum);
}

/*
 * Calculate UDP checksum (RFC 768)
 * Uses IP pseudo-header + UDP header + data
 */
static uint16_t calculate_udp_checksum(const uint8_t *iph, const uint8_t *udph, uint32_t udp_len)
{
    uint32_t sum = 0;

    /* IP pseudo-header for UDP checksum */
    const uint16_t *src_ip = (const uint16_t *)(iph + 12);
    const uint16_t *dst_ip = (const uint16_t *)(iph + 16);

    /* Sum source IP (2 words) */
    sum += ntohs(src_ip[0]);
    sum += ntohs(src_ip[1]);

    /* Sum destination IP (2 words) */
    sum += ntohs(dst_ip[0]);
    sum += ntohs(dst_ip[1]);

    /* Sum protocol (UDP) + UDP length */
    sum += IPPROTO_UDP;
    sum += udp_len;

    /* Sum UDP header + data (skip checksum field at offset 6) */
    const uint16_t *ptr = (const uint16_t *)udph;
    for (uint32_t i = 0; i < udp_len / 2; i++) {
        if (i != 3) { /* Skip UDP checksum field at offset 6 (word 3) */
            sum += ntohs(ptr[i]);
        }
    }

    /* Handle odd byte */
    if (udp_len & 1) {
        sum += (uint16_t)(udph[udp_len - 1]) << 8;
    }

    /* Fold 32-bit sum to 16 bits */
    while (sum >> 16) {
        sum = (sum & 0xFFFF) + (sum >> 16);
    }

    /* UDP checksum 0 means no checksum, use 0xFFFF instead */
    uint16_t checksum = (uint16_t)~sum;
    /* cppcheck-suppress knownConditionTrueFalse ; sum is folded from frame
     * bytes, so the complement can be zero; valueflow cannot see that. */
    return checksum == 0 ? htons(0xFFFF) : htons(checksum);
}

/*
 * Reflect packet with configurable mode and optional checksum
 *
 * Supports three reflection modes:
 * - REFLECT_MODE_MAC: Swap Ethernet MAC addresses only
 * - REFLECT_MODE_MAC_IP: Swap MAC + IP addresses
 * - REFLECT_MODE_ALL: Swap MAC + IP + UDP ports (default, full reflection)
 */
void reflect_packet_with_mode(uint8_t *data, uint32_t len, reflect_mode_t mode,
                              bool software_checksum)
{
    /* All modes require at least Ethernet header */
    if (len < ETH_HDR_LEN) {
        return;
    }

    /* Prefetch areas we'll modify */
    PREFETCH_WRITE(data);

    /* Swap Ethernet MAC addresses (all modes do this) */
    uint64_t temp_mac;
    memcpy(&temp_mac, &data[ETH_DST_OFFSET], 6);
    memcpy(&data[ETH_DST_OFFSET], &data[ETH_SRC_OFFSET], 6);
    memcpy(&data[ETH_SRC_OFFSET], &temp_mac, 6);

    if (mode == REFLECT_MODE_MAC) {
        /* MAC-only mode: done */
        return;
    }

    /* For MAC+IP and ALL modes, need IP header */
    if (len < ETH_HDR_LEN + IP_HDR_MIN_LEN) {
        return;
    }

    /* Get IP header length */
    uint8_t  ihl        = data[ETH_HDR_LEN + IP_VER_IHL_OFFSET] & 0x0F;
    uint32_t ip_hdr_len = ihl * 4;

    if (ip_hdr_len < IP_HDR_MIN_LEN || len < ETH_HDR_LEN + ip_hdr_len) {
        return;
    }

    /* Swap IP addresses */
    uint32_t ip_offset = ETH_HDR_LEN;
    uint32_t ip_src_val;
    uint32_t ip_dst_val;
    memcpy(&ip_src_val, &data[ip_offset + IP_SRC_OFFSET], 4);
    memcpy(&ip_dst_val, &data[ip_offset + IP_DST_OFFSET], 4);
    memcpy(&data[ip_offset + IP_SRC_OFFSET], &ip_dst_val, 4);
    memcpy(&data[ip_offset + IP_DST_OFFSET], &ip_src_val, 4);

    if (mode == REFLECT_MODE_MAC_IP) {
        /* MAC+IP mode: recalculate IP checksum if needed, then done */
        if (software_checksum) {
            uint8_t  *iph      = data + ETH_HDR_LEN;
            uint16_t *ip_check = (uint16_t *)(iph + 10);
            *ip_check          = 0;
            *ip_check          = calculate_ip_checksum(iph, ip_hdr_len);
        }
        return;
    }

    /* REFLECT_MODE_ALL: Also swap UDP ports */
    if (len < ETH_HDR_LEN + ip_hdr_len + UDP_HDR_LEN) {
        return;
    }

    uint32_t udp_offset = ETH_HDR_LEN + ip_hdr_len;
    uint16_t udp_src_val;
    uint16_t udp_dst_val;
    memcpy(&udp_src_val, &data[udp_offset + UDP_SRC_PORT_OFFSET], 2);
    memcpy(&udp_dst_val, &data[udp_offset + UDP_DST_PORT_OFFSET], 2);
    memcpy(&data[udp_offset + UDP_SRC_PORT_OFFSET], &udp_dst_val, 2);
    memcpy(&data[udp_offset + UDP_DST_PORT_OFFSET], &udp_src_val, 2);

    /* Recalculate checksums if software fallback enabled */
    if (software_checksum && len >= MIN_CHECKSUM_PACKET_LEN) {
        uint8_t *iph = data + ETH_HDR_LEN;

        /* Recalculate IP checksum */
        uint16_t *ip_check = (uint16_t *)(iph + 10);
        *ip_check          = 0;
        *ip_check          = calculate_ip_checksum(iph, ip_hdr_len);

        /* Recalculate UDP checksum */
        uint8_t *udph    = iph + ip_hdr_len;
        uint16_t udp_len = ntohs(*(uint16_t *)(udph + 4));

        if (len >= ETH_HDR_LEN + ip_hdr_len + udp_len) {
            uint16_t *udp_check = (uint16_t *)(udph + 6);
            *udp_check          = 0;
            *udp_check          = calculate_udp_checksum(iph, udph, udp_len);
        }
    }
}

/*
 * Get ITO signature type from packet
 *
 * Returns the specific ITO signature type for statistics tracking.
 * Assumes packet has been validated with is_ito_packet()
 */
sig_type_t get_ito_signature_type(const uint8_t *data, uint32_t len)
{
    /* Calculate UDP payload offset */
    uint8_t  ihl                = data[ETH_HDR_LEN + IP_VER_IHL_OFFSET] & 0x0F;
    uint32_t ip_hdr_len         = ihl * 4;
    uint32_t udp_payload_offset = ETH_HDR_LEN + ip_hdr_len + UDP_HDR_LEN;

    /* Safety check - need at least 12 bytes of UDP payload for ITO (5 header + 7 sig) */
    if (len < udp_payload_offset + ITO_SIG_OFFSET + ITO_SIG_LEN) {
        return SIG_TYPE_UNKNOWN;
    }

    /*
     * ITO signatures are at offset 5 in UDP payload (5-byte ITO header)
     * RFC2544/Y.1564 signatures are at offset 0 (start of UDP payload)
     */
    const uint8_t *ito_sig    = &data[udp_payload_offset + ITO_SIG_OFFSET];
    const uint8_t *custom_sig = &data[udp_payload_offset];

    /* ITO signatures (NetAlly/Fluke/NETSCOUT) - at offset 5 */
    if (memcmp(ito_sig, ITO_SIG_PROBEOT, ITO_SIG_LEN) == 0) {
        return SIG_TYPE_PROBEOT;
    } else if (memcmp(ito_sig, ITO_SIG_DATAOT, ITO_SIG_LEN) == 0) {
        return SIG_TYPE_DATAOT;
    } else if (memcmp(ito_sig, ITO_SIG_LATENCY, ITO_SIG_LEN) == 0) {
        return SIG_TYPE_LATENCY;
    }

    /* Stem test master signatures - at offset 0 */
    if (memcmp(custom_sig, RFC2544_SIGNATURE, RFC2544_SIG_LEN) == 0) {
        return SIG_TYPE_RFC2544;
    } else if (memcmp(custom_sig, Y1564_SIGNATURE, Y1564_SIG_LEN) == 0) {
        return SIG_TYPE_Y1564;
    } else if (is_test_master_signature(custom_sig)) {
        return SIG_TYPE_MSN;
    }

    return SIG_TYPE_UNKNOWN;
}

/*
 * Update per-signature statistics (inlined for performance)
 */
ALWAYS_INLINE void update_signature_stats(reflector_stats_t *stats, sig_type_t sig_type)
{
    switch (sig_type) {
    case SIG_TYPE_PROBEOT:
        stats->sig_probeot_count++;
        break;
    case SIG_TYPE_DATAOT:
        stats->sig_dataot_count++;
        break;
    case SIG_TYPE_LATENCY:
        stats->sig_latency_count++;
        break;
    case SIG_TYPE_RFC2544:
        stats->sig_rfc2544_count++;
        break;
    case SIG_TYPE_Y1564:
        stats->sig_y1564_count++;
        break;
    case SIG_TYPE_MSN:
        stats->sig_msn_count++;
        break;
    case SIG_TYPE_UNKNOWN:
    default:
        stats->sig_unknown_count++;
        break;
    }
}

/*
 * Update latency statistics (inlined for performance)
 */
ALWAYS_INLINE void update_latency_stats(latency_stats_t *latency, uint64_t latency_ns)
{
    latency->count++;
    latency->total_ns += latency_ns;

    if (unlikely(latency->count == 1)) {
        latency->min_ns = latency_ns;
        latency->max_ns = latency_ns;
    } else {
        if (unlikely(latency_ns < latency->min_ns)) {
            latency->min_ns = latency_ns;
        }
        if (unlikely(latency_ns > latency->max_ns)) {
            latency->max_ns = latency_ns;
        }
    }

    latency->avg_ns = (double)latency->total_ns / (double)latency->count;
}

/*
 * Update error statistics by category (inlined for performance)
 */
ALWAYS_INLINE void update_error_stats(reflector_stats_t *stats, error_category_t err_cat)
{
    switch (err_cat) {
    case ERR_RX_INVALID_MAC:
        stats->err_invalid_mac++;
        break;
    case ERR_RX_INVALID_ETHERTYPE:
        stats->err_invalid_ethertype++;
        break;
    case ERR_RX_INVALID_PROTOCOL:
        stats->err_invalid_protocol++;
        break;
    case ERR_RX_INVALID_SIGNATURE:
        stats->err_invalid_signature++;
        break;
    case ERR_RX_TOO_SHORT:
        stats->err_too_short++;
        break;
    case ERR_TX_FAILED:
        stats->err_tx_failed++;
        stats->tx_errors++; /* Update legacy counter */
        break;
    case ERR_RX_NOMEM:
        stats->err_nomem++;
        stats->rx_nomem++; /* Update legacy counter */
        break;
    default:
        break;
    }

    /* Update legacy rx_invalid counter */
    if (likely(err_cat >= ERR_RX_INVALID_MAC && err_cat <= ERR_RX_TOO_SHORT)) {
        stats->rx_invalid++;
    }
}

/*
 * Print statistics in JSON format
 */
void reflector_print_stats_json(const reflector_stats_t *stats)
{
    printf("{\n");
    printf("  \"packets\": {\n");
    printf("    \"received\": %" PRIu64 ",\n", stats->packets_received);
    printf("    \"reflected\": %" PRIu64 ",\n", stats->packets_reflected);
    printf("    \"dropped\": %" PRIu64 "\n", stats->packets_dropped);
    printf("  },\n");
    printf("  \"bytes\": {\n");
    printf("    \"received\": %" PRIu64 ",\n", stats->bytes_received);
    printf("    \"reflected\": %" PRIu64 "\n", stats->bytes_reflected);
    printf("  },\n");
    printf("  \"signatures\": {\n");
    printf("    \"probeot\": %" PRIu64 ",\n", stats->sig_probeot_count);
    printf("    \"dataot\": %" PRIu64 ",\n", stats->sig_dataot_count);
    printf("    \"latency\": %" PRIu64 ",\n", stats->sig_latency_count);
    printf("    \"rfc2544\": %" PRIu64 ",\n", stats->sig_rfc2544_count);
    printf("    \"y1564\": %" PRIu64 ",\n", stats->sig_y1564_count);
    printf("    \"msn\": %" PRIu64 ",\n", stats->sig_msn_count);
    printf("    \"unknown\": %" PRIu64 "\n", stats->sig_unknown_count);
    printf("  },\n");
    printf("  \"errors\": {\n");
    printf("    \"invalid_mac\": %" PRIu64 ",\n", stats->err_invalid_mac);
    printf("    \"invalid_ethertype\": %" PRIu64 ",\n", stats->err_invalid_ethertype);
    printf("    \"invalid_protocol\": %" PRIu64 ",\n", stats->err_invalid_protocol);
    printf("    \"invalid_signature\": %" PRIu64 ",\n", stats->err_invalid_signature);
    printf("    \"too_short\": %" PRIu64 ",\n", stats->err_too_short);
    printf("    \"tx_failed\": %" PRIu64 ",\n", stats->err_tx_failed);
    printf("    \"no_memory\": %" PRIu64 "\n", stats->err_nomem);
    printf("  },\n");
    printf("  \"latency\": {\n");
    printf("    \"count\": %" PRIu64 ",\n", stats->latency.count);
    printf("    \"min_ns\": %" PRIu64 ",\n", stats->latency.min_ns);
    printf("    \"max_ns\": %" PRIu64 ",\n", stats->latency.max_ns);
    printf("    \"avg_ns\": %.2f,\n", stats->latency.avg_ns);
    printf("    \"min_us\": %.2f,\n", stats->latency.min_ns / 1000.0);
    printf("    \"max_us\": %.2f,\n", stats->latency.max_ns / 1000.0);
    printf("    \"avg_us\": %.2f\n", stats->latency.avg_ns / 1000.0);
    printf("  },\n");
    printf("  \"performance\": {\n");
    printf("    \"pps\": %.2f,\n", stats->pps);
    printf("    \"mbps\": %.2f\n", stats->mbps);
    printf("  }\n");
    printf("}\n");
}

/*
 * Print statistics in CSV format
 */
void reflector_print_stats_csv(const reflector_stats_t *stats)
{
    printf("%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",", stats->packets_received,
           stats->packets_reflected, stats->packets_dropped, stats->bytes_received,
           stats->bytes_reflected);

    printf("%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",",
           stats->sig_probeot_count, stats->sig_dataot_count, stats->sig_latency_count,
           stats->sig_rfc2544_count, stats->sig_y1564_count, stats->sig_msn_count,
           stats->sig_unknown_count);

    printf("%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",%" PRIu64 ",",
           stats->err_invalid_mac, stats->err_invalid_ethertype, stats->err_invalid_protocol,
           stats->err_invalid_signature, stats->err_too_short, stats->err_tx_failed,
           stats->err_nomem);

    printf("%" PRIu64 ",%.2f,%.2f,%.2f,", stats->latency.count, stats->latency.min_ns / 1000.0,
           stats->latency.max_ns / 1000.0, stats->latency.avg_ns / 1000.0);

    printf("%.2f,%.2f\n", stats->pps, stats->mbps);
}

/*
 * Print statistics (dispatcher based on format)
 */
void reflector_print_stats_formatted(const reflector_stats_t *stats, stats_format_t format)
{
    switch (format) {
    case STATS_FORMAT_JSON:
        reflector_print_stats_json(stats);
        break;
    case STATS_FORMAT_CSV:
        reflector_print_stats_csv(stats);
        break;
    case STATS_FORMAT_TEXT:
    default:
        /* Text format is handled by main.c for historical reasons */
        break;
    }
}

/* Whether one VLAN tag (802.1Q or 802.1ad) lies between the addresses and the
 * EtherType. From the EtherType on, such a frame is an untagged one that starts
 * VLAN_HDR_LEN later. */
static bool is_vlan_tagged(const uint8_t *data, uint32_t len)
{
    if (len < ETH_HDR_LEN + VLAN_HDR_LEN) {
        return false;
    }
    uint16_t tpid = (uint16_t)(data[ETH_TYPE_OFFSET] << 8 | data[ETH_TYPE_OFFSET + 1]);
    return tpid == ETH_P_8021Q || tpid == ETH_P_8021AD;
}

/* Ending a session needs no better clock than the scheduler's, which is far
 * cheaper to read for every frame. It counts from the same start. */
#ifdef CLOCK_MONOTONIC_COARSE
#define SESSION_CLOCK CLOCK_MONOTONIC_COARSE
#else
#define SESSION_CLOCK CLOCK_MONOTONIC
#endif

/*
 * Answer a broadcast frame of the paired session, or leave it alone (ADR-0017).
 *
 * It must be to the broadcast address, from the session's test master, and carry
 * the broadcast signature and a tag made with the session's key. The answer goes to
 * the test master alone, from this interface, with a tag of its own, and says that
 * it is an answer, which no reflector answers. Changing that byte would need a new UDP checksum;
 * IPv4 lets a sender go without one. stem_xdp_reflect.bpf.c does the same.
 */
static bool answer_broadcast(uint8_t *data, uint32_t len, const reflector_config_t *config)
{
    static const uint8_t broadcast[6] = {0xff, 0xff, 0xff, 0xff, 0xff, 0xff};
    uint8_t             *payload      = data + ETH_HDR_LEN + IP_HDR_MIN_LEN + UDP_HDR_LEN;
    if (len < ETH_HDR_LEN + IP_HDR_MIN_LEN + UDP_HDR_LEN + BROADCAST_MIN_PAYLOAD ||
        memcmp(&data[ETH_DST_OFFSET], broadcast, sizeof(broadcast)) != 0 ||
        memcmp(&data[ETH_SRC_OFFSET], config->broadcast_peer, 6) != 0 ||
        data[ETH_TYPE_OFFSET] != 0x08 || data[ETH_TYPE_OFFSET + 1] != 0x00 ||
        data[ETH_HDR_LEN] != 0x45 || data[ETH_HDR_LEN + 9] != IPPROTO_UDP ||
        ((data[ETH_HDR_LEN + 6] & 0x3f) | data[ETH_HDR_LEN + 7]) != 0) { /* a fragment */
        return false;
    }
    uint8_t *ip  = data + ETH_HDR_LEN;
    uint8_t *udp = ip + IP_HDR_MIN_LEN;
    if ((config->ito_port != 0 && (udp[2] << 8 | udp[3]) != config->ito_port) ||
        memcmp(payload, BROADCAST_SIGNATURE, BROADCAST_SIG_LEN) != 0) {
        return false;
    }
    const stem_broadcast_tags_t tags =
        stem_broadcast_tags(&config->broadcast_key, payload + BROADCAST_STAMP_OFFSET);
    struct timespec now;
    if (!stem_has_tag(payload + BROADCAST_TAG_OFFSET, tags.frame) ||
        clock_gettime(SESSION_CLOCK, &now) != 0 ||
        (uint64_t)now.tv_sec * 1000000000ULL + (uint64_t)now.tv_nsec >=
            config->broadcast_until_ns) {
        return false;
    }

    memcpy(&data[ETH_DST_OFFSET], config->broadcast_peer, 6);
    memcpy(&data[ETH_SRC_OFFSET], config->mac, 6);
    uint8_t swapped[8];
    memcpy(swapped, ip + 16, 4);
    memcpy(swapped + 4, ip + 12, 4);
    memcpy(ip + 12, swapped, sizeof(swapped));
    memcpy(swapped, udp + 2, 2);
    memcpy(swapped + 2, udp, 2);
    memcpy(udp, swapped, 4);
    udp[6]                         = 0;
    udp[7]                         = 0;
    payload[BROADCAST_KIND_OFFSET] = (uint8_t)BROADCAST_ANSWER_SIGNATURE[BROADCAST_KIND_OFFSET];
    stem_put_tag(payload + BROADCAST_TAG_OFFSET, tags.answer);
    return true;
}

static bool reflect_untagged(uint8_t *data, uint32_t len, const reflector_config_t *config,
                             sig_type_t *sig_type)
{
    if (__atomic_load_n(&config->broadcast_session, __ATOMIC_ACQUIRE) &&
        answer_broadcast(data, len, config)) {
        *sig_type = SIG_TYPE_BROADCAST;
        return true;
    }
    if (!is_ito_packet(data, len, config)) {
        return false;
    }
    *sig_type = get_ito_signature_type(data, len);
    if (*sig_type == SIG_TYPE_PROBEOT || *sig_type == SIG_TYPE_DATAOT ||
        *sig_type == SIG_TYPE_LATENCY) {
        reflect_netally_packet(data, len, config->reflect_mode);
    } else {
        reflect_packet_with_mode(data, len, config->reflect_mode, config->software_checksum);
    }
    return true;
}

/*
 * The worker's answer to one frame: classify it, and when it is reflected,
 * rewrite it in place through the path its signature selects. NetAlly frames
 * always get their checksums recomputed (reflect_netally_packet); the rest
 * follow software_checksum. A VLAN tag stays as it came: its place is lent to
 * the addresses while the frame is answered like an untagged one. The in-kernel
 * program mirrors exactly this (src/bpf/stem_xdp_reflect.bpf.c), and the
 * differential fuzz holds it to it.
 */
bool reflect_frame(uint8_t *data, uint32_t len, const reflector_config_t *config,
                   sig_type_t *sig_type)
{
    if (!is_vlan_tagged(data, len)) {
        return reflect_untagged(data, len, config, sig_type);
    }
    uint8_t tag[VLAN_HDR_LEN];
    memcpy(tag, data + ETH_TYPE_OFFSET, sizeof(tag));
    memmove(data + VLAN_HDR_LEN, data, ETH_TYPE_OFFSET);
    bool reflected = reflect_untagged(data + VLAN_HDR_LEN, len - VLAN_HDR_LEN, config, sig_type);
    memmove(data, data + VLAN_HDR_LEN, ETH_TYPE_OFFSET);
    memcpy(data + ETH_TYPE_OFFSET, tag, sizeof(tag));
    return reflected;
}

/*
 * Write the full UDP checksum of an IPv4 frame whose checksum the kernel left
 * partial. A sender on the same host hands its frame over with only the
 * pseudo-header sum filled in (CHECKSUM_PARTIAL) and the NIC is expected to
 * finish it; a veth has no NIC, so the reflector must, or the receiver drops
 * every reply as corrupt. Frames that are not complete IPv4 UDP are left
 * alone.
 */
void complete_udp_checksum(uint8_t *data, uint32_t len)
{
    if (is_vlan_tagged(data, len)) {
        data += VLAN_HDR_LEN;
        len -= VLAN_HDR_LEN;
    }
    if (len < ETH_HDR_LEN + IP_HDR_MIN_LEN + UDP_HDR_LEN ||
        ((data[ETH_TYPE_OFFSET] << 8) | data[ETH_TYPE_OFFSET + 1]) != ETH_P_IP) {
        return;
    }
    uint8_t *iph = data + ETH_HDR_LEN;
    uint32_t ihl = (uint32_t)(iph[IP_VER_IHL_OFFSET] & 0x0F) * 4;
    if ((iph[IP_VER_IHL_OFFSET] >> 4) != 4 || ihl < IP_HDR_MIN_LEN ||
        iph[IP_PROTO_OFFSET] != IPPROTO_UDP || len < ETH_HDR_LEN + ihl + UDP_HDR_LEN) {
        return;
    }
    uint8_t *udph    = iph + ihl;
    uint32_t udp_len = ((uint32_t)udph[4] << 8) | udph[5];
    if (udp_len < UDP_HDR_LEN || udp_len > len - ETH_HDR_LEN - ihl) {
        return;
    }
    uint16_t checksum = calculate_udp_checksum(iph, udph, udp_len);
    memcpy(udph + 6, &checksum, sizeof(checksum));
}
