/*
 * reflector.h - Core data structures and definitions for packet reflector
 *
 * Copyright (c) 2025 Mustard Seed Networks. All rights reserved.
 * High-performance packet reflector for network test tools
 */

#ifndef REFLECTOR_H
#define REFLECTOR_H

#include <stdatomic.h>
#include <stdbool.h>
#include <stdint.h>

#include <sys/types.h>

/* Threading support: GCD workers on macOS, pthread synchronization everywhere. */
#include <pthread.h>
#ifdef __APPLE__
#include <dispatch/dispatch.h>
#endif

/* Test master signatures and version information */
#include "stem_broadcast.h"
#include "stem_packet_path.h"
#include "stem_reflect_defs.h"
#include "version_generated.h"

/* Compiler hints for branch prediction */
#ifdef __GNUC__
#define likely(x)   __builtin_expect(!!(x), 1)
#define unlikely(x) __builtin_expect(!!(x), 0)
#else
#define likely(x)   (x)
#define unlikely(x) (x)
#endif

/* Force inline for hot path functions */
#ifdef __GNUC__
#define ALWAYS_INLINE __attribute__((always_inline)) inline
#else
#define ALWAYS_INLINE inline
#endif

/* Memory prefetch hints */
#ifdef __GNUC__
#define PREFETCH_READ(addr)  __builtin_prefetch(addr, 0, 3)
#define PREFETCH_WRITE(addr) __builtin_prefetch(addr, 1, 3)
#else
#define PREFETCH_READ(addr)  ((void)0)
#define PREFETCH_WRITE(addr) ((void)0)
#endif

/* Debug logging */
#ifdef ENABLE_HOT_PATH_DEBUG
#define DEBUG_LOG(fmt, ...) reflector_log(LOG_DEBUG, fmt, ##__VA_ARGS__)
#else
#define DEBUG_LOG(fmt, ...) ((void)0)
#endif

/* Configuration constants - NOLINT: C macros are correct for compile-time constants */
// NOLINTBEGIN(cppcoreguidelines-macro-to-enum,modernize-macro-to-enum)
#define MAX_IFNAME_LEN      16
#define MAX_WORKERS         16
#define BATCH_SIZE          64
#define WORKER_RT_PRIORITY  10 /* SCHED_FIFO priority of a worker (unit: LimitRTPRIO) */
#define STATS_FLUSH_BATCHES 8
#define FRAME_SIZE          4096
#define NUM_FRAMES          4096
#define UMEM_SIZE           (NUM_FRAMES * FRAME_SIZE)

/* Ethernet frame offsets */
#define ETH_DST_OFFSET  0
#define ETH_SRC_OFFSET  6
#define ETH_TYPE_OFFSET 12
#define ETH_HDR_LEN     14

/* IPv4 header offsets */
#define IP_VER_IHL_OFFSET 0
#define IP_PROTO_OFFSET   9
#define IP_SRC_OFFSET     12
#define IP_DST_OFFSET     16
#define IP_HDR_MIN_LEN    20

/* UDP header offsets */
#define UDP_SRC_PORT_OFFSET 0
#define UDP_DST_PORT_OFFSET 2
#define UDP_HDR_LEN         8

/* EtherType values */
#ifndef ETH_P_IP
#define ETH_P_IP 0x0800
#endif
#ifndef ETH_P_IPV6
#define ETH_P_IPV6 0x86DD
#endif
#ifndef ETH_P_8021Q
#define ETH_P_8021Q 0x8100
#endif
#ifndef ETH_P_8021AD
#define ETH_P_8021AD 0x88A8
#endif

/* VLAN header */
#define VLAN_HDR_LEN 4

/* IPv6 header offsets */
#define IPV6_HDR_LEN    40
#define IPV6_SRC_OFFSET 8
#define IPV6_DST_OFFSET 24
#define IPV6_ADDR_LEN   16

/* IP Protocol values */
#if !defined(__linux__) && !defined(IPPROTO_UDP)
#define IPPROTO_UDP 17
#endif

/* ITO test packet standard port */
#define ITO_UDP_PORT 3842

/* NetAlly OUI prefix */
#define NETALLY_OUI_BYTE0 0x00
#define NETALLY_OUI_BYTE1 0xc0
#define NETALLY_OUI_BYTE2 0x17

/* Minimum software checksum packet length */
#define MIN_CHECKSUM_PACKET_LEN 42
// NOLINTEND(cppcoreguidelines-macro-to-enum,modernize-macro-to-enum)

/* Legacy alias */
typedef sig_type_t ito_sig_type_t;
#define ITO_SIG_TYPE_PROBEOT SIG_TYPE_PROBEOT
#define ITO_SIG_TYPE_DATAOT  SIG_TYPE_DATAOT
#define ITO_SIG_TYPE_LATENCY SIG_TYPE_LATENCY
#define ITO_SIG_TYPE_UNKNOWN SIG_TYPE_UNKNOWN
#define ITO_SIG_TYPE_COUNT   SIG_TYPE_COUNT

/* Error category types */
typedef enum {
    ERR_RX_INVALID_MAC = 0,
    ERR_RX_INVALID_ETHERTYPE,
    ERR_RX_INVALID_PROTOCOL,
    ERR_RX_INVALID_SIGNATURE,
    ERR_RX_TOO_SHORT,
    ERR_TX_FAILED,
    ERR_RX_NOMEM,
    ERR_CATEGORY_COUNT
} error_category_t;

/* Latency statistics */
typedef struct {
    uint64_t count;
    uint64_t total_ns;
    uint64_t min_ns;
    uint64_t max_ns;
    double   avg_ns;
} latency_stats_t;

/* Statistics structure */
typedef struct {
    uint64_t packets_received;
    uint64_t packets_reflected;
    uint64_t packets_dropped;
    uint64_t bytes_received;
    uint64_t bytes_reflected;

    uint64_t sig_probeot_count;
    uint64_t sig_dataot_count;
    uint64_t sig_latency_count;
    uint64_t sig_rfc2544_count;
    uint64_t sig_y1564_count;
    uint64_t sig_msn_count;
    uint64_t sig_unknown_count;

    /* Answers to a paired session's broadcast frames, also in the totals above. */
    uint64_t broadcast_answers;
    uint64_t broadcast_bytes;

    uint64_t err_invalid_mac;
    uint64_t err_invalid_ethertype;
    uint64_t err_invalid_protocol;
    uint64_t err_invalid_signature;
    uint64_t err_too_short;
    uint64_t err_tx_failed;
    uint64_t err_nomem;

    uint64_t rx_invalid;
    uint64_t rx_nomem;
    uint64_t tx_errors;
    uint64_t poll_timeout;

    latency_stats_t latency;

    double pps;
    double mbps;

    uint64_t start_time_ns;
    uint64_t last_update_ns;
} reflector_stats_t;

/* Statistics output format */
typedef enum {
    STATS_FORMAT_TEXT,
    STATS_FORMAT_JSON,
    STATS_FORMAT_CSV
} stats_format_t;

/* Configuration structure */
typedef struct {
    char           ifname[MAX_IFNAME_LEN];
    int            ifindex;
    uint8_t        mac[6];
    int            num_workers;
    bool           enable_stats;
    bool           zero_copy;
    int            batch_size;
    int            frame_size;
    int            num_frames;
    int            mtu; /* sizes the receive buffers; 0 = standard Ethernet */
    int            queue_id;
    int            poll_timeout_ms;
    bool           measure_latency;
    stats_format_t stats_format;
    int            stats_interval_sec;
    int            cpu_affinity;
    bool           use_huge_pages;
    bool           software_checksum;
    bool           force_packet; /* skip XDP: two dataplanes on one veth pair in tests */

    uint16_t ito_port;
    bool     filter_oui;
    uint8_t  oui[3];

    /* The paired session whose broadcast frames are answered (ADR-0017). The one
     * setting that changes while the reflector runs: read broadcast_session with
     * acquire order before the others. */
    bool                 broadcast_session;
    uint8_t              broadcast_peer[6];  /* The test master's own address */
    stem_broadcast_key_t broadcast_key;      /* Marks its frames and their answers */
    uint64_t             broadcast_until_ns; /* CLOCK_MONOTONIC; no answer after it */

    reflect_mode_t reflect_mode;
    sig_filter_t   sig_filter;
} reflector_config_t;

/* Packet descriptor */
typedef struct {
    uint8_t *data;
    uint32_t len;
    uint64_t addr;
    uint64_t timestamp;
    /* The kernel left the UDP checksum partial (a same-host sender's
     * CHECKSUM_PARTIAL frame, TP_STATUS_CSUMNOTREADY): the reflector must
     * complete it before transmitting, or the receiver drops the reply. */
    bool csum_partial;
} packet_t;

/* Platform-specific context */
typedef struct platform_ctx platform_ctx_t;

/* Worker thread context */
typedef struct {
    int                 worker_id;
    int                 queue_id;
    int                 cpu_id;
    platform_ctx_t     *pctx;
    reflector_config_t *config;
    reflector_stats_t   stats;
    pthread_mutex_t     stats_mutex;
    bool                stats_mutex_initialized;
    bool                thread_started;
    atomic_bool         running;
    /* Set by the platform's init: the XDP attach mode and bind reached, or
     * the XDP step that failed. */
    stem_xdp_attach_t  xdp_attach;
    bool               zero_copy;
    stem_xdp_failure_t xdp_failure;
    /* The worker's SCHED_FIFO result: 0, its errno, or -1 before it runs. */
    atomic_int realtime_rc;
} worker_ctx_t;

/* Reflector context */
typedef struct {
    reflector_config_t config;
    platform_ctx_t   **platform_contexts;
    worker_ctx_t      *workers;
#ifdef __APPLE__
    dispatch_group_t  worker_group;
    dispatch_queue_t *worker_queues;
#else
    pthread_t *worker_tids;
#endif
    reflector_stats_t  global_stats;
    atomic_bool        running;
    int                num_workers;
    stem_packet_path_t packet_path;
    /* Holds the port in promiscuous mode while the reflector runs; -1 without. */
    int promiscuous_fd;
    /* Hears frames for other hosts until reflector_stop_listening; -1 without. */
    int  elsewhere_fd;
    bool promiscuous_refused;
    /* The in-kernel program when it answers the frames (ADR-0014 §3); the
     * workers then run no threads. */
    struct stem_xdp_reflect *xdp_reflect;
} reflector_ctx_t;

/* Platform abstraction interface */
typedef struct {
    const char *name;
    int (*init)(const reflector_ctx_t *rctx, worker_ctx_t *wctx);
    void (*cleanup)(worker_ctx_t *wctx);
    int (*recv_batch)(worker_ctx_t *wctx, packet_t *pkts, int max_pkts);
    /* Takes ownership of every buffer it is given, sent or not. */
    int (*send_batch)(worker_ctx_t *wctx, packet_t *pkts, int num_pkts);
    /* Returns received buffers that are not passed to send_batch. */
    void (*release_batch)(worker_ctx_t *wctx, const packet_t *pkts, int num_pkts);
    /* Frames the kernel dropped for this worker's socket since the previous
     * call: ones it received but had no room to hand to the reflector. The
     * caller holds the worker's stats_mutex. */
    uint64_t (*take_kernel_drops)(const worker_ctx_t *wctx);
} platform_ops_t;

/* Function declarations */
int  reflector_init(reflector_ctx_t *rctx, const char *ifname);
void reflector_cleanup(reflector_ctx_t *rctx);
/* Returns 0, or a negative errno naming the failure (-EPERM: no CAP_NET_RAW). */
int  reflector_start(reflector_ctx_t *rctx);
void reflector_stop(reflector_ctx_t *rctx);
int  reflector_set_config(reflector_ctx_t *rctx, const reflector_config_t *config);
/* Answer the broadcast frames from `peer` that `key` marks for the next `for_ns`,
 * or none when `peer` is NULL. Works while the reflector runs. 0 or a negative
 * errno; after an error the XDP program may still answer, until its time is over. */
int  reflector_set_broadcast_session(reflector_ctx_t *rctx, const uint8_t *peer,
                                     const uint8_t key[BROADCAST_KEY_LEN], uint64_t for_ns);
int  reflector_update_filter(reflector_ctx_t *rctx, uint16_t port, sig_filter_t signature_filter);
void reflector_get_config(const reflector_ctx_t *rctx, reflector_config_t *config);
void reflector_get_stats(const reflector_ctx_t *rctx, reflector_stats_t *stats);
/* Whether a frame for the reflector's port arrived for another host's address since the
 * last such frame was read; that address goes to mac. */
bool reflector_frame_elsewhere(const reflector_ctx_t *rctx, uint8_t mac[6]);
/* Listening costs a filter run for every frame, so it ends once it has nothing to add. */
void reflector_stop_listening(reflector_ctx_t *rctx);
/* The packet path reached by the last start (ADR-0014 §4). */
void reflector_get_packet_path(const reflector_ctx_t *rctx, stem_packet_path_t *path);
void reflector_reset_stats(reflector_ctx_t *rctx);

int      get_interface_index(const char *ifname);
int      get_interface_mac(const char *ifname, uint8_t mac[6]);
int      get_num_rx_queues(const char *ifname);
void     print_nic_recommendations(const char *ifname);
int      get_nic_vendor(const char *ifname, uint16_t *vendor_id, uint16_t *device_id);
int      get_nic_speed(const char *ifname);
void     print_af_packet_warning(const char *ifname);
void     print_recommended_nics(void);
int      select_worker_cpu(int worker_id, int num_workers);
int      worker_set_realtime(void);
uint64_t get_timestamp_ns(void);
#ifdef __linux__
#include <sched.h>
int  pick_worker_cpu(const cpu_set_t *allowed, int worker_id, int num_workers);
bool interface_is_veth(const char *ifname);
int  xdp_check_mtu(const reflector_config_t *cfg, stem_xdp_failure_t *fail);
#endif

bool           is_ito_packet(const uint8_t *data, uint32_t len, const reflector_config_t *config);
ito_sig_type_t get_ito_signature_type(const uint8_t *data, uint32_t len);
void           reflect_packet_inplace(uint8_t *data, uint32_t len);
void           reflect_packet_with_checksum(uint8_t *data, uint32_t len, bool software_checksum);
void           reflect_packet_with_mode(uint8_t *data, uint32_t len, reflect_mode_t mode,
                                        bool software_checksum);
void           reflect_netally_packet(uint8_t *data, uint32_t len, reflect_mode_t mode);
void           complete_udp_checksum(uint8_t *data, uint32_t len);
bool           reflect_frame(uint8_t *data, uint32_t len, const reflector_config_t *config,
                             sig_type_t *sig_type);
void reflect_packet_ipv6(uint8_t *data, uint32_t len, reflect_mode_t mode, bool software_checksum);

void update_signature_stats(reflector_stats_t *stats, ito_sig_type_t sig_type);
void update_latency_stats(latency_stats_t *latency, uint64_t latency_ns);
void update_error_stats(reflector_stats_t *stats, error_category_t err_cat);
int  packet_platform_set_guard_port(worker_ctx_t *wctx, uint16_t port);
void reflector_print_stats_formatted(const reflector_stats_t *stats, stats_format_t format);
void reflector_print_stats_json(const reflector_stats_t *stats);
void reflector_print_stats_csv(const reflector_stats_t *stats);

const platform_ops_t *get_platform_ops(void);

typedef enum {
    LOG_DEBUG,
    LOG_INFO,
    LOG_WARN,
    LOG_ERROR
} log_level_t;
void reflector_log(log_level_t level, const char *fmt, ...);
void reflector_set_log_level(log_level_t level);

#endif /* REFLECTOR_H */
