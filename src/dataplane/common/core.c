/**
 * @file core.c
 * @brief RFC 2544 Test Master Core Implementation
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 *
 * This file implements the main test orchestration logic:
 * - Context management
 * - Platform abstraction
 * - Test execution coordination
 */

#include <errno.h>
#include <inttypes.h>
#include <math.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>

#include <net/if.h>
#include <pthread.h>
#include <unistd.h>

#include "platform_config.h"
#include "rfc2544.h"
#include "rfc2544_internal.h"
#include "stem_errno.h"
#include "stem_integrity.h"
#include "stem_pattern.h"

#if PLATFORM_LINUX
#include <linux/ethtool.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/socket.h>

#endif

rfc2544_config_t *rfc2544_config_alloc_default(void)
{
    rfc2544_config_t *config = calloc(1, sizeof(*config));
    if (config) {
        rfc2544_default_config(config);
    }
    return config;
}

void rfc2544_config_free(rfc2544_config_t *config)
{
    free(config);
}

/* Platform operations interface */
struct platform_ops {
    const char *name;
    int (*init)(rfc2544_ctx_t *ctx, worker_ctx_t *wctx);
    void (*cleanup)(worker_ctx_t *wctx);
    int (*send_batch)(worker_ctx_t *wctx, packet_t *pkts, int count);
    int (*recv_batch)(worker_ctx_t *wctx, packet_t *pkts, int max_count);
    void (*release_batch)(worker_ctx_t *wctx, packet_t *pkts, int count);
    uint64_t (*get_tx_timestamp)(worker_ctx_t *wctx, packet_t *pkt);
    uint64_t (*get_rx_timestamp)(worker_ctx_t *wctx, packet_t *pkt);
    uint64_t (*take_kernel_drops)(worker_ctx_t *wctx);
    uint64_t (*tx_waiting)(worker_ctx_t *wctx);
};

/* Forward declarations for packet.c */
typedef struct __attribute__((packed)) {
    uint8_t  signature[RFC2544_SIG_LEN];
    uint32_t seq_num;
    uint64_t timestamp;
} rfc2544_payload_t;

typedef struct __attribute__((packed)) {
    uint8_t  signature[7];
    uint32_t seq_num;
    uint64_t timestamp;
    uint32_t stream_id;
    uint8_t  flags;
} custom_payload_t;

rfc2544_payload_t *rfc2544_create_packet_template(uint8_t *buffer, uint32_t frame_size,
                                                  const uint8_t *src_mac, const uint8_t *dst_mac,
                                                  uint32_t src_ip, uint32_t dst_ip,
                                                  uint16_t src_port, uint16_t dst_port,
                                                  uint8_t dscp, vlan_tag_t tag);
custom_payload_t  *custom_create_packet_template(uint8_t *buffer, uint32_t frame_size,
                                                 const uint8_t *src_mac, const uint8_t *dst_mac,
                                                 uint32_t src_ip, uint32_t dst_ip, uint16_t src_port,
                                                 uint16_t dst_port, uint32_t stream_id,
                                                 const char *signature, uint8_t dscp,
                                                 vlan_tag_t tag);
void     rfc2544_stamp_packet(rfc2544_payload_t *payload, uint32_t seq_num, uint64_t timestamp_ns);
void     custom_stamp_packet(custom_payload_t *payload, uint32_t seq_num, uint64_t timestamp_ns);
bool     rfc2544_is_valid_response(const uint8_t *data, uint32_t len);
bool     custom_is_valid_response(const uint8_t *data, uint32_t len, const char *signature);
uint32_t rfc2544_get_seq_num(const uint8_t *data, uint32_t len);
uint32_t custom_get_seq_num(const uint8_t *data, uint32_t len, const char *signature);
uint64_t rfc2544_get_tx_timestamp(const uint8_t *data, uint32_t len);
uint64_t custom_get_tx_timestamp(const uint8_t *data, uint32_t len, const char *signature);

/* Forward declarations for pacing.c */
typedef struct pacing_ctx  pacing_ctx_t;
typedef struct trial_timer trial_timer_t;

pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct);
void          pacing_set_rate(pacing_ctx_t *ctx, double rate_pct);
void          pacing_set_busy_wait(pacing_ctx_t *ctx, bool enable);
bool          pacing_due(const pacing_ctx_t *ctx);
uint64_t      pacing_host_frames(const pacing_ctx_t *ctx);
uint64_t      pacing_frames_given_up(const pacing_ctx_t *ctx);
void          pacing_standing_wait(const pacing_ctx_t *ctx, standing_wait_t *wait);
double        pacing_rate_pct(const pacing_ctx_t *ctx);
uint32_t      pacing_wait(pacing_ctx_t *ctx, uint32_t max, uint64_t *now_ns);
bool          pacing_look_due(const pacing_ctx_t *ctx);
bool          pacing_learns_card(const pacing_ctx_t *ctx);
void          pacing_note_waiting(pacing_ctx_t *ctx, uint64_t wire_bytes);
void          pacing_note_sent(pacing_ctx_t *ctx, uint32_t frames, uint64_t wire_bytes);
void          pacing_note_refused(pacing_ctx_t *ctx, uint32_t frames);
void          pacing_record_tx(pacing_ctx_t *ctx, uint32_t packets, uint32_t bytes);
void          pacing_get_rate(const pacing_ctx_t *ctx, double *pps, double *mbps);
void          pacing_reset(pacing_ctx_t *ctx);
void          pacing_destroy(pacing_ctx_t *ctx);

trial_timer_t *trial_timer_create(uint32_t duration_sec, uint32_t warmup_sec);
void           trial_timer_start(trial_timer_t *timer);
bool           trial_timer_expired(trial_timer_t *timer);
bool           trial_timer_in_warmup(const trial_timer_t *timer);
double         trial_timer_elapsed(const trial_timer_t *timer);
void           trial_timer_destroy(trial_timer_t *timer);

/*
 * calc_max_pps comes from rfc2544_internal.h and the y1564_* entry points from
 * rfc2544.h; both are included above. Re-declaring them here duplicated the
 * signatures with nothing keeping the copies in step with the originals.
 */

/* struct rfc2544_ctx is defined in rfc2544_internal.h */

/* Global log level */
static log_level_t g_log_level = LOG_INFO;

/* ============================================================================
 * Logging
 * ============================================================================ */

void rfc2544_set_log_level(log_level_t level)
{
    g_log_level = level;
}

void rfc2544_log(log_level_t level, const char *fmt, ...)
{
    if (level > g_log_level) {
        return;
    }

    const char     *level_str[] = {"ERROR", "WARN", "INFO", "DEBUG"};
    const size_t    num_levels  = sizeof(level_str) / sizeof(level_str[0]);
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);

    /* Bounds check level to prevent array overrun */
    const char *level_name = (level < num_levels) ? level_str[level] : "???";
    fprintf(stderr, "[%ld.%03ld] [%s] ", ts.tv_sec, ts.tv_nsec / 1000000, level_name);

    va_list args;
    va_start(args, fmt);
    vfprintf(stderr, fmt, args);
    va_end(args);

    fprintf(stderr, "\n");
}

/* ============================================================================
 * Platform Selection
 * ============================================================================ */

#if HAVE_AF_XDP
extern const platform_ops_t *get_dataplane_xdp_platform_ops(void);
#endif

#if PLATFORM_LINUX
extern const platform_ops_t *get_dataplane_packet_platform_ops(void);
#endif

const platform_ops_t *rfc2544_preferred_platform(void)
{
#if HAVE_AF_XDP
    return get_dataplane_xdp_platform_ops();
#elif PLATFORM_LINUX
    return get_dataplane_packet_platform_ops();
#else
    return NULL;
#endif
}

static const platform_ops_t *select_platform(const rfc2544_ctx_t *ctx)
{
    (void)ctx;
#if PLATFORM_LINUX
    /* Force AF_PACKET for veth/testing compatibility */
    if (ctx->config.force_packet) {
        rfc2544_log(LOG_INFO, "AF_PACKET forced (for veth/testing)");
        return get_dataplane_packet_platform_ops();
    }
#endif

    const platform_ops_t *preferred = rfc2544_preferred_platform();
    if (!preferred) {
        rfc2544_log(LOG_ERROR, "No supported platform available");
        return NULL;
    }
    return preferred;
}

const platform_ops_t *rfc2544_fallback_platform(const platform_ops_t *tried)
{
#if HAVE_AF_XDP && PLATFORM_LINUX
    /* HAVE_AF_XDP only records that <linux/if_xdp.h> was present at build time;
     * the running host may still have no UMEM. The reflector degrades to
     * AF_PACKET in that case (src/reflector/core.c) and so must the test
     * master. AF_PACKET itself is the last resort. */
    if (tried == get_dataplane_xdp_platform_ops()) {
        return get_dataplane_packet_platform_ops();
    }
#endif
    (void)tried;
    return NULL;
}

/* ============================================================================
 * Utility Functions
 * ============================================================================ */

void rfc2544_default_config(rfc2544_config_t *config)
{
    memset(config, 0, sizeof(*config));

    /* Defaults */
    config->test_type          = TEST_THROUGHPUT;
    config->frame_size         = 0; /* All standard sizes */
    config->include_jumbo      = false;
    config->trial_duration_sec = 60;
    config->warmup_sec         = 2;

    /* Throughput test */
    config->initial_rate_pct = 100.0;
    config->resolution_pct   = 0.1;
    config->max_iterations   = 20;
    config->acceptable_loss  = 0.0;

    /* Latency test */
    config->latency_samples    = 1000;
    config->latency_load_count = 10;
    for (int i = 0; i < 10; i++) {
        config->latency_load_pct[i] = (i + 1) * 10.0; /* 10%, 20%, ..., 100% */
    }

    /* Frame loss test */
    config->loss_start_pct = 100.0;
    config->loss_end_pct   = 10.0;
    config->loss_step_pct  = 10.0;

    /* Output */
    config->verbose = false;

    /* Rate control */
    config->use_pacing = true;

    /* Y.1564 reads its step table and step duration from here, and the daemon
     * builds every context from this function, so without it every step ran at
     * 0 % of the CIR (#1411). */
    y1564_default_config(&config->y1564);
}

uint64_t rfc2544_calc_pps(uint64_t line_rate, uint32_t frame_size)
{
    /* Ethernet overhead: preamble (8) + IFG (12) = 20 bytes */
    uint32_t wire_size       = frame_size + 20;
    uint64_t bits_per_packet = (uint64_t)wire_size * 8;
    return line_rate / bits_per_packet;
}

uint64_t rfc2544_get_line_rate(const char *interface)
{
#if PLATFORM_LINUX
    /* Try sysfs first - most reliable on modern Linux */
    char path[256];
    snprintf(path, sizeof(path), "/sys/class/net/%s/speed", interface);

    FILE *f = fopen(path, "r");
    if (f) {
        int speed_mbps = 0;
        if (fscanf(f, "%d", &speed_mbps) == 1 && speed_mbps > 0) {
            fclose(f);
            rfc2544_log(LOG_DEBUG, "Interface %s speed: %d Mbps (from sysfs)", interface,
                        speed_mbps);
            return (uint64_t)speed_mbps * 1000000ULL;
        }
        fclose(f);
    }

    /* Try ethtool ioctl as fallback */
    int sock = socket(AF_INET, SOCK_DGRAM, 0);
    if (sock >= 0) {
        struct ifreq       ifr;
        struct ethtool_cmd ecmd;

        memset(&ifr, 0, sizeof(ifr));
        memset(&ecmd, 0, sizeof(ecmd));
        strncpy(ifr.ifr_name, interface, IFNAMSIZ - 1);

        ecmd.cmd     = ETHTOOL_GSET;
        ifr.ifr_data = (void *)&ecmd;

        const int answered = ioctl(sock, SIOCETHTOOL, &ifr);
        close(sock);
        if (answered == 0) {
            /* ethtool_cmd_speed() overflows an int on an unknown speed, which is all ones. */
            const uint32_t speed = (uint32_t)ecmd.speed_hi << 16 | ecmd.speed;
            if (speed != (uint32_t)-1 && speed > 0) {
                rfc2544_log(LOG_DEBUG, "Interface %s speed: %u Mbps (from ethtool)", interface,
                            speed);
                return (uint64_t)speed * 1000000ULL;
            }
        }
    }
#endif

    (void)interface;
    return 0;
}

static uint64_t get_timestamp_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * NS_PER_SEC + ts.tv_nsec;
}

/* ============================================================================
 * Context Accessor Functions (for y1564.c and other modules)
 * ============================================================================ */

const platform_ops_t *rfc2544_get_platform(const rfc2544_ctx_t *ctx)
{
    return ctx ? ctx->platform : NULL;
}

/* Wait for the next send slots of a stream and claim them, with an eye on what the card
 * still has to send. */
uint32_t claim_burst(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, struct pacing_ctx *pacer,
                     uint64_t *tx_ns)
{
    if (ctx->platform->tx_waiting && pacing_look_due(pacer)) {
        pacing_note_waiting(pacer, ctx->platform->tx_waiting(wctx));
    }
    return pacing_wait(pacer, TX_BURST_MAX, tx_ns);
}

/* What this computer can have added to the delays of a stream. */
host_delay_t stream_host_delay(const poll_gaps_t *gaps, const struct pacing_ctx *pacer)
{
    standing_wait_t card;
    pacing_standing_wait(pacer, &card);
    return host_delay(gaps, &card);
}

/* Send the frames of the slots claimed; returns how many went out, or an error. */
int send_burst(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, struct pacing_ctx *pacer,
               packet_t *pkts, uint32_t count)
{
    const int sent = ctx->platform->send_batch(wctx, pkts, (int)count);
    if (sent < (int)count) {
        pacing_note_refused(pacer, count - (sent > 0 ? (uint32_t)sent : 0));
    }
    if (sent > 0 && ctx->platform->tx_waiting && pacing_learns_card(pacer)) {
        pacing_note_sent(pacer, (uint32_t)sent, ctx->platform->tx_waiting(wctx));
    }
    return sent;
}

int receive_frames(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *pkts, int most)
{
    return ctx->platform->recv_batch(wctx, pkts, most);
}

void release_frames(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *pkts, int count)
{
    if (count > 0) {
        ctx->platform->release_batch(wctx, pkts, count);
    }
}

uint64_t take_kernel_drops(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx)
{
    return ctx->platform->take_kernel_drops ? ctx->platform->take_kernel_drops(wctx)
                                            : KERNEL_DROPS_UNKNOWN;
}

worker_ctx_t *rfc2544_get_worker(rfc2544_ctx_t *ctx, int index)
{
    if (!ctx || !ctx->workers || index < 0 || index >= ctx->num_workers) {
        return NULL;
    }
    return &ctx->workers[index];
}

uint64_t rfc2544_get_line_rate_ctx(const rfc2544_ctx_t *ctx)
{
    return ctx ? ctx->line_rate : 0;
}

void rfc2544_get_ports(const rfc2544_ctx_t *ctx, uint16_t *source_port, uint16_t *remote_port)
{
    if (!ctx) {
        return;
    }
    if (source_port) {
        *source_port = ctx->source_port;
    }
    if (remote_port) {
        *remote_port = ctx->remote_port;
    }
}

void rfc2544_watch_link(rfc2544_ctx_t *ctx)
{
    rfc2544_count_links(ctx->interface, &ctx->links);
}

port_state_t rfc2544_test_port(const rfc2544_ctx_t *ctx, char changed[IF_NAMESIZE])
{
    return rfc2544_port_state(ctx->if_index, ctx->interface, &ctx->links, changed);
}

static bool port_failed(const rfc2544_ctx_t *ctx)
{
    char changed[IF_NAMESIZE];
    return rfc2544_test_port(ctx, changed) != PORT_READY;
}

/* How long a test that sends a number of frames waits to send before it looks at the port. */
#define SEND_WAIT_NS 100000000ULL

/* Whether waiting to send is in vain: nothing went out since last_sent_ns, and nothing will. */
static bool cannot_send(const rfc2544_ctx_t *ctx, uint64_t last_sent_ns)
{
    return get_timestamp_ns() - last_sent_ns > SEND_WAIT_NS && port_failed(ctx);
}

bool rfc2544_is_cancelled(const rfc2544_ctx_t *ctx)
{
    return ctx ? ctx->cancel_requested : true;
}

void rfc2544_log_internal(log_level_t level, const char *fmt, ...)
{
    if (level > g_log_level) {
        return;
    }

    const char     *level_str[] = {"ERROR", "WARN", "INFO", "DEBUG"};
    const size_t    num_levels  = sizeof(level_str) / sizeof(level_str[0]);
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);

    /* Bounds check level to prevent array overrun */
    const char *level_name = (level < num_levels) ? level_str[level] : "???";
    fprintf(stderr, "[%ld.%03ld] [%s] ", ts.tv_sec, ts.tv_nsec / 1000000, level_name);

    va_list args;
    va_start(args, fmt);
    vfprintf(stderr, fmt, args);
    va_end(args);

    fprintf(stderr, "\n");
}

/* ============================================================================
 * Core API Implementation
 * ============================================================================ */

int rfc2544_init(rfc2544_ctx_t **ctx_out, const char *interface)
{
    rfc2544_ctx_t *ctx = calloc(1, sizeof(rfc2544_ctx_t));
    if (!ctx) {
        rfc2544_log(LOG_ERROR, "Failed to allocate context");
        return -ENOMEM;
    }
    atomic_init(&ctx->state, STATE_IDLE);
    atomic_init(&ctx->cancel_requested, false);

    strncpy(ctx->interface, interface, sizeof(ctx->interface) - 1);
    strncpy(ctx->config.interface, interface, sizeof(ctx->config.interface) - 1);
    ctx->if_index = if_nametoindex(interface);

    /* Initialize defaults */
    rfc2544_default_config(&ctx->config);

    /* Get line rate */
    ctx->line_rate        = rfc2544_get_line_rate(interface);
    ctx->config.line_rate = ctx->line_rate;

    /* Initialize locks */
    pthread_mutex_init(&ctx->seq_lock, NULL);
    pthread_mutex_init(&ctx->latency_lock, NULL);

    /* Allocate latency sample buffer */
    ctx->latency_sample_capacity = 100000;
    ctx->latency_samples         = malloc(ctx->latency_sample_capacity * sizeof(uint64_t));
    if (!ctx->latency_samples) {
        pthread_mutex_destroy(&ctx->seq_lock);
        pthread_mutex_destroy(&ctx->latency_lock);
        free(ctx);
        return -ENOMEM;
    }

    ctx->state = STATE_IDLE;
    *ctx_out   = ctx;

    rfc2544_log(LOG_INFO, "RFC2544 Test Master v%d.%d.%d initialized", RFC2544_VERSION_MAJOR,
                RFC2544_VERSION_MINOR, RFC2544_VERSION_PATCH);
    rfc2544_log(LOG_INFO, "Interface: %s, Line rate: %.2f Gbps", interface, ctx->line_rate / 1e9);

    return 0;
}

static void cleanup_platform(rfc2544_ctx_t *ctx)
{
    if (!ctx || !ctx->platform || !ctx->workers) {
        return;
    }
    for (int i = 0; i < ctx->num_workers; i++) {
        ctx->platform->cleanup(&ctx->workers[i]);
    }
    free(ctx->workers);
    ctx->workers     = NULL;
    ctx->platform    = NULL;
    ctx->num_workers = 0;
}

/* The configuration fields a platform's init reads. */
static bool platform_inputs_changed(const rfc2544_config_t *was, const rfc2544_config_t *now)
{
    return strncmp(was->interface, now->interface, sizeof(was->interface)) != 0 ||
           was->force_packet != now->force_packet;
}

int rfc2544_configure(rfc2544_ctx_t *ctx, const rfc2544_config_t *config)
{
    if (!ctx || !config) {
        return -EINVAL;
    }

    if (ctx->state == STATE_RUNNING) {
        rfc2544_log(LOG_ERROR, "Cannot configure while test is running");
        return -EBUSY;
    }
    ctx->links.count = 0; /* Opening the packet path may restart the link */

    /* Rebuild the platform only when an input to it changes. The kernel
     * releases an AF_XDP socket's queue in deferred work, so binding the same
     * queue straight after a teardown fails EBUSY, and every frame size after
     * the first in a run would fall back to AF_PACKET. */
    if (platform_inputs_changed(&ctx->config, config)) {
        cleanup_platform(ctx);
    }
    memcpy(&ctx->config, config, sizeof(rfc2544_config_t));
    if (config->line_rate > 0) {
        ctx->line_rate = config->line_rate;
    }
    if (ctx->line_rate == 0) {
        rfc2544_log(LOG_ERROR, "The speed of %s is not known", ctx->interface);
        return -EINVAL;
    }

    /* Validate */
    if (config->trial_duration_sec < 1) {
        rfc2544_log(LOG_WARN, "Trial duration too short, using 1 second");
        ctx->config.trial_duration_sec = 1;
    }

    if (config->resolution_pct < 0.01) {
        rfc2544_log(LOG_WARN, "Resolution too fine, using 0.01%%");
        ctx->config.resolution_pct = 0.01;
    }

    return 0;
}

int rfc2544_set_peer(rfc2544_ctx_t *ctx, const uint8_t *remote_mac, const uint8_t *local_ip,
                     const uint8_t *remote_ip, uint16_t source_port, uint16_t remote_port)
{
    if (!ctx || !remote_mac || !local_ip || !remote_ip || remote_port == 0) {
        return -EINVAL;
    }
    memcpy(ctx->way.remote_mac, remote_mac, sizeof(ctx->way.remote_mac));
    memcpy(&ctx->way.local_ip, local_ip, sizeof(ctx->way.local_ip));
    memcpy(&ctx->way.remote_ip, remote_ip, sizeof(ctx->way.remote_ip));
    ctx->source_port = source_port;
    ctx->remote_port = remote_port;
    return 0;
}

/* A port may also receive what other computers send each other. Another test master's
 * frames have the same signatures and numbers, and times of its own clock, so only the
 * addresses tell them apart, and the ports where it runs on this computer. A reflector may
 * leave either in place. */
bool came_this_way(const rfc2544_ctx_t *ctx, const frame_way_t *way, const uint8_t *frame,
                   uint32_t len)
{
    enum {
        SOURCE      = 26,
        DESTINATION = 30,
        PORTS       = 34,
        END         = 38
    };
    if (len < END) {
        return false;
    }
    uint32_t source;
    uint32_t destination;
    memcpy(&source, frame + SOURCE, sizeof(source));
    memcpy(&destination, frame + DESTINATION, sizeof(destination));
    const bool addresses_fit = (source == way->remote_ip && destination == way->local_ip) ||
                               (source == way->local_ip && destination == way->remote_ip);

    uint16_t ports[2];
    memcpy(ports, frame + PORTS, sizeof(ports));
    const uint16_t from = ntohs(ports[0]);
    const uint16_t to   = ntohs(ports[1]);
    return addresses_fit && ((from == ctx->remote_port && to == ctx->source_port) ||
                             (from == ctx->source_port && to == ctx->remote_port));
}

static int set_vlan(frame_way_t *way, uint16_t id, uint8_t priority)
{
    if (id > VLAN_ID_MAX || priority > VLAN_PRIORITY_MAX || (id == 0 && priority != 0)) {
        return -EINVAL;
    }
    const uint16_t tci = (uint16_t)(priority << VLAN_PRIORITY_SHIFT | id);
    way->vlan_tag      = id == 0 ? 0 : vlan_tag(ETH_P_8021Q, tci);
    way->marks_seen    = (marks_seen_t){0};
    return 0;
}

static int set_dscp(frame_way_t *way, int dscp)
{
    if (dscp >= DSCP_VALUES) {
        return -EINVAL;
    }
    way->dscp_chosen = dscp >= 0;
    way->dscp        = way->dscp_chosen ? (uint8_t)dscp : 0;
    way->dscp_seen   = (dscp_seen_t){0};
    return 0;
}

int rfc2544_set_vlan(rfc2544_ctx_t *ctx, uint16_t id, uint8_t priority)
{
    return ctx ? set_vlan(&ctx->way, id, priority) : -EINVAL;
}

void rfc2544_get_marks_seen(const rfc2544_ctx_t *ctx, marks_seen_t *seen)
{
    *seen = ctx->way.marks_seen;
}

int rfc2544_set_dscp(rfc2544_ctx_t *ctx, int dscp)
{
    return ctx ? set_dscp(&ctx->way, dscp) : -EINVAL;
}

void rfc2544_get_dscp_seen(const rfc2544_ctx_t *ctx, dscp_seen_t *seen)
{
    *seen = ctx->way.dscp_seen;
}

static const service_way_t *find_service_way(const rfc2544_ctx_t *ctx, uint32_t service_id)
{
    for (uint32_t i = 0; i < ctx->service_way_count; i++) {
        if (ctx->service_ways[i].service_id == service_id) {
            return &ctx->service_ways[i];
        }
    }
    return NULL;
}

int rfc2544_set_service_way(rfc2544_ctx_t *ctx, uint32_t service_id, const uint8_t *remote_mac,
                            const uint8_t *local_ip, const uint8_t *remote_ip, uint16_t vlan_id,
                            uint8_t vlan_priority, int dscp)
{
    if (!ctx || !remote_mac || !local_ip || !remote_ip) {
        return -EINVAL;
    }
    const service_way_t *known = find_service_way(ctx, service_id);
    const uint32_t at = known ? (uint32_t)(known - ctx->service_ways) : ctx->service_way_count;
    if (at == Y1564_MAX_SERVICES) {
        return -EINVAL;
    }
    service_way_t service = {.service_id = service_id};
    memcpy(service.way.remote_mac, remote_mac, sizeof(service.way.remote_mac));
    memcpy(&service.way.local_ip, local_ip, sizeof(service.way.local_ip));
    memcpy(&service.way.remote_ip, remote_ip, sizeof(service.way.remote_ip));
    int ret = set_vlan(&service.way, vlan_id, vlan_priority);
    ret     = ret < 0 ? ret : set_dscp(&service.way, dscp);
    if (ret < 0) {
        return ret;
    }
    ctx->service_ways[at] = service;
    ctx->service_way_count += known ? 0 : 1;
    return 0;
}

void rfc2544_clear_service_ways(rfc2544_ctx_t *ctx)
{
    if (ctx) {
        ctx->service_way_count = 0;
    }
}

int rfc2544_get_service_marks(const rfc2544_ctx_t *ctx, uint32_t service_id, marks_seen_t *tags,
                              dscp_seen_t *dscp)
{
    const service_way_t *service = find_service_way(ctx, service_id);
    if (!service) {
        return -ENOENT;
    }
    *tags = service->way.marks_seen;
    *dscp = service->way.dscp_seen;
    return 0;
}

frame_way_t *way_of_service(rfc2544_ctx_t *ctx, uint32_t service_id)
{
    const service_way_t *service = find_service_way(ctx, service_id);
    return service ? &ctx->service_ways[service - ctx->service_ways].way : &ctx->way;
}

const uint8_t *without_tags(const packet_t *pkt, uint32_t *len, vlan_tags_t *tags)
{
    uint8_t *frame = pkt->data;
    *len           = pkt->len;
    /* The kernel takes out the outer tag, and a second one stays in the frame. */
    *tags = (vlan_tags_t){.outer = pkt->vlan_tag};
    while (tags->inner == 0) {
        const vlan_tag_t in_frame = vlan_tag_of(frame, *len);
        if (in_frame == 0) {
            break;
        }
        if (tags->outer == 0) {
            tags->outer = in_frame;
        } else {
            tags->inner = in_frame;
        }
        *len -= VLAN_HDR_LEN;
        frame = vlan_untag(frame);
    }
    return frame;
}

void rfc2544_keep_program(rfc2544_ctx_t *ctx, rfc2544_kept_program_t *kept)
{
    if (!ctx) {
        return;
    }
    rfc2544_kept_program_t *before = ctx->kept_program;
    ctx->kept_program              = rfc2544_kept_program_hold(kept);
    rfc2544_kept_program_release(before);
}

const uint8_t *untagged_frame(const rfc2544_ctx_t *ctx, const packet_t *pkt, uint32_t *len,
                              vlan_tags_t *tags)
{
    const uint8_t *frame = without_tags(pkt, len, tags);
    return came_this_way(ctx, &ctx->way, frame, *len) ? frame : NULL;
}

void note_marks(frame_way_t *way, const uint8_t *frame, vlan_tags_t came_back)
{
    if (way->dscp_chosen) {
        /* The two bits below the DSCP are for congestion, which routers may note, and a
         * NetAlly reflector changes one of them. */
        enum {
            TOS = 15
        };
        way->dscp_seen.came_back[frame[TOS] >> 2]++;
    }
    if (way->vlan_tag == 0) {
        return;
    }
    marks_seen_t *seen = &way->marks_seen;
    seen->compared++;
    /* A switch may mark a frame as the first to drop. That is neither its VLAN nor
     * its priority. */
    const bool changed =
        came_back.inner != 0 || ((came_back.outer ^ way->vlan_tag) & ~VLAN_DROP_ELIGIBLE) != 0;
    if (changed && seen->changed++ == 0) {
        seen->changed_to = came_back;
    }
}

void rfc2544_set_progress_callback(rfc2544_ctx_t *ctx, progress_callback_t callback)
{
    if (ctx) {
        ctx->progress_cb = callback;
    }
}

test_state_t rfc2544_get_state(const rfc2544_ctx_t *ctx)
{
    return ctx ? ctx->state : STATE_IDLE;
}

void rfc2544_cancel(rfc2544_ctx_t *ctx)
{
    if (ctx) {
        ctx->cancel_requested = true;
        rfc2544_log(LOG_INFO, "Cancellation requested");
    }
}

void rfc2544_cleanup(rfc2544_ctx_t *ctx)
{
    if (!ctx) {
        return;
    }

    /* Cancel if running */
    if (ctx->state == STATE_RUNNING) {
        rfc2544_cancel(ctx);
        /* Wait for completion with timeout (max 10 seconds) */
        int timeout_count = 0;
        while (ctx->state == STATE_RUNNING && timeout_count < 1000) {
            usleep(10000);
            timeout_count++;
        }
        if (ctx->state == STATE_RUNNING) {
            rfc2544_log(LOG_ERROR, "Cleanup timeout waiting for test to stop");
        }
    }

    cleanup_platform(ctx);
    rfc2544_keep_program(ctx, NULL);

    /* Free resources */
    free(ctx->latency_samples);
    pthread_mutex_destroy(&ctx->seq_lock);
    pthread_mutex_destroy(&ctx->latency_lock);
    free(ctx);

    rfc2544_log(LOG_INFO, "Cleanup complete");
}

/* ============================================================================
 * Test Execution
 * ============================================================================ */

void report_progress(rfc2544_ctx_t *ctx, const char *message, double pct)
{
    if (ctx->progress_cb) {
        ctx->progress_cb(ctx, message, pct);
    }
    if (ctx->config.verbose) {
        rfc2544_log(LOG_INFO, "[%.1f%%] %s", pct, message);
    }
}

static int init_workers(rfc2544_ctx_t *ctx, const platform_ops_t *platform)
{
    ctx->num_workers = 1;
    ctx->workers     = calloc((size_t)ctx->num_workers, sizeof(worker_ctx_t));
    if (!ctx->workers) {
        ctx->num_workers = 0;
        return -ENOMEM;
    }
    ctx->platform = platform;

    for (int i = 0; i < ctx->num_workers; i++) {
        ctx->workers[i].worker_id = i;
        ctx->workers[i].queue_id  = i;
        int ret                   = platform->init(ctx, &ctx->workers[i]);
        if (ret < 0) {
            rfc2544_log(LOG_ERROR, "Failed to initialize %s: %s", platform->name,
                        stem_strerror(-ret));
            for (int j = 0; j < i; j++) {
                platform->cleanup(&ctx->workers[j]);
            }
            free(ctx->workers);
            ctx->workers     = NULL;
            ctx->platform    = NULL;
            ctx->num_workers = 0;
            return ret;
        }
    }

    return 0;
}

int rfc2544_prepare_platform(rfc2544_ctx_t *ctx)
{
    if (!ctx) {
        return -EINVAL;
    }
    if (ctx->platform && ctx->workers && ctx->num_workers > 0) {
        /* Every trial begins here. After a lost link the test has no result, however it goes on. */
        return ctx->links.count > 0 && port_failed(ctx) ? -ENETDOWN : 0;
    }

    const platform_ops_t *platform = select_platform(ctx);
    if (!platform) {
        return -ENOTSUP;
    }

    ctx->packet_path = (stem_packet_path_t){.path = STEM_PATH_NONE};
#if PLATFORM_LINUX && !HAVE_AF_XDP
    ctx->packet_path.xdp_failure =
        (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_NOT_BUILT, .err = EOPNOTSUPP};
#endif
    int ret = init_workers(ctx, platform);
    if (ret < 0) {
        const platform_ops_t *fallback = rfc2544_fallback_platform(platform);
        if (!fallback) {
            return ret;
        }
        rfc2544_log(stem_xdp_was_tried(ctx->packet_path.xdp_failure.stage) ? LOG_WARN : LOG_INFO,
                    "%s is unavailable on %s (%s: %s); continuing with %s", platform->name,
                    ctx->config.interface, stem_xdp_stage_name(ctx->packet_path.xdp_failure.stage),
                    stem_strerror(-ret), fallback->name);
        ret = init_workers(ctx, fallback);
    }
    if (ret == 0) {
#if HAVE_AF_XDP
        bool xdp = ctx->platform == get_dataplane_xdp_platform_ops();
#else
        bool xdp = false;
#endif
        ctx->packet_path.path = xdp ? STEM_PATH_XDP : STEM_PATH_AF_PACKET;
        if (!xdp) {
            ctx->packet_path.xdp_attach = STEM_XDP_ATTACH_NONE;
            ctx->packet_path.zero_copy  = false;
            ctx->packet_path.queues     = ctx->num_workers;
        }
        rfc2544_log(LOG_INFO, "Platform: %s", ctx->platform->name);
    }

    return ret;
}

void rfc2544_get_packet_path(const rfc2544_ctx_t *ctx, stem_packet_path_t *path)
{
    *path = ctx->packet_path;
}

int rfc2544_run(rfc2544_ctx_t *ctx)
{
    if (!ctx) {
        return -EINVAL;
    }

    if (ctx->state == STATE_RUNNING) {
        rfc2544_log(LOG_ERROR, "Test already running");
        return -EBUSY;
    }

    int prepare_ret = rfc2544_prepare_platform(ctx);
    if (prepare_ret < 0) {
        ctx->state = STATE_FAILED;
        return prepare_ret;
    }

    ctx->state = STATE_RUNNING;
    clock_gettime(CLOCK_MONOTONIC, &ctx->start_time);

    int ret = 0;

    /* Get frame sizes to test */
    uint32_t frame_sizes[8];
    int      num_sizes = 0;

    if (ctx->config.frame_size > 0) {
        /* Specific size */
        frame_sizes[num_sizes++] = ctx->config.frame_size;
    } else {
        /* Standard sizes */
        const uint32_t std_sizes[] = RFC2544_FRAME_SIZES;
        for (int i = 0; i < RFC2544_FRAME_SIZE_COUNT; i++) {
            frame_sizes[num_sizes++] = std_sizes[i];
        }
        if (ctx->config.include_jumbo) {
            frame_sizes[num_sizes++] = FRAME_SIZE_9000;
        }
    }

    /* Run appropriate test */
    switch (ctx->config.test_type) {
    case TEST_THROUGHPUT:
        report_progress(ctx, "Starting throughput test", 0);
        for (int i = 0; i < num_sizes && !ctx->cancel_requested; i++) {
            double pct = (i * 100.0) / num_sizes;
            char   msg[128];
            snprintf(msg, sizeof(msg), "Testing frame size %u", frame_sizes[i]);
            report_progress(ctx, msg, pct);

            ret = rfc2544_throughput_test(ctx, frame_sizes[i],
                                          &ctx->throughput_results[ctx->throughput_count], NULL);
            if (ret < 0) {
                break;
            }
            ctx->throughput_count++;
        }
        break;

    case TEST_LATENCY:
        report_progress(ctx, "Starting latency test", 0);
        for (int i = 0; i < num_sizes && !ctx->cancel_requested; i++) {
            for (uint32_t j = 0; j < ctx->config.latency_load_count && !ctx->cancel_requested;
                 j++) {
                ret = rfc2544_latency_test(ctx, frame_sizes[i], ctx->config.latency_load_pct[j],
                                           &ctx->latency_results[ctx->latency_count]);
                if (ret < 0) {
                    break;
                }
                ctx->latency_count++;
            }
        }
        break;

    case TEST_FRAME_LOSS:
        report_progress(ctx, "Starting frame loss test", 0);
        for (int i = 0; i < num_sizes && !ctx->cancel_requested; i++) {
            uint32_t count = 0;
            ret = rfc2544_frame_loss_test(ctx, frame_sizes[i], &ctx->loss_results[ctx->loss_count],
                                          MAX_LOSS_RESULTS - ctx->loss_count, &count);
            if (ret < 0) {
                break;
            }
            ctx->loss_count += count;
        }
        break;

    case TEST_BACK_TO_BACK:
        report_progress(ctx, "Starting back-to-back test", 0);
        for (int i = 0; i < num_sizes && !ctx->cancel_requested; i++) {
            ret = rfc2544_back_to_back_test(ctx, frame_sizes[i], 1,
                                            &ctx->burst_results[ctx->burst_count]);
            if (ret < 0) {
                break;
            }
            ctx->burst_count++;
        }
        break;

        /*
         * Extended test types (Y.1564, RFC 2889, path checks, UDP probe, MEF, TSN)
         * are implemented in their respective source files and can be
         * called directly. Full dispatch integration requires adding
         * configuration structures to rfc2544_config_t.
         *
         * Example direct usage:
         *   rfc2889_config_t cfg;
         *   rfc2889_default_config(&cfg);
         *   rfc2889_forwarding_test(ctx, &cfg, &result);
         */

    default:
        ret = -EINVAL;
        break;
    }

    clock_gettime(CLOCK_MONOTONIC, &ctx->end_time);

    if (ctx->cancel_requested) {
        ctx->state = STATE_CANCELLED;
        rfc2544_log(LOG_INFO, "Test cancelled");
    } else if (ret < 0) {
        ctx->state = STATE_FAILED;
        rfc2544_log(LOG_ERROR, "Test failed with error %d", ret);
    } else {
        ctx->state = STATE_COMPLETED;
        report_progress(ctx, "Test completed", 100);
    }

    return ret;
}

/* ============================================================================
 * Trial Execution Helper
 * ============================================================================ */

/* trial_result_t is defined in rfc2544_internal.h */

/*
 * What a trial has received. A response counts only when the frame it carries
 * was stamped at or after the trial's first measured frame: frames sent during
 * warmup, or by an earlier trial, still arrive after the counters reset, and
 * counting them made rx exceed tx, which clamped loss to 0 (#1551).
 */
typedef struct {
    const char         *signature;        /* NULL for the RFC 2544 payload */
    uint64_t            measured_from_ns; /* UINT64_MAX until a measured frame is sent */
    frames_seen_t      *seen;
    uint64_t            packets_recv;
    uint64_t            duplicates; /* Copies of frames already counted */
    latency_recorder_t *latency;    /* NULL when latency is not measured */
    poll_gaps_t         gaps;
    /* For a broadcast test, whose answers only its reflector can make. */
    const stem_broadcast_key_t *answered_with;
    uint64_t                    forged;  /* Answers it did not make */
    integrity_tally_t          *content; /* NULL when what the frames carry is not compared */
} trial_rx_t;

/* Where a frame's payload begins: Ethernet, IPv4 without options, UDP. */
#define FRAME_PAYLOAD_OFFSET 42

/* Whether `data` is this reflector's answer to a frame of this test. A frame with
 * the answer's signature and another tag was made by somebody else. */
static bool is_answer(const uint8_t *data, const stem_broadcast_key_t *key)
{
    const uint8_t              *payload = data + FRAME_PAYLOAD_OFFSET;
    const stem_broadcast_tags_t tags = stem_broadcast_tags(key, payload + BROADCAST_STAMP_OFFSET);
    return stem_has_tag(payload + BROADCAST_TAG_OFFSET, tags.answer);
}

/* Counts a frame of a data integrity trial, once however often it comes back. */
static void receive_content(trial_rx_t *rx, const uint8_t *data, uint32_t len)
{
    integrity_frame_t frame;
    if (!integrity_read(rx->content, data, len, &frame) || frame.sent_ns < rx->measured_from_ns) {
        return;
    }
    if (!frame.readable) {
        rx->content->unreadable++;
        return;
    }
    if (!frame.numbered) {
        rx->content->unnumbered++;
    } else if (frames_seen_first(rx->seen, frame.seq)) {
        rx->packets_recv++;
        if (frame.seq - rx->content->newest < UINT32_MAX / 2) {
            rx->content->newest = frame.seq;
        }
    } else {
        rx->duplicates++;
        return;
    }
    rx->content->changed += frame.wrong_bits > 0 ? 1 : 0;
    rx->content->bits_wrong += frame.wrong_bits;
}

static void trial_receive_measured(rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *rx_pkts,
                                   trial_rx_t *rx)
{
    if (rx->measured_from_ns != UINT64_MAX) {
        note_poll(get_timestamp_ns(), &rx->gaps);
    }
    int recv_count = ctx->platform->recv_batch(wctx, rx_pkts, 64);
    for (int i = 0; i < recv_count; i++) {
        uint32_t       len;
        vlan_tags_t    tags;
        const uint8_t *data = untagged_frame(ctx, &rx_pkts[i], &len, &tags);
        if (rx->content) {
            receive_content(rx, data, len);
            continue;
        }
        bool valid = rx->signature ? custom_is_valid_response(data, len, rx->signature)
                                   : rfc2544_is_valid_response(data, len);
        if (!valid) {
            continue;
        }
        if (rx->answered_with && !is_answer(data, rx->answered_with)) {
            rx->forged++;
            continue;
        }
        uint64_t tx_ts = rx->signature ? custom_get_tx_timestamp(data, len, rx->signature)
                                       : rfc2544_get_tx_timestamp(data, len);
        if (tx_ts < rx->measured_from_ns) {
            continue;
        }
        uint32_t seq = rx->signature ? custom_get_seq_num(data, len, rx->signature)
                                     : rfc2544_get_seq_num(data, len);
        /* A frame counts once however often it comes back, or a path that
         * duplicates some frames hides the loss of others (stem#2534). */
        if (!frames_seen_first(rx->seen, seq)) {
            rx->duplicates++;
            continue;
        }
        rx->packets_recv++;
        note_marks(&ctx->way, data, tags);
        if (rx->latency) {
            latency_record(rx->latency, tx_ts, rx_pkts[i].timestamp);
        }
    }
    if (recv_count > 0) {
        ctx->platform->release_batch(wctx, rx_pkts, recv_count);
    }
}

/* A trial counts the frames that its own socket dropped as loss like any other missing
 * reply, so it says so when there were any (D-STEM-116). */
static uint64_t report_kernel_drops(rfc2544_ctx_t *ctx, worker_ctx_t *wctx)
{
    const uint64_t counted = take_kernel_drops(ctx, wctx);
    const uint64_t dropped = kernel_drops_or_none(counted);
    if (dropped > 0) {
        rfc2544_log(LOG_WARN,
                    "The test master's receive socket dropped %lu frames; the trial counts them "
                    "as loss",
                    dropped);
    }
    return counted;
}

/* Collects the replies still in flight when a trial stops sending, for up to
 * STRAGGLER_WAIT_NS. It polls rather than sleeps, so a late reply is timed as
 * it arrives and not at the end of a sleep (#1681). */
static void drain_stragglers(rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *rx_pkts,
                             trial_rx_t *rx, uint64_t packets_sent)
{
    uint64_t deadline = get_timestamp_ns() + STRAGGLER_WAIT_NS;
    while (rx->packets_recv < packets_sent && !ctx->cancel_requested &&
           get_timestamp_ns() < deadline) {
        trial_receive_measured(ctx, wctx, rx_pkts, rx);
    }
    if (rx->duplicates > 0) {
        rfc2544_log(LOG_WARN, "%" PRIu64 " frames came back more than once; each is counted once",
                    rx->duplicates);
    }
    if (rx->forged > 0) {
        rfc2544_log(LOG_WARN,
                    "%" PRIu64 " frames claimed to be the reflector's answers and were not; none "
                    "is counted",
                    rx->forged);
    }
}

/* One RFC 2544 template per entry of a mix: the IP and UDP lengths and the
 * IP checksum differ with the size, so frames cannot share a buffer. */
typedef struct {
    uint8_t           *buffers[IMIX_MAX_ENTRIES];
    rfc2544_payload_t *payloads[IMIX_MAX_ENTRIES];
} mix_templates_t;

static void free_mix_templates(mix_templates_t *t)
{
    for (uint32_t i = 0; i < IMIX_MAX_ENTRIES; i++) {
        free(t->buffers[i]);
    }
}

static int build_mix_templates(const rfc2544_ctx_t *ctx, const imix_config_t *mix,
                               mix_templates_t *t)
{
    memset(t, 0, sizeof(*t));
    for (uint32_t i = 0; i < mix->entry_count; i++) {
        /* The NIC appends the FCS, so the userspace buffer is four bytes
         * shorter than the RFC frame size used for pacing and results. */
        const uint32_t packet_size = mix->entries[i].frame_size - RFC2544_FCS_SIZE;
        t->buffers[i]              = malloc(packet_size);
        if (!t->buffers[i]) {
            free_mix_templates(t);
            return -ENOMEM;
        }
        t->payloads[i] = rfc2544_create_packet_template(
            t->buffers[i], packet_size, ctx->local_mac, ctx->way.remote_mac, ctx->way.local_ip,
            ctx->way.remote_ip, ctx->source_port, ctx->remote_port, ctx->way.dscp,
            ctx->way.vlan_tag);
        if (!t->payloads[i]) {
            free_mix_templates(t);
            return -EINVAL;
        }
    }
    return 0;
}

/**
 * Run a single trial at the specified rate
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param rate_pct Target rate as percentage of line rate
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct, uint32_t duration_sec,
              uint32_t warmup_sec, trial_result_t *result)
{
    const imix_config_t fixed = {.entry_count = 1, .entries = {{frame_size, 1}}};
    return run_trial_mix(ctx, &fixed, rate_pct, duration_sec, warmup_sec, result);
}

/* run_trial_mix; with `content`, the frames carry the pattern and it is compared */
static int run_mix(rfc2544_ctx_t *ctx, const imix_config_t *mix, double rate_pct,
                   uint32_t duration_sec, uint32_t warmup_sec, integrity_tally_t *content,
                   trial_result_t *result)
{
    if (!ctx || !result || imix_validate(mix, RFC2544_MIN_FRAME_SIZE) < 0) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    int prepare_ret = rfc2544_prepare_platform(ctx);
    if (prepare_ret < 0) {
        return prepare_ret;
    }

    worker_ctx_t *wctx = &ctx->workers[0];

    mix_templates_t templates;
    int             template_ret = build_mix_templates(ctx, mix, &templates);
    if (template_ret < 0) {
        return template_ret;
    }

    /* Pacing and the expected frame count use the mix's mean frame size, so
     * the stream offers rate_pct of the line counting every frame's preamble
     * and gap. */
    pacing_ctx_t *pacer = pacing_create(ctx->line_rate, imix_mean_frame_size(mix), rate_pct);
    if (!pacer) {
        free_mix_templates(&templates);
        return -ENOMEM;
    }

    /* Create trial timer */
    trial_timer_t *timer = trial_timer_create(duration_sec, warmup_sec);
    if (!timer) {
        pacing_destroy(pacer);
        free_mix_templates(&templates);
        return -ENOMEM;
    }

    frames_seen_t *seen = frames_seen_create();
    if (!seen) {
        trial_timer_destroy(timer);
        pacing_destroy(pacer);
        free_mix_templates(&templates);
        return -ENOMEM;
    }

    /* A burst carries several frames of one entry at once, each with its own
     * sequence number and stamp, so each needs its own copy of the template. */
    const uint32_t slot_size = IMIX_MAX_FRAME_SIZE - RFC2544_FCS_SIZE;
    uint8_t       *slots     = malloc((size_t)TX_BURST_MAX * slot_size);
    if (!slots) {
        free(seen);
        trial_timer_destroy(timer);
        pacing_destroy(pacer);
        free_mix_templates(&templates);
        return -ENOMEM;
    }
    packet_t tx_pkts[TX_BURST_MAX];
    uint32_t tx_sizes[TX_BURST_MAX] = {0};

    imix_schedule_t schedule;
    imix_schedule_init(&schedule, mix);

    /* RX buffer */
    packet_t rx_pkts[64];
    memset(rx_pkts, 0, sizeof(rx_pkts));

    latency_recorder_t *latency = NULL;
    if (ctx->config.measure_latency) {
        latency = latency_recorder_create();
        if (!latency) {
            free(slots);
            free(seen);
            trial_timer_destroy(timer);
            pacing_destroy(pacer);
            free_mix_templates(&templates);
            return -ENOMEM;
        }
    }

    trial_rx_t rx = {
        .measured_from_ns = UINT64_MAX,
        .seen             = seen,
        .latency          = latency,
        .content          = content,
    };

    /* Start trial */
    uint32_t seq_num        = 0;
    uint64_t packets_sent   = 0;
    uint64_t bytes_sent     = 0;
    bool     in_measurement = false;

    trial_timer_start(timer);
    pacing_reset(pacer);

    rfc2544_log(LOG_DEBUG, "Trial started: rate=%.2f%%, duration=%us, warmup=%us", rate_pct,
                duration_sec, warmup_sec);

    while (!trial_timer_expired(timer) && !ctx->cancel_requested) {
        /* Check if we've exited warmup */
        if (!in_measurement && !trial_timer_in_warmup(timer)) {
            in_measurement = true;
            /* Reset counters and the schedule at the start of measurement, so
             * the measured frames start a fresh cycle of the mix. */
            seq_num      = 0;
            packets_sent = 0;
            bytes_sent   = 0;
            imix_schedule_init(&schedule, mix);
            pacing_reset(pacer);
            take_kernel_drops(ctx, wctx);
        }

        /* TX: send every frame the pacer says is due */
        uint64_t              tx_ts;
        const uint32_t        burst        = claim_burst(ctx, wctx, pacer, &tx_ts);
        const imix_schedule_t before_burst = schedule;
        for (uint32_t i = 0; i < burst; i++) {
            const uint32_t entry  = imix_schedule_next(&schedule);
            const size_t   offset = (uint8_t *)templates.payloads[entry] - templates.buffers[entry];
            uint8_t       *slot   = slots + (size_t)i * slot_size;
            tx_sizes[i]           = mix->entries[entry].frame_size;
            memcpy(slot, templates.buffers[entry],
                   content ? offset + sizeof(rfc2544_payload_t) : tx_sizes[i] - RFC2544_FCS_SIZE);
            rfc2544_stamp_packet((rfc2544_payload_t *)(slot + offset), seq_num + i, tx_ts);
            if (content) {
                integrity_fill(slot + offset, content->payload_len, seq_num + i);
            }
            tx_pkts[i] = (packet_t){
                .data      = slot,
                .len       = tx_sizes[i] - RFC2544_FCS_SIZE,
                .timestamp = tx_ts,
                .seq_num   = seq_num + i,
            };
        }

        int sent = send_burst(ctx, wctx, pacer, tx_pkts, burst);
        if (sent < (int)burst) {
            /* A frame that did not go out is the next one due, or the mix on the
             * wire drifts from its ratio. */
            imix_schedule_unsend(&schedule, &before_burst, sent > 0 ? (uint32_t)sent : 0);
        }
        if (sent > 0 && in_measurement) {
            if (packets_sent == 0) {
                rx.measured_from_ns = tx_ts;
            }
            note_sent(tx_ts, get_timestamp_ns(), (uint32_t)sent, &rx.gaps);
            uint64_t burst_bytes = 0;
            for (int i = 0; i < sent; i++) {
                burst_bytes += tx_sizes[i];
            }
            packets_sent += (uint64_t)sent;
            bytes_sent += burst_bytes;
            seq_num += (uint32_t)sent;
            if (content) {
                content->sent = packets_sent;
            }
            pacing_record_tx(pacer, (uint32_t)sent, (uint32_t)burst_bytes);
        }

        /* Receive until the next send slot comes, so a reply is timed as it
         * arrives rather than when the pacer next wakes (#1681). */
        do {
            trial_receive_measured(ctx, wctx, rx_pkts, &rx);
        } while (!pacing_due(pacer) && !ctx->cancel_requested);
    }

    /* The wait for stragglers sends nothing, so it is not part of the time the
     * rates are over. */
    const double elapsed = trial_timer_elapsed(timer);
    drain_stragglers(ctx, wctx, rx_pkts, &rx, packets_sent);
    result->socket_drops = report_kernel_drops(ctx, wctx);
    result->host_frames  = kernel_drops_or_none(result->socket_drops) + pacing_host_frames(pacer);
    result->offered_rate_pct = pacing_rate_pct(pacer);
    result->host_delay       = stream_host_delay(&rx.gaps, pacer);
    result->frames_not_sent  = pacing_frames_given_up(pacer);
    result->duplicates       = rx.duplicates;

    /* Calculate results */
    result->packets_sent = packets_sent;
    result->packets_recv = rx.packets_recv;
    result->bytes_sent   = bytes_sent;
    result->elapsed_sec  = elapsed;

    if (packets_sent > 0) {
        /* Guard against underflow when recv > sent (timing/duplicates) */
        if (rx.packets_recv >= packets_sent) {
            result->loss_pct = 0.0;
        } else {
            result->loss_pct = 100.0 * (packets_sent - rx.packets_recv) / packets_sent;
        }
    } else {
        result->loss_pct = 0.0;
    }

    if (elapsed > 0) {
        result->achieved_pps  = packets_sent / elapsed;
        result->achieved_mbps = (bytes_sent * 8.0) / (elapsed * 1e6);
    }

    /* Calculate latency stats */
    if (latency) {
        latency_recorder_stats(latency, &result->latency);
    }

    rfc2544_log(LOG_DEBUG, "Trial complete: sent=%lu, recv=%lu, loss=%.4f%%", packets_sent,
                rx.packets_recv, result->loss_pct);

    /* Cleanup */
    free(slots);
    free(latency);
    free(seen);
    trial_timer_destroy(timer);
    pacing_destroy(pacer);
    free_mix_templates(&templates);

    return 0;
}

int run_trial_mix(rfc2544_ctx_t *ctx, const imix_config_t *mix, double rate_pct,
                  uint32_t duration_sec, uint32_t warmup_sec, trial_result_t *result)
{
    return run_mix(ctx, mix, rate_pct, duration_sec, warmup_sec, NULL, result);
}

/* A card may bring its counters up to date only every two seconds. */
#define CARD_COUNTS_AFTER_SEC 2

int run_integrity_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                        uint32_t duration_sec, uint32_t warmup_sec, integrity_result_t *result)
{
    if (!ctx || !result || frame_size < INTEGRITY_MIN_FRAME_SIZE) {
        return -EINVAL;
    }
    memset(result, 0, sizeof(*result));
    pattern_prepare();
    /* First, because a card may start its counters again when a program is attached. */
    int ret = rfc2544_prepare_platform(ctx);
    if (ret < 0) {
        return ret;
    }
    const port_count_t before = port_drops(SYSFS_NET, ctx->config.interface);
    checksum_counts_t  errors_before;
    read_checksum_counts(SYSFS_NET, ctx->config.interface, &errors_before);

    const imix_config_t fixed = {.entry_count = 1, .entries = {{frame_size, 1}}};
    const uint32_t    headers = FRAME_PAYLOAD_OFFSET + (ctx->way.vlan_tag != 0 ? VLAN_HDR_LEN : 0);
    integrity_tally_t content = {
        .local_port  = ctx->source_port,
        .remote_port = ctx->remote_port,
        .payload_len = frame_size - RFC2544_FCS_SIZE - headers,
    };
    trial_result_t trial;
    ret = run_mix(ctx, &fixed, rate_pct, duration_sec, warmup_sec, &content, &trial);
    if (ret < 0) {
        return ret;
    }

    result->sent           = trial.packets_sent;
    const uint64_t arrived = trial.packets_recv + content.unnumbered + content.unreadable;
    result->arrived        = arrived < result->sent ? arrived : result->sent;
    result->duplicates     = trial.duplicates;
    result->unreadable     = content.unreadable;
    result->changed        = content.changed + content.unreadable;
    result->bits_wrong     = content.bits_wrong;
    result->bits_compared  = (trial.packets_recv + content.unnumbered) * content.payload_len * 8;
    result->elapsed_sec    = trial.elapsed_sec;
    result->missing        = result->sent - result->arrived;
    if (result->missing > 0) {
        nanosleep(&(struct timespec){.tv_sec = CARD_COUNTS_AFTER_SEC}, NULL);
    }
    port_count_t own = counted_between(before, port_drops(SYSFS_NET, ctx->config.interface));
    own.known        = own.known && trial.socket_drops != KERNEL_DROPS_UNKNOWN;
    own.frames += kernel_drops_or_none(trial.socket_drops);
    checksum_counts_t errors_after;
    read_checksum_counts(SYSFS_NET, ctx->config.interface, &errors_after);
    result->checksum_errors = checksum_errors_between(&errors_before, &errors_after);
    result->dropped_here    = own;
    result->loss            = judge_loss(result->missing, own, &result->lost);
    return 0;
}

/* A paired session's broadcast frames (ADR-0017) go to every port, and what comes
 * back is the reflector's answer to them, which it marks. Any other test sends to
 * the reflector and gets its own frames back. */
static bool is_broadcast(const char *signature)
{
    return memcmp(signature, BROADCAST_SIGNATURE, BROADCAST_SIG_LEN) == 0;
}

static const uint8_t *destination(const rfc2544_ctx_t *ctx, const char *signature)
{
    static const uint8_t everybody[6] = {0xff, 0xff, 0xff, 0xff, 0xff, 0xff};
    return is_broadcast(signature) ? everybody : ctx->way.remote_mac;
}

static const char *answer_to(const char *signature)
{
    return is_broadcast(signature) ? BROADCAST_ANSWER_SIGNATURE : signature;
}

static const stem_broadcast_key_t *answer_key(const rfc2544_ctx_t *ctx, const char *signature)
{
    return is_broadcast(signature) ? &ctx->broadcast_key : NULL;
}

/* Number and date a frame, and mark it when it is a broadcast one. */
static void stamp(custom_payload_t *payload, uint32_t seq_num, uint64_t tx_ts,
                  const stem_broadcast_key_t *key)
{
    custom_stamp_packet(payload, seq_num, tx_ts);
    if (key) {
        uint8_t                    *bytes = (uint8_t *)payload;
        const stem_broadcast_tags_t tags = stem_broadcast_tags(key, bytes + BROADCAST_STAMP_OFFSET);
        stem_put_tag(bytes + BROADCAST_TAG_OFFSET, tags.frame);
    }
}

/**
 * Run a trial with custom signature (for Y.1564, UDP probe, MEF, TSN, etc.)
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param rate_pct Percentage of line rate
 * @param duration_sec Test duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param signature Custom 7-byte signature (e.g., "Y.1564 ", "MEF48 ")
 * @param stream_id Stream identifier for multi-stream tests
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial_custom(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                     uint32_t duration_sec, uint32_t warmup_sec, const char *signature,
                     uint32_t stream_id, trial_result_t *result)
{
    if (!ctx || !result || !signature) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    int prepare_ret = rfc2544_prepare_platform(ctx);
    if (prepare_ret < 0) {
        return prepare_ret;
    }

    worker_ctx_t *wctx = &ctx->workers[0];

    /* As in run_trial: the NIC appends the FCS. */
    const uint32_t packet_size = frame_size - RFC2544_FCS_SIZE;
    uint8_t       *pkt_buffer  = malloc(packet_size);
    if (!pkt_buffer) {
        return -ENOMEM;
    }

    /* Create packet with custom signature */
    custom_payload_t *payload = custom_create_packet_template(
        pkt_buffer, packet_size, ctx->local_mac, destination(ctx, signature), ctx->way.local_ip,
        ctx->way.remote_ip, ctx->source_port, ctx->remote_port, stream_id, signature, ctx->way.dscp,
        ctx->way.vlan_tag);

    if (!payload) {
        free(pkt_buffer);
        return -EINVAL;
    }

    /* Create pacing context */
    pacing_ctx_t *pacer = pacing_create(ctx->line_rate, frame_size, rate_pct);
    if (!pacer) {
        free(pkt_buffer);
        return -ENOMEM;
    }

    /* Create trial timer */
    trial_timer_t *timer = trial_timer_create(duration_sec, warmup_sec);
    if (!timer) {
        pacing_destroy(pacer);
        free(pkt_buffer);
        return -ENOMEM;
    }

    frames_seen_t *seen = frames_seen_create();
    if (!seen) {
        trial_timer_destroy(timer);
        pacing_destroy(pacer);
        free(pkt_buffer);
        return -ENOMEM;
    }

    /* One copy of the template per frame of a burst, as in run_trial_mix. */
    const size_t offset = (uint8_t *)payload - pkt_buffer;
    uint8_t     *slots  = malloc((size_t)TX_BURST_MAX * packet_size);
    if (!slots) {
        free(seen);
        trial_timer_destroy(timer);
        pacing_destroy(pacer);
        free(pkt_buffer);
        return -ENOMEM;
    }
    packet_t tx_pkts[TX_BURST_MAX];

    /* RX buffer */
    packet_t rx_pkts[64];
    memset(rx_pkts, 0, sizeof(rx_pkts));

    latency_recorder_t *latency = NULL;
    if (ctx->config.measure_latency) {
        latency = latency_recorder_create();
        if (!latency) {
            free(slots);
            free(seen);
            trial_timer_destroy(timer);
            pacing_destroy(pacer);
            free(pkt_buffer);
            return -ENOMEM;
        }
    }

    trial_rx_t rx = {
        .signature        = answer_to(signature),
        .measured_from_ns = UINT64_MAX,
        .seen             = seen,
        .latency          = latency,
        .answered_with    = answer_key(ctx, signature),
    };

    /* Start trial */
    uint32_t seq_num        = 0;
    uint64_t packets_sent   = 0;
    uint64_t bytes_sent     = 0;
    bool     in_measurement = false;

    trial_timer_start(timer);
    pacing_reset(pacer);

    rfc2544_log(LOG_DEBUG, "Custom trial started: sig=%.7s, rate=%.2f%%, duration=%us", signature,
                rate_pct, duration_sec);

    while (!trial_timer_expired(timer) && !ctx->cancel_requested) {
        /* Check if we've exited warmup */
        if (!in_measurement && !trial_timer_in_warmup(timer)) {
            in_measurement = true;
            seq_num        = 0;
            packets_sent   = 0;
            bytes_sent     = 0;
            pacing_reset(pacer);
            take_kernel_drops(ctx, wctx);
        }

        /* TX: send every frame the pacer says is due */
        uint64_t       tx_ts;
        const uint32_t burst = claim_burst(ctx, wctx, pacer, &tx_ts);
        for (uint32_t i = 0; i < burst; i++) {
            uint8_t *slot = slots + (size_t)i * packet_size;
            memcpy(slot, pkt_buffer, packet_size);
            stamp((custom_payload_t *)(slot + offset), seq_num + i, tx_ts, rx.answered_with);
            tx_pkts[i] = (packet_t){
                .data      = slot,
                .len       = packet_size,
                .timestamp = tx_ts,
                .seq_num   = seq_num + i,
            };
        }

        int sent = send_burst(ctx, wctx, pacer, tx_pkts, burst);
        if (sent > 0 && in_measurement) {
            if (packets_sent == 0) {
                rx.measured_from_ns = tx_ts;
            }
            note_sent(tx_ts, get_timestamp_ns(), (uint32_t)sent, &rx.gaps);
            packets_sent += (uint64_t)sent;
            bytes_sent += (uint64_t)sent * frame_size;
            seq_num += (uint32_t)sent;
            pacing_record_tx(pacer, (uint32_t)sent, (uint32_t)sent * frame_size);
        }

        /* Receive until the next send slot comes, so a reply is timed as it
         * arrives rather than when the pacer next wakes (#1681). */
        do {
            trial_receive_measured(ctx, wctx, rx_pkts, &rx);
        } while (!pacing_due(pacer) && !ctx->cancel_requested);
    }

    /* The wait for stragglers sends nothing, so it is not part of the time the
     * rates are over. */
    const double elapsed = trial_timer_elapsed(timer);
    drain_stragglers(ctx, wctx, rx_pkts, &rx, packets_sent);
    result->socket_drops = report_kernel_drops(ctx, wctx);
    result->host_frames  = kernel_drops_or_none(result->socket_drops) + pacing_host_frames(pacer);
    result->offered_rate_pct = pacing_rate_pct(pacer);
    result->host_delay       = stream_host_delay(&rx.gaps, pacer);
    result->frames_not_sent  = pacing_frames_given_up(pacer);
    result->duplicates       = rx.duplicates;

    /* Calculate results */
    result->packets_sent = packets_sent;
    result->packets_recv = rx.packets_recv;
    result->bytes_sent   = bytes_sent;
    result->elapsed_sec  = elapsed;

    if (packets_sent > 0) {
        if (rx.packets_recv >= packets_sent) {
            result->loss_pct = 0.0;
        } else {
            result->loss_pct = 100.0 * (packets_sent - rx.packets_recv) / packets_sent;
        }
    } else {
        result->loss_pct = 0.0;
    }

    if (elapsed > 0) {
        result->achieved_pps  = packets_sent / elapsed;
        result->achieved_mbps = (bytes_sent * 8.0) / (elapsed * 1e6);
    }

    if (latency) {
        latency_recorder_stats(latency, &result->latency);
    }

    rfc2544_log(LOG_DEBUG, "Custom trial complete: sent=%lu, recv=%lu, loss=%.4f%%", packets_sent,
                rx.packets_recv, result->loss_pct);

    /* Cleanup */
    free(slots);
    free(latency);
    free(seen);
    trial_timer_destroy(timer);
    pacing_destroy(pacer);
    free(pkt_buffer);

    return 0;
}

/* A device that forwards for this long after an outage has come back. */
#define RESUMED_FOR_NS (2ULL * NS_PER_SEC)

/* The master's own kernel drops since the last call; 0 where it cannot say. */
static uint64_t kernel_drops(rfc2544_ctx_t *ctx, worker_ctx_t *wctx)
{
    return kernel_drops_or_none(take_kernel_drops(ctx, wctx));
}

/* The frames, buffers and pacer of one numbered stream. */
typedef struct {
    uint32_t      packet_size;
    uint8_t      *frame;
    uint8_t      *slots;
    size_t        payload_offset;
    pacing_ctx_t *pacer;
    uint64_t      started_ns;
    packet_t      tx_pkts[TX_BURST_MAX];
    packet_t      rx_pkts[64];
} numbered_stream_t;

static void numbered_stream_close(numbered_stream_t *s)
{
    pacing_destroy(s->pacer);
    free(s->slots);
    free(s->frame);
}

static int numbered_stream_open(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                                numbered_stream_t *s)
{
    memset(s, 0, sizeof(*s));
    int ret = rfc2544_prepare_platform(ctx);
    if (ret < 0) {
        return ret;
    }
    s->packet_size = frame_size - RFC2544_FCS_SIZE;
    s->frame       = malloc(s->packet_size);
    s->slots       = malloc((size_t)TX_BURST_MAX * s->packet_size);
    s->pacer       = pacing_create(ctx->line_rate, frame_size, rate_pct);
    if (!s->frame || !s->slots || !s->pacer) {
        numbered_stream_close(s);
        return -ENOMEM;
    }
    const rfc2544_payload_t *payload = rfc2544_create_packet_template(
        s->frame, s->packet_size, ctx->local_mac, ctx->way.remote_mac, ctx->way.local_ip,
        ctx->way.remote_ip, ctx->source_port, ctx->remote_port, ctx->way.dscp, ctx->way.vlan_tag);
    if (!payload) {
        numbered_stream_close(s);
        return -EINVAL;
    }
    s->payload_offset = (size_t)((const uint8_t *)payload - s->frame);
    kernel_drops(ctx, &ctx->workers[0]);
    pacing_reset(s->pacer);
    s->started_ns = get_timestamp_ns();
    return 0;
}

/* Send up to `count` frames numbered from `first`; returns how many went out. */
static uint64_t numbered_stream_send(rfc2544_ctx_t *ctx, numbered_stream_t *s, uint64_t first,
                                     uint32_t count, uint64_t tx_ns)
{
    for (uint32_t i = 0; i < count; i++) {
        uint8_t       *slot = s->slots + (size_t)i * s->packet_size;
        const uint32_t seq  = (uint32_t)(first + i);
        memcpy(slot, s->frame, s->packet_size);
        rfc2544_stamp_packet((rfc2544_payload_t *)(slot + s->payload_offset), seq, tx_ns);
        s->tx_pkts[i] =
            (packet_t){.data = slot, .len = s->packet_size, .timestamp = tx_ns, .seq_num = seq};
    }
    const int sent = send_burst(ctx, &ctx->workers[0], s->pacer, s->tx_pkts, count);
    return sent > 0 ? (uint64_t)sent : 0;
}

/* Read what has come back of this stream; returns how many frames were new. */
static uint64_t numbered_stream_receive(rfc2544_ctx_t *ctx, numbered_stream_t *s, outage_t *outage)
{
    worker_ctx_t *wctx     = &ctx->workers[0];
    uint64_t      returned = 0;
    const int     count    = ctx->platform->recv_batch(wctx, s->rx_pkts, 64);
    for (int i = 0; i < count; i++) {
        uint32_t       len;
        vlan_tags_t    tags;
        const uint8_t *data = untagged_frame(ctx, &s->rx_pkts[i], &len, &tags);
        if (!rfc2544_is_valid_response(data, len)) {
            continue;
        }
        const uint64_t tx_ns = rfc2544_get_tx_timestamp(data, len);
        if (tx_ns < s->started_ns) {
            continue; /* An earlier trial's */
        }
        if (outage_received(outage, rfc2544_get_seq_num(data, len), tx_ns)) {
            returned++;
            note_marks(&ctx->way, data, tags);
        }
    }
    if (count > 0) {
        ctx->platform->release_batch(wctx, s->rx_pkts, count);
    }
    return returned;
}

/*
 * One unbroken stream, for timing what a device does to it. Its rate may change
 * once, in the send loop itself: the trials above stop, drain and start again,
 * which hides what happens in between (D-STEM-151).
 */
int run_outage_stream(rfc2544_ctx_t *ctx, uint32_t frame_size, const stream_plan_t *plan,
                      stream_outcome_t *out)
{
    memset(out, 0, sizeof(*out));
    outage_init(&out->outage);
    numbered_stream_t s;
    int               ret = numbered_stream_open(ctx, frame_size, plan->first_rate_pct, &s);
    if (ret < 0) {
        return ret;
    }

    worker_ctx_t  *wctx       = &ctx->workers[0];
    const uint64_t change_ns  = s.started_ns + plan->first_sec * NS_PER_SEC;
    const uint64_t end_ns     = change_ns + plan->second_sec * NS_PER_SEC;
    uint64_t       now        = s.started_ns;
    uint64_t       sent_at    = s.started_ns;
    uint64_t       first_sent = 0;

    while (now < end_ns && !ctx->cancel_requested) {
        if (out->changed_ns == 0 && now >= change_ns) {
            out->first_offered_pct = pacing_rate_pct(s.pacer);
            pacing_set_rate(s.pacer, plan->second_rate_pct);
            pacing_reset(s.pacer);
            kernel_drops(ctx, wctx);
            out->changed_ns          = now;
            out->longest_send_gap_ns = 0;
            sent_at                  = now;
        }

        uint64_t       tx_ns;
        const uint32_t burst = claim_burst(ctx, &ctx->workers[0], s.pacer, &tx_ns);
        out->frames_sent += numbered_stream_send(ctx, &s, out->frames_sent, burst, tx_ns);
        /* Nothing is known of the device between one send and the next. */
        if (tx_ns - sent_at > out->longest_send_gap_ns) {
            out->longest_send_gap_ns = tx_ns - sent_at;
        }
        sent_at = tx_ns;
        if (out->changed_ns != 0 && out->gave_up_ns == 0 && pacing_frames_given_up(s.pacer) > 0) {
            out->gave_up_ns = tx_ns;
        }
        first_sent = out->changed_ns == 0 ? out->frames_sent : first_sent;
        do {
            out->frames_returned += numbered_stream_receive(ctx, &s, &out->outage);
        } while (!pacing_due(s.pacer) && !ctx->cancel_requested);

        now = get_timestamp_ns();
        if (plan->stop_after_gap && out->outage.longest_ns >= OUTAGE_MIN_NS &&
            now > out->outage.longest_end_ns + RESUMED_FOR_NS) {
            break;
        }
    }

    const uint64_t first_ended = out->changed_ns ? out->changed_ns : now;
    const double   due = (double)calc_max_pps(ctx->line_rate, frame_size) * plan->first_rate_pct /
                       100.0 * (double)(first_ended - s.started_ns) / (double)NS_PER_SEC;
    out->first_rate_short = (double)first_sent < due * (1.0 - RFC2544_GENERATOR_TOLERANCE);

    const uint64_t drained_by = now + STRAGGLER_WAIT_NS;
    while (out->frames_returned < out->frames_sent && get_timestamp_ns() < drained_by) {
        out->frames_returned += numbered_stream_receive(ctx, &s, &out->outage);
    }
    out->host_drops = kernel_drops(ctx, wctx);
    outage_finish(&out->outage, out->frames_sent);
    standing_wait_t card;
    pacing_standing_wait(s.pacer, &card);
    out->card_wait_ns = card.most_ns;
    numbered_stream_close(&s);
    return 0;
}

/* RFC 2544 section 26.4 has a trial last at least 2 s. The silence after a burst
 * lets the device empty its buffers, or the next burst finds them part full. */
#define BURST_TRIAL_NS (2ULL * NS_PER_SEC)
#define BURST_REST_NS  NS_PER_SEC

static void rest_until(const rfc2544_ctx_t *ctx, uint64_t deadline_ns)
{
    while (get_timestamp_ns() < deadline_ns && !ctx->cancel_requested) {
        usleep(10000);
    }
}

/*
 * The longest part of a burst, less what this computer's pauses in it may have been worth to
 * the device. The line was busy for a time per frame and idle for the rest. A frame left at
 * the earliest when its send call began and at the latest when it ended, so the idle time
 * is never put too low.
 */
typedef struct {
    double frame_ns;
    double of_pause; /* As in burst_cost_t */
    double of_clocks;
    double frames;
    double earliest_free_ns; /* When the line has carried all of them */
    double latest_free_ns;
    double least_before;     /* What was left before the best part to begin */
    double frames_before;
    double longest;
} proven_part_t;

/* What is left of the frames so far if the line has carried them at free_ns. */
static double frames_left(const proven_part_t *p, double free_ns)
{
    const double took = free_ns / p->frame_ns;
    return p->frames - p->of_pause * (took - p->frames) + p->of_clocks * took;
}

static void proven_part_sent(proven_part_t *p, uint64_t count, double began_ns, double ended_ns)
{
    p->earliest_free_ns = fmax(p->earliest_free_ns, began_ns);
    p->latest_free_ns   = fmax(p->latest_free_ns, ended_ns);

    const double before = frames_left(p, p->earliest_free_ns);
    if (p->frames <= 0 || before < p->least_before) {
        p->least_before  = before;
        p->frames_before = p->frames;
    }

    p->frames += (double)count;
    p->earliest_free_ns += (double)count * p->frame_ns;
    p->latest_free_ns += (double)count * p->frame_ns;
    p->longest = fmax(p->longest, fmin(p->frames - p->frames_before,
                                       frames_left(p, p->latest_free_ns) - p->least_before));
}

/* One burst of `frames` frames, as close together as the line allows, and what
 * came back of it. */
int run_burst(rfc2544_ctx_t *ctx, uint32_t frame_size, uint64_t frames, burst_cost_t cost,
              burst_outcome_t *out)
{
    memset(out, 0, sizeof(*out));
    outage_t outage;
    outage_init(&outage);
    numbered_stream_t s;
    int               ret = numbered_stream_open(ctx, frame_size, 100.0, &s);
    if (ret < 0) {
        return ret;
    }

    /* Exact, since a millionth of each frame's time adds up over a long burst. */
    proven_part_t part = {
        .frame_ns = (double)(s.packet_size + WIRE_OVERHEAD) * 8.0 * (double)NS_PER_SEC /
                    (double)ctx->line_rate,
        .of_pause  = cost.of_pause,
        .of_clocks = cost.of_clocks,
    };
    proven_part_t forgiving = part;
    forgiving.of_clocks     = cost.forgiven;

    uint64_t last_sent_ns = get_timestamp_ns();
    while (out->frames_sent < frames && !ctx->cancel_requested) {
        const uint64_t left = frames - out->frames_sent;
        uint64_t       tx_ns;
        const uint32_t due  = claim_burst(ctx, &ctx->workers[0], s.pacer, &tx_ns);
        const uint64_t sent = numbered_stream_send(ctx, &s, out->frames_sent,
                                                   due < left ? due : (uint32_t)left, tx_ns);
        out->frames_sent += sent;
        if (sent > 0) {
            last_sent_ns          = tx_ns;
            const double began_ns = (double)(tx_ns - s.started_ns);
            const double done_ns  = (double)(get_timestamp_ns() - s.started_ns);
            proven_part_sent(&part, sent, began_ns, done_ns);
            proven_part_sent(&forgiving, sent, began_ns, done_ns);
        } else if (cannot_send(ctx, last_sent_ns)) {
            /* A missing port ends the test, however long the burst had paused until then. */
            numbered_stream_close(&s);
            return -ENETDOWN;
        }
        /* A sleep until the next slot ends too late, and a full line leaves no time to
         * make that up. */
        do {
            out->frames_returned += numbered_stream_receive(ctx, &s, &outage);
        } while (out->frames_sent < frames && !pacing_due(s.pacer) && !ctx->cancel_requested);
    }
    const uint64_t ended_ns = get_timestamp_ns();
    while (out->frames_returned < out->frames_sent && !ctx->cancel_requested &&
           get_timestamp_ns() < ended_ns + STRAGGLER_WAIT_NS) {
        out->frames_returned += numbered_stream_receive(ctx, &s, &outage);
    }
    outage_finish(&outage, out->frames_sent);
    out->first_lost          = outage.first_lost;
    out->host_drops          = kernel_drops(ctx, &ctx->workers[0]);
    const uint64_t rested_ns = ended_ns + BURST_REST_NS;
    rest_until(ctx, rested_ns > s.started_ns + BURST_TRIAL_NS ? rested_ns
                                                              : s.started_ns + BURST_TRIAL_NS);

    const double took_ns = (double)(ended_ns - s.started_ns);
    const double line_ns = (double)frames * part.frame_ns;
    out->line_share_pct  = took_ns > line_ns ? 100.0 * line_ns / took_ns : 100.0;
    out->proven          = (uint64_t)part.longest;
    out->forgiving       = (uint64_t)forgiving.longest;
    numbered_stream_close(&s);
    return 0;
}

/**
 * Send exactly count frames, one every interval_ms, and collect their replies
 * (the UDP probe). A rate and duration cannot express this: a
 * probe rate is far below any line-rate percentage the pacer resolves, and
 * the frame count then follows the duration instead of the configuration
 * (#1736). A reply is awaited until the next probe's slot, and the last one
 * for one more interval.
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param count Frames to send
 * @param interval_ms Time between frames, in milliseconds
 * @param signature Custom 7-byte signature
 * @param stream_id Stream identifier
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_probe_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, uint32_t count, uint32_t interval_ms,
                    const char *signature, uint32_t stream_id, trial_result_t *result)
{
    if (!ctx || !result || !signature || count == 0 || interval_ms == 0) {
        return -EINVAL;
    }

    memset(result, 0, sizeof(*result));

    int prepare_ret = rfc2544_prepare_platform(ctx);
    if (prepare_ret < 0) {
        return prepare_ret;
    }

    worker_ctx_t *wctx = &ctx->workers[0];

    const uint32_t packet_size = frame_size - RFC2544_FCS_SIZE;
    uint8_t       *pkt_buffer  = malloc(packet_size);
    if (!pkt_buffer) {
        return -ENOMEM;
    }

    custom_payload_t *payload = custom_create_packet_template(
        pkt_buffer, packet_size, ctx->local_mac, destination(ctx, signature), ctx->way.local_ip,
        ctx->way.remote_ip, ctx->source_port, ctx->remote_port, stream_id, signature, ctx->way.dscp,
        ctx->way.vlan_tag);
    if (!payload) {
        free(pkt_buffer);
        return -EINVAL;
    }

    frames_seen_t *seen = frames_seen_create();
    if (!seen) {
        free(pkt_buffer);
        return -ENOMEM;
    }

    latency_recorder_t *latency = NULL;
    if (ctx->config.measure_latency) {
        latency = latency_recorder_create();
        if (!latency) {
            free(seen);
            free(pkt_buffer);
            return -ENOMEM;
        }
    }

    trial_rx_t rx = {
        .signature        = answer_to(signature),
        .measured_from_ns = UINT64_MAX,
        .seen             = seen,
        .latency          = latency,
        .answered_with    = answer_key(ctx, signature),
    };

    packet_t tx_pkt = {.data = pkt_buffer, .len = packet_size};
    packet_t rx_pkts[64];
    memset(rx_pkts, 0, sizeof(rx_pkts));

    const uint64_t interval_ns  = (uint64_t)interval_ms * 1000000ULL;
    const uint64_t start_ns     = get_timestamp_ns();
    uint64_t       packets_sent = 0;
    int            ret          = 0;

    while (packets_sent < count && !ctx->cancel_requested) {
        uint64_t tx_ts = get_timestamp_ns();
        stamp(payload, (uint32_t)packets_sent, tx_ts, rx.answered_with);
        tx_pkt.timestamp = tx_ts;
        tx_pkt.seq_num   = (uint32_t)packets_sent;

        int sent = ctx->platform->send_batch(wctx, &tx_pkt, 1);
        if (sent < 0) {
            ret = sent;
            break;
        }
        if (sent == 0) {
            if (cannot_send(ctx, start_ns + packets_sent * interval_ns)) {
                ret = -ENETDOWN;
                break;
            }
            /* TX ring full: reap replies and try the same probe again. */
            trial_receive_measured(ctx, wctx, rx_pkts, &rx);
            continue;
        }
        if (packets_sent == 0) {
            rx.measured_from_ns = tx_ts;
        }
        packets_sent++;

        const uint64_t next_slot = start_ns + packets_sent * interval_ns;
        while (get_timestamp_ns() < next_slot && !ctx->cancel_requested) {
            trial_receive_measured(ctx, wctx, rx_pkts, &rx);
        }
    }

    const uint64_t sending_ns = get_timestamp_ns() - start_ns;
    drain_stragglers(ctx, wctx, rx_pkts, &rx, packets_sent);

    result->packets_sent = packets_sent;
    result->packets_recv = rx.packets_recv;
    result->bytes_sent   = packets_sent * frame_size;
    result->elapsed_sec  = (double)sending_ns / NS_PER_SEC;
    if (packets_sent > 0 && rx.packets_recv < packets_sent) {
        result->loss_pct = 100.0 * (double)(packets_sent - rx.packets_recv) / packets_sent;
    }
    if (result->elapsed_sec > 0) {
        result->achieved_pps  = packets_sent / result->elapsed_sec;
        result->achieved_mbps = (result->bytes_sent * 8.0) / (result->elapsed_sec * 1e6);
    }
    if (latency) {
        latency_recorder_stats(latency, &result->latency);
    }

    rfc2544_log(LOG_DEBUG, "Probe trial complete: sent=%lu, recv=%lu, loss=%.4f%%", packets_sent,
                rx.packets_recv, result->loss_pct);

    free(latency);
    free(seen);
    free(pkt_buffer);

    return ret;
}

/* ============================================================================
 * Throughput Test (Section 26.1)
 * ============================================================================ */

/* The binary search of Section 26.1 over one stream, fixed-size or mixed. */
static int throughput_search(rfc2544_ctx_t *ctx, const imix_config_t *mix,
                             throughput_result_t *result)
{
    /* Calculate max theoretical PPS */
    uint64_t max_pps = imix_max_pps(ctx->line_rate, mix);
    rfc2544_log(LOG_DEBUG, "Max theoretical rate: %lu pps", max_pps);

    /* Binary search for max throughput with 0% loss */
    double   low          = 0.0;
    double   high         = ctx->config.initial_rate_pct;
    double   best_offered = 0.0; /* What the best trial offered, not what it was asked for */
    uint32_t iterations   = 0;
    uint64_t total_frames = 0;
    uint64_t total_recv   = 0;

    /* What the wire actually carried in the best trial, and whether the generator
     * could offer it at all. */
    double best_achieved_pps  = 0.0;
    double best_achieved_mbps = 0.0;
    bool   generator_limited  = false;
    bool   best_short         = false; /* The best trial left out some of its rate */
    /* Whether the lowest rate that lost frames did so by this computer's doing. */
    bool     high_unsettled = false;
    uint32_t repeats        = 0;
    uint32_t repeats_here   = 0;

    while ((high - low) > ctx->config.resolution_pct && iterations < ctx->config.max_iterations &&
           !ctx->cancel_requested) {
        double current_rate = (low + high) / 2.0;

        rfc2544_log(LOG_DEBUG, "Iteration %u: testing %.2f%%", iterations, current_rate);

        /* Run trial at current rate */
        trial_result_t trial;
        int            ret = run_trial_mix(ctx, mix, current_rate, ctx->config.trial_duration_sec,
                                           ctx->config.warmup_sec, &trial);

        if (ret < 0) {
            rfc2544_log(LOG_ERROR, "Trial failed: %d", ret);
            return ret;
        }

        total_frames += trial.packets_sent;
        total_recv += trial.packets_recv;

        /* Loss first: a trial that lost frames is not a throughput at any rate,
         * however far short of its offered load the generator fell. Judged
         * after the generator limit, a trial with nothing reflected was
         * reported as the throughput (#1446). */
        if (trial_spoiled(&trial, ctx->config.acceptable_loss) &&
            repeats_here < SPOILED_REPEATS_PER_RATE && repeats < SPOILED_REPEATS_PER_SEARCH) {
            repeats_here++;
            repeats++;
            rfc2544_log(LOG_WARN,
                        "%.4f%% lost at %.2f%%, which this computer could have caused itself; "
                        "running the trial again",
                        trial.loss_pct, current_rate);
            continue;
        }
        if (trial_paused(&trial, ctx->config.acceptable_loss) && repeats_here == 0 &&
            repeats < SPOILED_REPEATS_PER_SEARCH) {
            repeats_here++;
            repeats++;
            rfc2544_log(LOG_WARN,
                        "%" PRIu64 " frames were not sent at %.2f%%; running the trial again",
                        trial.frames_not_sent, current_rate);
            continue;
        }
        repeats_here = 0;
        if (trial.loss_pct > ctx->config.acceptable_loss) {
            high           = current_rate;
            high_unsettled = trial_spoiled(&trial, ctx->config.acceptable_loss);
            rfc2544_log(LOG_DEBUG, "  Fail: loss=%.4f%%, reducing rate", trial.loss_pct);
            iterations++;
            continue;
        }

        /* A trial the generator could not drive to the offered load measures
         * nothing about that load: loss reads 0 % because everything offered
         * came back, and the search then walks the rate up on evidence it does
         * not have (#1233). Stop, and report what the wire carried. */
        const double demanded_pps = (double)max_pps * current_rate / 100.0;
        if (demanded_pps > 0.0 &&
            trial.achieved_pps < demanded_pps * (1.0 - RFC2544_GENERATOR_TOLERANCE)) {
            generator_limited  = true;
            best_offered       = trial.offered_rate_pct;
            best_achieved_pps  = trial.achieved_pps;
            best_achieved_mbps = trial.achieved_mbps;
            result->latency    = trial.latency;
            iterations++;
            rfc2544_log(LOG_WARN,
                        "Generator limited at %.2f%%: demanded %.0f pps, achieved %.0f pps; "
                        "stopping the search",
                        current_rate, demanded_pps, trial.achieved_pps);
            break;
        }

        /* Success - try higher rate. A trial that was short twice is no fault of the
         * device, but the rate it stands for was not all sent. */
        best_short         = trial_short(&trial);
        best_offered       = trial.offered_rate_pct;
        low                = current_rate;
        best_achieved_pps  = trial.achieved_pps;
        best_achieved_mbps = trial.achieved_mbps;
        rfc2544_log(LOG_DEBUG, "  Pass: loss=%.4f%%, new best=%.2f%%", trial.loss_pct,
                    best_offered);

        /* Store latency from best rate */
        result->latency = trial.latency;

        iterations++;
    }

    /* A search that this computer stopped, either way, found a lower bound. */
    generator_limited = generator_limited || high_unsettled || best_short;

    /* Store result. The reported rate is the best trial's own achieved figure;
     * deriving it from the offered rate reported that load as measured. */
    result->frame_size        = mix->entry_count == 1 ? mix->entries[0].frame_size : 0;
    result->avg_frame_size    = imix_mean_frame_size(mix);
    result->max_rate_pps      = best_achieved_pps;
    result->max_rate_mbps     = best_achieved_mbps;
    result->max_rate_pct      = (max_pps > 0) ? (best_achieved_pps / (double)max_pps * 100.0) : 0.0;
    result->offered_rate_pct  = best_offered;
    result->generator_limited = generator_limited;
    result->iterations        = iterations;
    result->frames_tested     = total_frames;
    result->frames_received   = total_recv;

    rfc2544_log(LOG_INFO,
                "Throughput result: %.4f%% measured (%.2f Mbps, %.0f pps) at %.2f%% offered%s",
                result->max_rate_pct, result->max_rate_mbps, result->max_rate_pps,
                result->offered_rate_pct, generator_limited ? " [generator limited]" : "");

    return 0;
}

int rfc2544_throughput_test(rfc2544_ctx_t *ctx, uint32_t frame_size, throughput_result_t *result,
                            uint32_t *result_count)
{
    if (!ctx || !result) {
        return -EINVAL;
    }

    rfc2544_log(LOG_INFO, "Throughput test: frame_size=%u", frame_size);

    const imix_config_t fixed = {.entry_count = 1, .entries = {{frame_size, 1}}};
    int                 ret   = throughput_search(ctx, &fixed, result);
    if (ret == 0 && result_count) {
        *result_count = 1;
    }
    return ret;
}

int rfc2544_imix_throughput_test(rfc2544_ctx_t *ctx, const imix_config_t *mix,
                                 throughput_result_t *result)
{
    if (!ctx || !result || imix_validate(mix, RFC2544_MIN_FRAME_SIZE) < 0) {
        return -EINVAL;
    }

    rfc2544_log(LOG_INFO, "Throughput test: IMIX of %u sizes, mean %.2f bytes", mix->entry_count,
                imix_mean_frame_size(mix));

    return throughput_search(ctx, mix, result);
}

/* ============================================================================
 * Latency Test (Section 26.2)
 * ============================================================================ */

/* One latency trial (Section 26.2) over one stream, fixed-size or mixed. */
static int latency_trial(rfc2544_ctx_t *ctx, const imix_config_t *mix, double load_pct,
                         latency_result_t *result)
{
    /* Enable latency measurement for this trial */
    bool orig_measure           = ctx->config.measure_latency;
    ctx->config.measure_latency = true;

    /* Run trial at specified load */
    trial_result_t trial;
    int            ret = run_trial_mix(ctx, mix, load_pct, ctx->config.trial_duration_sec,
                                       ctx->config.warmup_sec, &trial);

    ctx->config.measure_latency = orig_measure;

    if (ret < 0) {
        rfc2544_log(LOG_ERROR, "Latency trial failed: %d", ret);
        return ret;
    }

    result->frame_size       = mix->entry_count == 1 ? mix->entries[0].frame_size : 0;
    result->offered_rate_pct = trial.offered_rate_pct;
    result->sent_short       = trial_short(&trial);
    /* Of what was due, not of the clock's time: a trial ends between two frames. */
    result->sent_rate_pct = trial.offered_rate_pct * (double)trial.packets_sent /
                            fmax(1, (double)(trial.packets_sent + trial.frames_not_sent));
    result->host_mean_ns = trial.host_delay.mean_ms * 1e6;
    result->host_max_ns  = trial.host_delay.most_ms * 1e6;
    result->latency      = trial.latency;

    rfc2544_log(LOG_INFO, "Latency result: min=%.1f us, avg=%.1f us, max=%.1f us",
                result->latency.min_ns / 1000.0, result->latency.avg_ns / 1000.0,
                result->latency.max_ns / 1000.0);

    return 0;
}

int rfc2544_latency_test(rfc2544_ctx_t *ctx, uint32_t frame_size, double load_pct,
                         latency_result_t *result)
{
    if (!ctx || !result) {
        return -EINVAL;
    }

    rfc2544_log(LOG_INFO, "Latency test: frame_size=%u, load=%.2f%%", frame_size, load_pct);

    const imix_config_t fixed = {.entry_count = 1, .entries = {{frame_size, 1}}};
    return latency_trial(ctx, &fixed, load_pct, result);
}

int rfc2544_imix_latency_test(rfc2544_ctx_t *ctx, const imix_config_t *mix, double load_pct,
                              latency_result_t *result)
{
    if (!ctx || !result || imix_validate(mix, RFC2544_MIN_FRAME_SIZE) < 0) {
        return -EINVAL;
    }

    rfc2544_log(LOG_INFO, "Latency test: IMIX of %u sizes, load=%.2f%%", mix->entry_count,
                load_pct);

    return latency_trial(ctx, mix, load_pct, result);
}

/* A trial of the loss sweep. A sweep has no limit to hold a trial to, so one that
 * lost frames this computer could have lost itself is run again, and the one with
 * the least of them is kept. */
static int cleanest_loss_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                               uint32_t *repeats, trial_result_t *cleanest)
{
    for (uint32_t here = 0;; here++) {
        trial_result_t trial;
        const int      ret = run_trial(ctx, frame_size, rate_pct, ctx->config.trial_duration_sec,
                                       ctx->config.warmup_sec, &trial);
        if (ret < 0) {
            return ret;
        }
        if (here == 0 || host_loss_pct(trial.host_frames, trial.packets_sent) <
                             host_loss_pct(cleanest->host_frames, cleanest->packets_sent)) {
            *cleanest = trial;
        }
        if (cleanest->loss_pct <= 0 || cleanest->host_frames == 0 || cleanest->packets_recv == 0 ||
            here == SPOILED_REPEATS_PER_RATE || *repeats == SPOILED_REPEATS_PER_SEARCH ||
            ctx->cancel_requested) {
            return 0;
        }
        (*repeats)++;
        rfc2544_log(LOG_WARN,
                    "%.4f%% lost at %.2f%%, some of which this computer could have caused itself; "
                    "running the trial again",
                    trial.loss_pct, rate_pct);
    }
}

/* ============================================================================
 * Frame Loss Test (Section 26.3)
 * ============================================================================ */

int rfc2544_frame_loss_test(rfc2544_ctx_t *ctx, uint32_t frame_size, frame_loss_point_t *results,
                            uint32_t max_results, uint32_t *result_count)
{
    if (!ctx || !results || !result_count) {
        return -EINVAL;
    }

    const double start = ctx->config.loss_start_pct;
    const double step  = ctx->config.loss_step_pct;
    if (!(step > 0.0)) {
        return -EINVAL;
    }
    /* The levels are counted up front, so a fine step cannot write past the
     * caller's array, and each rate comes from its index: subtracting 0.1 nine
     * hundred times drifts past the last level. */
    const double levels = floor((start - ctx->config.loss_end_pct) / step + 1e-6) + 1.0;
    if (levels > (double)max_results) {
        return -ENOSPC;
    }

    rfc2544_log(LOG_INFO, "Frame loss test: frame_size=%u", frame_size);

    uint32_t     count   = 0;
    uint32_t     repeats = 0;
    const double max_pps = (double)calc_max_pps(ctx->line_rate, frame_size);

    while ((double)count < levels && !ctx->cancel_requested) {
        const double rate = start - step * (double)count;
        rfc2544_log(LOG_DEBUG, "Testing at %.2f%% load", rate);

        /* Run trial at this rate */
        trial_result_t trial = {0};
        int            ret   = cleanest_loss_trial(ctx, frame_size, rate, &repeats, &trial);

        if (ret < 0) {
            rfc2544_log(LOG_ERROR, "Frame loss trial failed: %d", ret);
            return ret;
        }

        results[count].offered_rate_pct = trial.offered_rate_pct;
        results[count].actual_rate_mbps = trial.achieved_mbps;
        results[count].frames_sent      = trial.packets_sent;
        results[count].frames_recv      = trial.packets_recv;
        results[count].loss_pct         = trial.loss_pct;
        results[count].sent_rate_pct    = max_pps > 0 ? 100.0 * trial.achieved_pps / max_pps : 0.0;
        results[count].sent_short       = trial_short(&trial);
        results[count].host_loss_pct =
            fmin(trial.loss_pct, host_loss_pct(trial.host_frames, trial.packets_sent));

        rfc2544_log(LOG_DEBUG, "  Result: sent=%lu, recv=%lu, loss=%.4f%%", trial.packets_sent,
                    trial.packets_recv, trial.loss_pct);

        count++;
    }

    *result_count = count;
    return 0;
}

/* ============================================================================
 * Results Printing
 * ============================================================================ */

void rfc2544_print_results(const rfc2544_ctx_t *ctx)
{
    if (!ctx) {
        return;
    }

    printf("\n");
    printf("=================================================================\n");
    printf("RFC 2544 Test Results\n");
    printf("=================================================================\n");
    printf("Interface: %s\n", ctx->interface);
    printf("Line rate: %.2f Gbps\n", ctx->line_rate / 1e9);
    printf("\n");

    /* Throughput results */
    if (ctx->throughput_count > 0) {
        printf("Throughput Test Results (Section 26.1)\n");
        printf("-----------------------------------------------------------------\n");
        printf("%-10s %12s %12s %15s %10s %10s\n", "Frame", "Measured", "Measured", "Measured",
               "Offered", "Iterations");
        printf("%-10s %12s %12s %15s %10s %10s\n", "Size", "(%)", "(Mbps)", "(pps)", "(%)", "");
        printf("-----------------------------------------------------------------\n");
        for (uint32_t i = 0; i < ctx->throughput_count; i++) {
            const throughput_result_t *r = &ctx->throughput_results[i];
            printf("%-10u %11.4f%% %12.2f %15.0f %9.2f%% %10u%s\n", r->frame_size, r->max_rate_pct,
                   r->max_rate_mbps, r->max_rate_pps, r->offered_rate_pct, r->iterations,
                   r->generator_limited ? "  GENERATOR LIMITED" : "");
        }
        printf("\n");
    }

    /* Latency results */
    if (ctx->latency_count > 0) {
        printf("Latency Test Results (Section 26.2)\n");
        printf("-----------------------------------------------------------------\n");
        printf("%-10s %10s %12s %12s %12s\n", "Frame", "Load", "Min", "Avg", "Max");
        printf("%-10s %10s %12s %12s %12s\n", "Size", "(%)", "(us)", "(us)", "(us)");
        printf("-----------------------------------------------------------------\n");
        for (uint32_t i = 0; i < ctx->latency_count; i++) {
            const latency_result_t *r = &ctx->latency_results[i];
            printf("%-10u %9.2f%% %12.1f %12.1f %12.1f\n", r->frame_size, r->offered_rate_pct,
                   r->latency.min_ns / 1000.0, r->latency.avg_ns / 1000.0,
                   r->latency.max_ns / 1000.0);
        }
        printf("\n");
    }

    /* Frame loss results */
    if (ctx->loss_count > 0) {
        printf("Frame Loss Test Results (Section 26.3)\n");
        printf("-----------------------------------------------------------------\n");
        printf("%-12s %15s %15s %12s\n", "Offered", "Frames", "Frames", "Loss");
        printf("%-12s %15s %15s %12s\n", "Load (%)", "Sent", "Received", "(%)");
        printf("-----------------------------------------------------------------\n");
        for (uint32_t i = 0; i < ctx->loss_count; i++) {
            const frame_loss_point_t *r = &ctx->loss_results[i];
            printf("%11.2f%% %15llu %15llu %11.4f%%\n", r->offered_rate_pct,
                   (unsigned long long)r->frames_sent, (unsigned long long)r->frames_recv,
                   r->loss_pct);
        }
        printf("\n");
    }

    /* Back-to-back results */
    if (ctx->burst_count > 0) {
        printf("Back-to-Back Test Results (Section 26.4)\n");
        printf("-----------------------------------------------------------------\n");
        printf("%-10s %15s %10s\n", "Frame Size", "Burst (frames)", "Trials");
        printf("-----------------------------------------------------------------\n");
        for (uint32_t i = 0; i < ctx->burst_count; i++) {
            const burst_result_t *r = &ctx->burst_results[i];
            printf("%-10u %15.0f %10u\n", r->frame_size, r->mean_burst, r->trials);
        }
        printf("\n");
    }

    printf("=================================================================\n");
}
