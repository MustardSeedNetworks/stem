/*
 * rfc2544_internal.h - Internal structures for RFC 2544 implementation
 *
 * This file contains the internal struct definitions that are shared
 * between core.c and y1564.c but not exposed to the public API.
 */

#ifndef RFC2544_INTERNAL_H
#define RFC2544_INTERNAL_H

#include <stdatomic.h>

#include <net/if.h>
#include <pthread.h>

#include "platform_config.h"
#include "rfc2544.h"
#include "stem_packet_path.h"
#include "stem_vlan.h"

/* How long a trial keeps collecting replies after it stops sending */
#define STRAGGLER_WAIT_NS (100ULL * 1000000ULL)

/* Most frames a trial sends for one kick of the transmit ring when it has
 * fallen behind its pacer. It matches the 32 frames the kernel moves per kick
 * of an AF_XDP socket in copy mode, so one kick sends the whole burst. */
#define TX_BURST_MAX 32U

/* Frame loss points rfc2544_run keeps across every frame size */
#define MAX_LOSS_RESULTS 100U

/* Forward declarations */
typedef struct platform_ops platform_ops_t;

/* Per-worker context (for multi-queue support) */
typedef struct {
    int   worker_id;
    int   queue_id;
    void *pctx; /* Platform-specific context */

    /* Stats */
    uint64_t tx_packets;
    uint64_t tx_bytes;
    uint64_t rx_packets;
    uint64_t rx_bytes;
    uint64_t tx_errors;
    uint64_t rx_errors;
} worker_ctx_t;

/* A frame to send, or one that was received */
typedef struct {
    uint8_t   *data;
    uint32_t   len;
    uint64_t   timestamp; /* TX or RX timestamp in nanoseconds */
    uint32_t   seq_num;
    vlan_tag_t vlan_tag;  /* The tag that the kernel took out of a received frame, or 0 */
} packet_t;

/* What a frame takes on the wire beside packet_t's len: the FCS, the preamble and the gap */
#define WIRE_OVERHEAD 24U

/* What the marks of the frames that came back show. A frame that changed on its way
 * counts as received all the same. */
typedef struct {
    uint64_t    compared;
    uint64_t    changed;
    vlan_tags_t changed_to; /* The first one's tags */
} marks_seen_t;

/* The DSCP values of the frames that came back, how often each */
#define DSCP_VALUES 64
typedef struct {
    uint64_t came_back[DSCP_VALUES];
} dscp_seen_t;

/* How often links were lost or came, for the port and the cards below it. A bridge of more
 * cards than this is watched on the first ones. */
#define WATCHED_LINKS 32
typedef struct {
    uint32_t count;
    struct {
        char     name[IF_NAMESIZE];
        uint64_t changes;
    } link[WATCHED_LINKS];
} link_counts_t;

/* The two addresses frames go between, the marks they carry, and what came back of those */
typedef struct {
    uint8_t  remote_mac[6];
    uint32_t local_ip;
    uint32_t remote_ip;

    /* The VLAN tag every frame carries, 0 for none, and what became of it */
    vlan_tag_t   vlan_tag;
    marks_seen_t marks_seen;

    /* The DSCP value every frame carries, compared only if someone chose it */
    uint8_t     dscp;
    bool        dscp_chosen;
    dscp_seen_t dscp_seen;
} frame_way_t;

typedef struct {
    uint32_t    service_id;
    frame_way_t way;
} service_way_t;

/* Main test context structure */
struct rfc2544_ctx {
    /* Configuration */
    rfc2544_config_t config;

    /* Marks the frames of a broadcast test and their answers (stem_broadcast.h) */
    stem_broadcast_key_t broadcast_key;

    /* Of the two-way trial that runs, for another thread to read (stem_twoway.h) */
    atomic_uint_fast64_t twoway_bytes_sent;
    atomic_uint_fast64_t twoway_frames_heard;
    atomic_uint_fast64_t twoway_frames_answering;

    /* State */
    _Atomic(test_state_t) state;
    atomic_bool           cancel_requested;

    /* Platform */
    const platform_ops_t *platform;
    worker_ctx_t         *workers;
    int                   num_workers;
    stem_packet_path_t    packet_path; /* set by rfc2544_prepare_platform */

    /* Interface info */
    char          interface[64];
    unsigned      if_index; /* The kernel gives a port that is plugged in again another one */
    link_counts_t links;    /* When the test began; none while nobody watches */
    uint64_t      line_rate;
    uint8_t       local_mac[6];
    uint16_t      source_port;
    uint16_t      remote_port;

    rfc2544_kept_program_t *kept_program; /* holds a reference; NULL for none */

    /* The way of every test's frames, except of the services that have their own */
    frame_way_t   way;
    service_way_t service_ways[Y1564_MAX_SERVICES];
    uint32_t      service_way_count;

    /* Timing */
    struct timespec start_time;
    struct timespec end_time;

    /* Results storage */
    throughput_result_t throughput_results[8]; /* 7 standard + 1 jumbo */
    uint32_t            throughput_count;
    latency_result_t    latency_results[80];   /* 10 load levels x 8 sizes */
    uint32_t            latency_count;
    frame_loss_point_t  loss_results[MAX_LOSS_RESULTS];
    uint32_t            loss_count;
    burst_result_t      burst_results[8];
    uint32_t            burst_count;

    /* Callbacks */
    progress_callback_t progress_cb;

    /* Sequence tracking */
    uint32_t        next_seq_num;
    pthread_mutex_t seq_lock;

    /* Latency tracking */
    uint64_t       *latency_samples;
    uint32_t        latency_sample_count;
    uint32_t        latency_sample_capacity;
    pthread_mutex_t latency_lock;
};

/* The XDP program that stays on its port between the tests of a run: some cards restart their
 * link when one comes or goes. Each test opens sockets of its own, and between two tests the
 * program hands every frame to the stack. A run can end while a test that was given up still
 * has its sockets open, so whoever lets go last takes the program off; the kernel does if the
 * process ends before that. NULL without AF_XDP. */
rfc2544_kept_program_t *rfc2544_kept_program_new(void); /* with the caller's reference */
rfc2544_kept_program_t *rfc2544_kept_program_hold(rfc2544_kept_program_t *kept);
void                    rfc2544_kept_program_release(rfc2544_kept_program_t *kept);
/* Has the tests to come use it; NULL gives each a program of its own. */
void rfc2544_keep_program(rfc2544_ctx_t *ctx, rfc2544_kept_program_t *kept);
/* Whether the test that is open had its XDP program taken off from outside. The replies then
 * go to the operating system, and what was counted is not the device's doing. */
bool rfc2544_program_removed(const rfc2544_ctx_t *ctx);
/* What happened to a test's port. Without its link, frames count as sent and are lost. */
typedef enum {
    PORT_READY,
    PORT_GONE,     /* as a USB adapter that is unplugged */
    PORT_OFF,      /* by an administrator of this computer */
    PORT_LINK_LOST /* for any time since the count was taken, and it may be back */
} port_state_t;

/* Counts for the port and for the network cards below it: a bond or a bridge keeps its own
 * link while another card has one. */
void rfc2544_count_links(const char *port, link_counts_t *counts);
/* changed gets the name of the port or card whose link changed since then, "" for none. */
port_state_t rfc2544_port_state(unsigned if_index, const char *port, const link_counts_t *then,
                                char changed[IF_NAMESIZE]);
/* Watches the port's link from now on; the next configuration ends that. */
void         rfc2544_watch_link(rfc2544_ctx_t *ctx);
port_state_t rfc2544_test_port(const rfc2544_ctx_t *ctx, char changed[IF_NAMESIZE]);

int rfc2544_set_peer(rfc2544_ctx_t *ctx, const uint8_t *remote_mac, const uint8_t *local_ip,
                     const uint8_t *remote_ip, uint16_t source_port, uint16_t remote_port);
/* Puts the VLAN with this ID and priority on every frame of the tests to come. */
int  rfc2544_set_vlan(rfc2544_ctx_t *ctx, uint16_t id, uint8_t priority);
void rfc2544_get_marks_seen(const rfc2544_ctx_t *ctx, marks_seen_t *seen);
/* Gives the frames of one Y.1564 service their own addresses and marks, until
 * rfc2544_clear_service_ways. The ports are those of rfc2544_set_peer. */
int  rfc2544_set_service_way(rfc2544_ctx_t *ctx, uint32_t service_id, const uint8_t *remote_mac,
                             const uint8_t *local_ip, const uint8_t *remote_ip, uint16_t vlan_id,
                             uint8_t vlan_priority, int dscp);
void rfc2544_clear_service_ways(rfc2544_ctx_t *ctx);
/* What came back of the marks of a service with its own way; -ENOENT for any other. */
int rfc2544_get_service_marks(const rfc2544_ctx_t *ctx, uint32_t service_id, marks_seen_t *tags,
                              dscp_seen_t *dscp);
/* The service's own way, or that of every test. */
frame_way_t *way_of_service(rfc2544_ctx_t *ctx, uint32_t service_id);
/* A received frame without its one or two VLAN tags, however the platform handed it over. */
const uint8_t *without_tags(const packet_t *pkt, uint32_t *len, vlan_tags_t *tags);
bool           came_this_way(const rfc2544_ctx_t *ctx, const frame_way_t *way, const uint8_t *frame,
                             uint32_t len);
/* Both together: NULL for a frame that did not come between the two addresses. */
const uint8_t *untagged_frame(const rfc2544_ctx_t *ctx, const packet_t *pkt, uint32_t *len,
                              vlan_tags_t *tags);
/* Puts this DSCP value on every frame of the tests to come; a negative one is no choice,
 * and the frames carry 0. */
int  rfc2544_set_dscp(rfc2544_ctx_t *ctx, int dscp);
void rfc2544_get_dscp_seen(const rfc2544_ctx_t *ctx, dscp_seen_t *seen);
/* Compares the marks of a frame that a test counts with those that were sent. The frame
 * is what untagged_frame gave, with these tags. */
void note_marks(frame_way_t *way, const uint8_t *frame, vlan_tags_t came_back);
void rfc2544_get_ports(const rfc2544_ctx_t *ctx, uint16_t *source_port, uint16_t *remote_port);

/* Logging function (implemented in core.c) */
void rfc2544_log(log_level_t level, const char *fmt, ...);

/* ============================================================================
 * Latency recording (implemented in latency.c)
 *
 * Every frame of a trial is recorded in constant time and constant memory, so
 * a trial of any length is judged on all of its frames (D-STEM-138). Minimum,
 * maximum and mean are exact. Percentiles and the mean deviation come from a log-linear
 * histogram whose buckets are at most 1/LATENCY_SUB_BUCKETS of the latencies
 * they hold. Both round up, never down.
 * ============================================================================ */

#define LATENCY_SUB_BUCKET_BITS      7
#define LATENCY_SUB_BUCKETS          (1U << LATENCY_SUB_BUCKET_BITS)
#define LATENCY_BUCKETS              ((64 - LATENCY_SUB_BUCKET_BITS + 1) * LATENCY_SUB_BUCKETS)
#define LATENCY_PERCENTILE_ERROR_PCT (100.0 / LATENCY_SUB_BUCKETS)

typedef struct {
    uint64_t count;
    uint64_t sum_ns; /* Overflows at 2^64 ns: 18 billion frames of a second each */
} latency_bucket_t;

typedef struct {
    uint64_t         count;
    uint64_t         untimed;
    uint64_t         min_ns;
    uint64_t         max_ns;
    latency_bucket_t buckets[LATENCY_BUCKETS];
} latency_recorder_t;

/* NULL when out of memory; release with free(). */
latency_recorder_t *latency_recorder_create(void);
void                latency_recorder_reset(latency_recorder_t *rec);
void                latency_recorder_stats(const latency_recorder_t *rec, latency_stats_t *stats);

static inline uint32_t latency_bucket(uint64_t latency_ns)
{
    if (latency_ns < LATENCY_SUB_BUCKETS) {
        return (uint32_t)latency_ns;
    }
    /* The latency's top LATENCY_SUB_BUCKET_BITS + 1 bits pick the bucket. */
    const uint32_t shift = 63U - (uint32_t)__builtin_clzll(latency_ns) - LATENCY_SUB_BUCKET_BITS;
    return shift * LATENCY_SUB_BUCKETS + (uint32_t)(latency_ns >> shift);
}

/* Record one frame that came back. Runs for every frame of a trial at line
 * rate, so it allocates nothing and takes no lock. */
static inline void latency_record(latency_recorder_t *rec, uint64_t tx_ns, uint64_t rx_ns)
{
    if (rx_ns < tx_ns) {
        rec->untimed++;
        return;
    }
    const uint64_t latency_ns = rx_ns - tx_ns;
    rec->count++;
    if (latency_ns < rec->min_ns) {
        rec->min_ns = latency_ns;
    }
    if (latency_ns > rec->max_ns) {
        rec->max_ns = latency_ns;
    }
    latency_bucket_t *bucket = &rec->buckets[latency_bucket(latency_ns)];
    bucket->count++;
    bucket->sum_ns += latency_ns;
}

/* ============================================================================
 * Trial Execution (shared by all test implementations)
 * ============================================================================ */

/* What this computer can have added to a delay: by frames that stood at its card, and by
 * reading replies late. */
typedef struct {
    double stall_ms; /* The longest time that nothing was read */
    double most_ms;  /* To any one reply */
    double mean_ms;  /* To the mean of them all */
    double least_ms; /* To the fastest one */
} host_delay_t;

/* Trial result structure */
typedef struct {
    uint64_t packets_sent;
    uint64_t packets_recv;
    uint64_t duplicates; /* Copies of frames in packets_recv */
    uint64_t bytes_sent;
    double   loss_pct;
    double   elapsed_sec;
    double   achieved_pps;
    double   achieved_mbps;
    double   offered_rate_pct; /* Of the line; a little under what was asked for on a
                                  full line whose card does not say what it has sent */
    latency_stats_t latency;
    /* What this computer may have added to the figures itself (host_explains). */
    uint64_t     host_frames;     /* Sent ahead of the rate, or dropped by its own socket */
    uint64_t     socket_drops;    /* Those of them that its socket counted, or not known */
    uint64_t     frames_not_sent; /* Due, and neither sent nor lost */
    host_delay_t host_delay;
} trial_result_t;

/* What a platform's take_kernel_drops returns when it cannot read the count */
#define KERNEL_DROPS_UNKNOWN UINT64_MAX

static inline uint64_t kernel_drops_or_none(uint64_t drops)
{
    return drops == KERNEL_DROPS_UNKNOWN ? 0 : drops;
}

/**
 * Run a single trial at the specified rate
 * This is the core packet I/O function used by all tests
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
              uint32_t warmup_sec, trial_result_t *result);

/**
 * Run a trial with custom signature (for Y.1564, the UDP probe, etc.)
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param rate_pct Target rate as percentage of line rate
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param signature 7-byte packet signature (e.g., "Y.1564 ", "Y.1731 ")
 * @param stream_id Stream/service ID for multi-service tests
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial_custom(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                     uint32_t duration_sec, uint32_t warmup_sec, const char *signature,
                     uint32_t stream_id, trial_result_t *result);

/**
 * Send exactly count frames, one every interval_ms, and collect the replies
 * (the UDP probe).
 *
 * @param ctx Test context
 * @param frame_size Frame size in bytes
 * @param count Frames to send
 * @param interval_ms Time between frames, in milliseconds
 * @param signature 7-byte packet signature
 * @param stream_id Stream identifier
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_probe_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, uint32_t count, uint32_t interval_ms,
                    const char *signature, uint32_t stream_id, trial_result_t *result);

/* The position in a mix's schedule (imix.c). Each call to imix_schedule_next
 * returns the index of the entry the next frame takes. */
typedef struct {
    const imix_config_t *mix;
    int64_t              current[IMIX_MAX_ENTRIES];
    int64_t              total_weight;
} imix_schedule_t;

void     imix_schedule_init(imix_schedule_t *sched, const imix_config_t *mix);
uint32_t imix_schedule_next(imix_schedule_t *sched);
/* Put sched back to `before` advanced by the `sent` frames that went out. */
void imix_schedule_unsend(imix_schedule_t *sched, const imix_schedule_t *before, uint32_t sent);

/* The frames of a run that have come back, so that each is counted once. */
#define FRAMES_SEEN_WINDOW (1U << 20)
typedef struct frames_seen frames_seen_t;

frames_seen_t *frames_seen_create(void); /* free() releases it */

/* Whether frame number `seq` has come back for the first time. */
bool frames_seen_first(frames_seen_t *seen, uint32_t seq);

/* How far out of order a frame may come back before it counts as lost. */
#define OUTAGE_REORDER 1024U

/* The shortest silence taken for a reset. Shorter ones are reported, not named. */
#define OUTAGE_MIN_NS (100ULL * 1000000ULL)

/* When a stream of consecutively numbered frames lost some, by send time. */
typedef struct {
    uint64_t tx_ns[OUTAGE_REORDER]; /* Send times of frames not yet settled; 0 for missing */
    uint64_t base;                  /* The first number not settled */
    uint64_t top;                   /* One past the highest number seen */
    uint64_t missing;               /* Lost since the last frame that came back */
    uint64_t last_tx_ns;            /* Send time of that frame */
    bool     settled_any;
    uint64_t frames_lost;
    uint64_t first_lost;      /* If any was: the number of the first */
    uint64_t unreturned;      /* Sent after the last frame to come back */
    uint64_t last_lost_tx_ns; /* Send time of the last frame lost before one came back */
    uint64_t longest_ns;      /* Longest time between frames with others lost between them */
    uint64_t longest_end_ns;
} outage_t;

void outage_init(outage_t *o);
/* Returns false for a frame that has come back before, or too late to tell. */
bool outage_received(outage_t *o, uint32_t seq, uint64_t tx_ns);
void outage_finish(outage_t *o, uint64_t frames_sent);

/* One unbroken stream, whose rate may change once without a pause. */
typedef struct {
    double   first_rate_pct;
    uint32_t first_sec;
    double   second_rate_pct; /* Unused when second_sec is 0 */
    uint32_t second_sec;
    bool     stop_after_gap;  /* End once an outage of OUTAGE_MIN_NS is over */
} stream_plan_t;

typedef struct {
    uint64_t frames_sent;
    uint64_t frames_returned;
    uint64_t changed_ns;          /* When the second rate began */
    uint64_t longest_send_gap_ns; /* Between sends, since then if it changed */
    uint64_t host_drops;        /* Lost in the test master's own socket, since then if it changed */
    double   card_wait_ns;      /* The longest that frames stood at the card at the last rate */
    uint64_t gave_up_ns;        /* When this computer first left frames out after the change */
    double   first_offered_pct; /* Of the line, before the rate changed; 0 if it did not */
    bool     first_rate_short;  /* The test master could not offer the first rate */
    outage_t outage;
} stream_outcome_t;

int run_outage_stream(rfc2544_ctx_t *ctx, uint32_t frame_size, const stream_plan_t *plan,
                      stream_outcome_t *outcome);

typedef struct {
    uint64_t frames_sent;
    uint64_t frames_returned;
    uint64_t host_drops;
    uint64_t first_lost;     /* If any was: how many came back before it */
    double   line_share_pct; /* How near line rate the burst went out */
    uint64_t proven;         /* If it came back whole: so many would have without any pause */
    uint64_t forgiving;      /* The same if the clocks explain all the idle time they can */
} burst_outcome_t;

/* What a burst that came back whole is worth less, in frames. */
typedef struct {
    double of_pause;  /* For each frame that a pause left out */
    double of_clocks; /* Added for each that the line could carry; below 0 to take off */
    double forgiven;  /* Added in its place to tell pauses from the clocks */
} burst_cost_t;

int run_burst(rfc2544_ctx_t *ctx, uint32_t frame_size, uint64_t frames, burst_cost_t cost,
              burst_outcome_t *outcome);

/*
 * A service's CIR is an information rate: the bits of its frames, from the first
 * MAC address bit to the last FCS bit (Y.1564 clause 3.2, MEF 48.1). The line
 * also carries a preamble and gap with each frame (D-STEM-150).
 */

/* A CIR of exactly what the line carries is not refused for its last digit. */
#define LOAD_EPSILON_PCT 1e-6

/* The load, in percent of line rate, that offers rate_mbps of information. Above
 * 100 the line cannot carry it. */
double information_rate_load_pct(uint64_t line_rate_bps, double mean_frame_size, double rate_mbps);

/* A service test that sent less than this share short of its rate tested it;
 * one that fell further short did not. */
#define SERVICE_RATE_TOLERANCE 0.01

/* The rate Y.1564's traffic policing test offers. */
double y1564_policing_rate_mbps(double cir_mbps, double eir_mbps);

bool information_rate_short(uint64_t frames_sent, double mean_frame_size, double rate_mbps,
                            double elapsed_sec);

/**
 * Run a single trial of a mixed-size stream; run_trial is the one-entry case
 *
 * @param ctx Test context
 * @param mix Mix the stream follows
 * @param rate_pct Target rate as percentage of line rate
 * @param duration_sec Trial duration in seconds
 * @param warmup_sec Warmup period in seconds
 * @param result Output trial result
 * @return 0 on success, negative on error
 */
int run_trial_mix(rfc2544_ctx_t *ctx, const imix_config_t *mix, double rate_pct,
                  uint32_t duration_sec, uint32_t warmup_sec, trial_result_t *result);

/* Calculate max PPS for given line rate and frame size */
uint64_t calc_max_pps(uint64_t line_rate_bps, uint32_t frame_size);

/* Report progress to callback */
void report_progress(rfc2544_ctx_t *ctx, const char *message, double pct);

/**
 * Platform the dataplane prefers on this build, ignoring config.force_packet.
 *
 * @return AF_XDP where the build saw <linux/if_xdp.h>, AF_PACKET on any other
 *         Linux build, NULL where no platform is supported
 */
const platform_ops_t *rfc2544_preferred_platform(void);

/**
 * Platform to try after `tried` failed to initialize on this host.
 *
 * HAVE_AF_XDP only records that <linux/if_xdp.h> was present at build time, so
 * AF_XDP is selected on hosts that cannot create a UMEM. AF_XDP degrades to
 * AF_PACKET, as the reflector already does; AF_PACKET is the last resort and
 * has no fallback.
 *
 * @param tried Platform whose init() failed
 * @return Platform to try next, or NULL when there is none
 */
const platform_ops_t *rfc2544_fallback_platform(const platform_ops_t *tried);

/**
 * Create the context's platform and workers unless it already has them.
 *
 * Every test entry point that sends frames calls this first; the preferred
 * platform is tried, then its fallback.
 *
 * @param ctx Test context
 * @return 0 on success, negative errno when no platform could be initialized
 */
int rfc2544_prepare_platform(rfc2544_ctx_t *ctx);

/* The packet path the last rfc2544_prepare_platform reached (ADR-0014 §4). */
void rfc2544_get_packet_path(const rfc2544_ctx_t *ctx, stem_packet_path_t *path);

/*
 * A figure this computer spoiled does not count against the path. Whether a
 * figure would be within its limit without what the computer may have added by
 * itself: for loss, frames it sent ahead of the rate to catch up, which a queue
 * or a policer may drop, and frames its own socket dropped; for delay, the time
 * replies waited to be read (host_delay_t). Beyond that the miss is the path's,
 * however busy the computer was.
 */
static inline bool host_explains(double measured, double limit, double host)
{
    return measured - host <= limit;
}

/* The same for a delay. A path whose fastest reply misses the limit misses it. */
static inline bool host_explains_delay(double measured_ms, double fastest_ms, double limit_ms,
                                       double host_ms, const host_delay_t *host)
{
    return measured_ms <= limit_ms || (host_explains(fastest_ms, limit_ms, host->least_ms) &&
                                       host_explains(measured_ms, limit_ms, host_ms));
}

/* The share of a trial's frames whose loss may be this computer's, in percent. */
static inline double host_loss_pct(uint64_t host_frames, uint64_t sent)
{
    return sent > 0 ? 100.0 * (double)host_frames / (double)sent : 0.0;
}

/* A search lowers its rate when a trial loses too much, so a trial that this
 * computer spoiled would cost the device its rate. It is run again: this often at
 * one rate, and this often in one search. */
#define SPOILED_REPEATS_PER_RATE   3
#define SPOILED_REPEATS_PER_SEARCH 10

/* Whether a trial lost more than its limit, but no more than this computer could
 * have lost by itself. With nothing back at all, that is not the likely reason. */
static inline bool trial_spoiled(const trial_result_t *trial, double limit_pct)
{
    return trial->loss_pct > limit_pct && trial->packets_recv > 0 &&
           host_explains(trial->loss_pct, limit_pct,
                         host_loss_pct(trial->host_frames, trial->packets_sent));
}

/* Whether this computer left out more of a trial than two clocks can differ by. */
static inline bool trial_short(const trial_result_t *trial)
{
    return (double)trial->frames_not_sent >
           RFC2544_CLOCK_TOLERANCE * (double)(trial->packets_sent + trial->frames_not_sent);
}

/* Whether to run a loss-free trial once more because this computer paused in it. One that
 * it cannot send at all would only fall as short again. */
static inline bool trial_paused(const trial_result_t *trial, double acceptable_loss_pct)
{
    return trial->loss_pct <= acceptable_loss_pct && trial_short(trial) &&
           (double)trial->frames_not_sent <=
               RFC2544_GENERATOR_TOLERANCE * (double)(trial->packets_sent + trial->frames_not_sent);
}

/* The times between polls for replies. A frame may wait between its stamp and its
 * sending, and its reply for a poll, so these bound what this computer can have added
 * to a delay. */
typedef struct {
    uint64_t last_ns;   /* The poll before; 0 to begin again */
    uint64_t longest_ns;
    uint64_t second_ns; /* The longest but one */
    uint64_t shortest_ns;
    uint64_t total_ns;
    double   squared_ns2;
    /* Between stamp and sending. One stamp can cover a burst, so its share of the
     * frames is not its share of the time. */
    uint64_t frames_sent;
    double   sending_ns; /* Summed over the frames */
    uint64_t shortest_sending_ns;
} poll_gaps_t;

/* Note a burst that was stamped at `stamp_ns` and had left by `now_ns`. */
static inline void note_sent(uint64_t stamp_ns, uint64_t now_ns, uint32_t frames, poll_gaps_t *gaps)
{
    const uint64_t took = now_ns - stamp_ns;
    if (gaps->last_ns == 0) {
        gaps->last_ns = stamp_ns; /* The first gap holds the first sending too */
    }
    if (gaps->frames_sent == 0 || took < gaps->shortest_sending_ns) {
        gaps->shortest_sending_ns = took;
    }
    gaps->frames_sent += frames;
    gaps->sending_ns += (double)took * frames;
}

static inline void note_poll(uint64_t now_ns, poll_gaps_t *gaps)
{
    if (gaps->last_ns != 0) {
        const uint64_t gap = now_ns - gaps->last_ns;
        if (gap > gaps->longest_ns) {
            gaps->second_ns  = gaps->longest_ns;
            gaps->longest_ns = gap;
        } else if (gap > gaps->second_ns) {
            gaps->second_ns = gap;
        }
        gaps->shortest_ns =
            gaps->total_ns == 0 || gap < gaps->shortest_ns ? gap : gaps->shortest_ns;
        gaps->total_ns += gap;
        gaps->squared_ns2 += (double)gap * (double)gap;
    }
    gaps->last_ns = now_ns;
}

/* How long frames stood at the card, in each stretch of time as short as the shortest wait
 * in it: a card tells late what it has sent, so a single look can show too much. */
typedef struct {
    double most_ns;
    double mean_ns;
    double least_ns;
} standing_wait_t;

static inline host_delay_t host_delay(const poll_gaps_t *gaps, const standing_wait_t *card)
{
    const double sending_ns =
        gaps->frames_sent > 0 ? gaps->sending_ns / (double)gaps->frames_sent : 0.0;
    const double reading_ns = gaps->total_ns > 0 ? gaps->squared_ns2 / (double)gaps->total_ns : 0.0;
    /* The share of the replies that arrive in a gap is its share of the time, and
     * each of them waits no longer than the gap. One can wait twice: before its frame
     * left and before it was read. */
    return (host_delay_t){
        .stall_ms = (double)gaps->longest_ns / 1e6,
        .most_ms  = ((double)(gaps->longest_ns + gaps->second_ns) + card->most_ns) / 1e6,
        .mean_ms  = (sending_ns + reading_ns + card->mean_ns) / 1e6,
        .least_ms =
            ((double)(gaps->shortest_sending_ns + gaps->shortest_ns) + card->least_ns) / 1e6,
    };
}

/* The next send slots of a paced stream, and the frames for them */
struct pacing_ctx;
uint32_t     claim_burst(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, struct pacing_ctx *pacer,
                         uint64_t *tx_ns);
host_delay_t stream_host_delay(const poll_gaps_t *gaps, const struct pacing_ctx *pacer);
int          send_burst(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, struct pacing_ctx *pacer,
                        packet_t *pkts, uint32_t count);
/* What the platform has received; release_frames gives the buffers back. */
int  receive_frames(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *pkts, int most);
void release_frames(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx, packet_t *pkts, int count);
/* The frames this end's own socket dropped since the last call, or KERNEL_DROPS_UNKNOWN. */
uint64_t take_kernel_drops(const rfc2544_ctx_t *ctx, worker_ctx_t *wctx);

/* Puts `instead`, which is no socket, in the place of the AF_PACKET socket's descriptor, so that
 * every further send fails. The number is never free meanwhile, so no other file can get it. */
int packet_cut_off(const worker_ctx_t *wctx, int instead);

#endif /* RFC2544_INTERNAL_H */
