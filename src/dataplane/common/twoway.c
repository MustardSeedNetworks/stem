/*
 * twoway.c - one end of a test that loads both directions at once (stem_twoway.h)
 */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "stem_broadcast.h"
#include "stem_twoway.h"

#define NS_PER_SEC 1000000000ULL
#define NS_PER_MS  1000000ULL

/* How long an end listens after its last frame for those still on their way, as RFC 2544,
 * section 23, does. A frame that comes later is lost. */
#define TWOWAY_LATE_NS (2 * NS_PER_SEC)
/* If frames still arrive then, a long queue is emptying, and the session's messages and the next
 * trial would have to wait behind it. So the trial lasts until none has come for TWOWAY_EMPTY_NS,
 * but no longer than TWOWAY_LATE_MOST_NS (twoWayLate in internal/refsession/twoway.go). */
#define TWOWAY_EMPTY_NS     (NS_PER_SEC / 2)
#define TWOWAY_LATE_MOST_NS (6 * NS_PER_SEC)

#define RX_BATCH 64

/* Where an untagged IPv4 frame without options has its addresses, ports and payload */
#define MAC_LEN               6
#define SOURCE_MAC_OFFSET     6
#define IP_SOURCE_OFFSET      26
#define IP_DESTINATION_OFFSET 30
#define UDP_SOURCE_OFFSET     34
#define UDP_DEST_OFFSET       36
#define PAYLOAD_OFFSET        42

typedef struct custom_payload custom_payload_t; /* packet.c */
typedef struct pacing_ctx     pacing_ctx_t;     /* pacing.c */

custom_payload_t *custom_create_packet_template(uint8_t *buffer, uint32_t frame_size,
                                                const uint8_t *src_mac, const uint8_t *dst_mac,
                                                uint32_t src_ip, uint32_t dst_ip, uint16_t src_port,
                                                uint16_t dst_port, uint32_t stream_id,
                                                const char *signature, uint8_t dscp,
                                                vlan_tag_t tag);
void     custom_stamp_packet(custom_payload_t *payload, uint32_t seq_num, uint64_t timestamp_ns);
bool     custom_is_valid_response(const uint8_t *data, uint32_t len, const char *signature);
uint32_t custom_get_seq_num(const uint8_t *data, uint32_t len, const char *signature);
uint64_t custom_get_tx_timestamp(const uint8_t *data, uint32_t len, const char *signature);

pacing_ctx_t *pacing_create(uint64_t line_rate_bps, double frame_size, double rate_pct);
bool          pacing_due(const pacing_ctx_t *ctx);
double        pacing_rate_pct(const pacing_ctx_t *ctx);
uint64_t      pacing_frames_given_up(const pacing_ctx_t *ctx);
uint64_t      pacing_host_frames(const pacing_ctx_t *ctx);
void          pacing_reset(pacing_ctx_t *ctx);
void          pacing_destroy(pacing_ctx_t *ctx);

/* The part of its trial in which a frame was sent */
typedef enum {
    PHASE_WARMUP,
    PHASE_MEASURED,
    PHASE_AFTER,
    /* Of this end only; no frame carries them */
    PHASE_DONE,
    PHASE_EMPTYING, /* What comes now is too late to count */
} phase_t;

/* What the mark of a frame vouches for */
typedef struct {
    uint32_t seq;
    uint32_t trial;
    phase_t  phase;
    bool     hears; /* The far end has had a frame of the test master's within HEARS_WITHIN_NS */
    uint32_t sent;  /* When it was sent, in units of STAMP_NS since the measured part began */
} frame_id_t;

/* Well below the second after which a test master that is not heard says so in a message. */
#define HEARS_WITHIN_NS (NS_PER_SEC / 2)
#define HEARS_BIT       0x80U /* Beside the phase */
#define TRIAL_SHIFT     8
#define SENT_SHIFT      40
#define STAMP_NS        100000ULL /* 24 bits of them are 28 minutes */

/* The delays of the measured frames, by when in the measured part each was sent. They have the
 * unknown difference between the two ends' clocks in them, so only their course says anything. */
typedef struct {
    uint64_t frames[TWOWAY_DELAY_PARTS];
    int64_t  sum_ns[TWOWAY_DELAY_PARTS]; /* Above the first frame's */
    int64_t  first_ns;
    bool     any;
} delays_t;

typedef struct {
    uint32_t      packet_size;
    uint8_t      *frame;
    uint8_t      *slots;
    size_t        payload_offset;
    pacing_ctx_t *pacer;
    uint64_t      heard_ns;    /* When the other end's latest frame was read, or the trial began */
    uint64_t      measured_ns; /* When the measured part began, by steady_ns */
    packet_t      pkts[TX_BURST_MAX];
} twoway_tx_t;

static uint64_t now_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * NS_PER_SEC + (uint64_t)ts.tv_nsec;
}

/* For what is compared with the other end's clock: the time service does not bend this one. */
static uint64_t steady_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC_RAW, &ts);
    return (uint64_t)ts.tv_sec * NS_PER_SEC + (uint64_t)ts.tv_nsec;
}

static stem_word_t mark_of(const rfc2544_ctx_t *ctx, twoway_direction_t direction,
                           const uint8_t *payload)
{
    const stem_broadcast_tags_t tags =
        stem_broadcast_tags(&ctx->broadcast_key, payload + BROADCAST_STAMP_OFFSET);
    return direction == TWOWAY_UP ? tags.frame : tags.answer;
}

/* The trial and the phase share the place of the time that other tests send. */
static void put_id(const rfc2544_ctx_t *ctx, twoway_direction_t direction, const frame_id_t *id,
                   uint8_t *payload)
{
    custom_stamp_packet((custom_payload_t *)payload, id->seq,
                        (uint64_t)id->sent << SENT_SHIFT | (uint64_t)id->trial << TRIAL_SHIFT |
                            (uint64_t)id->phase | (id->hears ? HEARS_BIT : 0));
    stem_put_tag(payload + BROADCAST_TAG_OFFSET, mark_of(ctx, direction, payload));
}

static uint16_t port_at(const uint8_t *bytes)
{
    return (uint16_t)(bytes[0] << 8 | bytes[1]);
}

/* Whether a frame came from the peer's address to this end's, for this test. */
static bool from_peer(const rfc2544_ctx_t *ctx, const uint8_t *frame, uint32_t len)
{
    return custom_is_valid_response(frame, len, TWOWAY_SIGNATURE) &&
           memcmp(frame + IP_SOURCE_OFFSET, &ctx->way.remote_ip, sizeof(uint32_t)) == 0 &&
           memcmp(frame + IP_DESTINATION_OFFSET, &ctx->way.local_ip, sizeof(uint32_t)) == 0 &&
           port_at(frame + UDP_DEST_OFFSET) == ctx->source_port;
}

/* Whether the holder of the session's key sent this frame in this direction. */
static bool read_id(const rfc2544_ctx_t *ctx, twoway_direction_t direction, const uint8_t *frame,
                    uint32_t len, frame_id_t *id)
{
    const uint8_t *payload = frame + PAYLOAD_OFFSET;
    if (!stem_has_tag(payload + BROADCAST_TAG_OFFSET, mark_of(ctx, direction, payload))) {
        return false;
    }
    const uint64_t rest = custom_get_tx_timestamp(frame, len, TWOWAY_SIGNATURE);
    *id                 = (frame_id_t){
                        .seq   = custom_get_seq_num(frame, len, TWOWAY_SIGNATURE),
                        .trial = (uint32_t)(rest >> TRIAL_SHIFT),
                        .phase = (phase_t)(rest & (HEARS_BIT - 1)),
                        .hears = (rest & HEARS_BIT) != 0,
                        .sent  = (uint32_t)(rest >> SENT_SHIFT),
    };
    return true;
}

/* The mark does not cover the way a frame came: a device on it may change that. So this end
 * sends only to one interface, never to a group, on a VLAN and a port that exist. */
static bool can_go_back(const uint8_t *frame, vlan_tag_t tag)
{
    static const uint8_t nobody[MAC_LEN];
    const uint8_t       *mac = frame + SOURCE_MAC_OFFSET;
    return (mac[0] & 1) == 0 && memcmp(mac, nobody, MAC_LEN) != 0 &&
           (tag & VLAN_ID_MASK) <= VLAN_ID_MAX && port_at(frame + UDP_SOURCE_OFFSET) != 0;
}

static void learn_way(rfc2544_ctx_t *ctx, const uint8_t *frame, vlan_tag_t tag)
{
    memcpy(ctx->way.remote_mac, frame + SOURCE_MAC_OFFSET, MAC_LEN);
    ctx->way.vlan_tag = tag;
    ctx->remote_port  = port_at(frame + UDP_SOURCE_OFFSET);
}

/* 1 if the way was learned from this frame, 0 if it starts nothing, or an error. A frame of an
 * earlier trial starts nothing, and neither does one of a later phase: the master would measure
 * without this end's load on the path. */
static int learn_from(rfc2544_ctx_t *ctx, uint32_t number, const packet_t *pkt)
{
    uint32_t       len;
    vlan_tags_t    tags;
    frame_id_t     id;
    const uint8_t *frame = without_tags(pkt, &len, &tags);
    if (!from_peer(ctx, frame, len) || !read_id(ctx, TWOWAY_UP, frame, len, &id) ||
        id.trial != number || id.phase != PHASE_WARMUP || !can_go_back(frame, tags.outer)) {
        return 0;
    }
    if (tags.inner != 0) {
        return -EPROTONOSUPPORT; /* This end's frames carry one tag at most */
    }
    learn_way(ctx, frame, tags.outer);
    return 1;
}

int twoway_open_far_end(rfc2544_ctx_t *ctx, const twoway_far_end_t *far_end)
{
    if (!ctx || !far_end || far_end->port == 0 || far_end->line_rate_bps == 0 || ctx->platform) {
        return -EINVAL;
    }
    memcpy(&ctx->way.local_ip, far_end->local_ip, sizeof(ctx->way.local_ip));
    memcpy(&ctx->way.remote_ip, far_end->master_ip, sizeof(ctx->way.remote_ip));
    ctx->broadcast_key       = stem_broadcast_key(far_end->key);
    ctx->source_port         = far_end->port;
    ctx->line_rate           = far_end->line_rate_bps;
    ctx->config.force_packet = true;
    snprintf(ctx->config.interface, sizeof(ctx->config.interface), "%s", ctx->interface);
    const int ret = rfc2544_prepare_platform(ctx);
    if (ret == 0) {
        rfc2544_watch_link(ctx);
    }
    return ret;
}

int twoway_await_master(rfc2544_ctx_t *ctx, uint32_t number, uint32_t timeout_ms)
{
    if (!ctx || ctx->num_workers == 0) {
        return -EINVAL;
    }
    worker_ctx_t  *wctx     = &ctx->workers[0];
    const uint64_t deadline = now_ns() + timeout_ms * NS_PER_MS;
    while (now_ns() < deadline) {
        if (ctx->cancel_requested) {
            return -ECANCELED;
        }
        packet_t  pkts[RX_BATCH];
        const int count = receive_frames(ctx, wctx, pkts, RX_BATCH);
        int       found = 0;
        for (int i = 0; i < count && found == 0; i++) {
            found = learn_from(ctx, number, &pkts[i]);
        }
        release_frames(ctx, wctx, pkts, count);
        if (found != 0) {
            return found > 0 ? 0 : found;
        }
    }
    return -ETIMEDOUT;
}

static void tx_close(twoway_tx_t *tx)
{
    pacing_destroy(tx->pacer);
    free(tx->slots);
    free(tx->frame);
}

static int tx_open(const rfc2544_ctx_t *ctx, const twoway_trial_t *trial, twoway_tx_t *tx)
{
    memset(tx, 0, sizeof(*tx));
    tx->packet_size = trial->frame_size - RFC2544_FCS_SIZE;
    tx->frame       = malloc(tx->packet_size);
    tx->slots       = malloc((size_t)TX_BURST_MAX * tx->packet_size);
    tx->pacer       = pacing_create(ctx->line_rate, trial->frame_size, trial->rate_pct);
    if (!tx->frame || !tx->slots || !tx->pacer) {
        tx_close(tx);
        return -ENOMEM;
    }
    const custom_payload_t *payload = custom_create_packet_template(
        tx->frame, tx->packet_size, ctx->local_mac, ctx->way.remote_mac, ctx->way.local_ip,
        ctx->way.remote_ip, ctx->source_port, ctx->remote_port, 0, TWOWAY_SIGNATURE, ctx->way.dscp,
        ctx->way.vlan_tag);
    if (!payload) {
        tx_close(tx);
        return -EINVAL;
    }
    tx->payload_offset = (size_t)((const uint8_t *)payload - tx->frame);
    return 0;
}

/* Sends the frames that are due, numbered from id->seq; returns how many went out. */
static uint32_t send_due(rfc2544_ctx_t *ctx, const twoway_trial_t *trial, twoway_tx_t *tx,
                         frame_id_t id)
{
    worker_ctx_t  *wctx = &ctx->workers[0];
    uint64_t       tx_ns;
    const uint32_t burst = claim_burst(ctx, wctx, tx->pacer, &tx_ns);
    id.hears             = trial->sends == TWOWAY_DOWN && now_ns() - tx->heard_ns < HEARS_WITHIN_NS;
    for (uint32_t i = 0; i < burst; i++, id.seq++) {
        uint8_t *slot = tx->slots + (size_t)i * tx->packet_size;
        memcpy(slot, tx->frame, tx->packet_size);
        if (id.phase == PHASE_MEASURED) {
            id.sent = (uint32_t)((steady_ns() - tx->measured_ns) / STAMP_NS);
        }
        put_id(ctx, trial->sends, &id, slot + tx->payload_offset);
        tx->pkts[i] =
            (packet_t){.data = slot, .len = tx->packet_size, .timestamp = tx_ns, .seq_num = id.seq};
    }
    const int sent = send_burst(ctx, wctx, tx->pacer, tx->pkts, burst);
    if (sent <= 0) {
        return 0;
    }
    atomic_fetch_add_explicit(&ctx->twoway_bytes_sent, (uint64_t)sent * trial->frame_size,
                              memory_order_relaxed);
    return (uint32_t)sent;
}

static void note_delay(const twoway_trial_t *trial, uint32_t sent, uint64_t read_ns,
                       delays_t *delays)
{
    const uint64_t sent_ns     = sent * STAMP_NS;
    const uint64_t measured_ns = trial->measured_sec * NS_PER_SEC;
    const int64_t  delay_ns    = (int64_t)(read_ns - sent_ns);
    if (sent_ns >= measured_ns) {
        return; /* A moment too late */
    }
    const uint64_t part = sent_ns * TWOWAY_DELAY_PARTS / measured_ns;
    if (!delays->any) {
        delays->any      = true;
        delays->first_ns = delay_ns;
    }
    delays->frames[part]++;
    delays->sum_ns[part] += delay_ns - delays->first_ns;
}

/* Reads what has arrived; `phase` is the one this end is in. */
static void receive(rfc2544_ctx_t *ctx, const twoway_trial_t *trial, phase_t phase, twoway_tx_t *tx,
                    frames_seen_t *seen, delays_t *delays, twoway_outcome_t *out)
{
    const twoway_direction_t other = trial->sends == TWOWAY_UP ? TWOWAY_DOWN : TWOWAY_UP;
    worker_ctx_t            *wctx  = &ctx->workers[0];
    packet_t                 pkts[RX_BATCH];
    const int                count = receive_frames(ctx, wctx, pkts, RX_BATCH);
    const uint64_t           read  = steady_ns();
    uint32_t                 heard = 0;
    uint32_t                 hears = 0;
    for (int i = 0; i < count; i++) {
        uint32_t       len;
        vlan_tags_t    tags;
        const uint8_t *frame = without_tags(&pkts[i], &len, &tags);
        if (!from_peer(ctx, frame, len)) {
            continue;
        }
        frame_id_t id;
        if (!read_id(ctx, other, frame, len, &id)) {
            out->foreign++;
            continue;
        }
        if (id.trial != trial->number) {
            continue;
        }
        heard++;
        /* Once this end has stopped, a frame that was long on its way says nothing of now. */
        hears += id.hears && phase < PHASE_DONE;
        if (!out->heard) {
            out->heard      = true;
            out->overlapped = phase == PHASE_WARMUP;
        }
        if (id.phase != PHASE_MEASURED || phase == PHASE_EMPTYING) {
            continue;
        }
        if (!frames_seen_first(seen, id.seq)) {
            out->duplicates++;
            continue;
        }
        out->frames_received++;
        note_delay(trial, id.sent, read, delays);
        note_marks(&ctx->way, frame, tags);
    }
    release_frames(ctx, wctx, pkts, count);
    if (heard > 0) {
        tx->heard_ns = now_ns();
        atomic_fetch_add_explicit(&ctx->twoway_frames_heard, heard, memory_order_relaxed);
        atomic_fetch_add_explicit(&ctx->twoway_frames_answering, hears, memory_order_relaxed);
    }
}

static void note_measured_part(const twoway_tx_t *tx, uint64_t took_ns, twoway_outcome_t *out)
{
    out->frames_not_sent  = pacing_frames_given_up(tx->pacer);
    out->host_frames      = pacing_host_frames(tx->pacer);
    out->offered_rate_pct = pacing_rate_pct(tx->pacer);
    out->sent_sec         = (double)took_ns / (double)NS_PER_SEC;
}

static void send_and_receive(rfc2544_ctx_t *ctx, const twoway_trial_t *trial, twoway_tx_t *tx,
                             frames_seen_t *seen, twoway_outcome_t *out)
{
    delays_t       delays               = {0};
    const uint64_t lasts_ns[PHASE_DONE] = {
        [PHASE_WARMUP]   = trial->warmup_sec * NS_PER_SEC,
        [PHASE_MEASURED] = trial->measured_sec * NS_PER_SEC,
        [PHASE_AFTER]    = trial->warmup_sec * NS_PER_SEC,
    };
    for (phase_t phase = PHASE_WARMUP; phase < PHASE_DONE; phase++) {
        frame_id_t id = {.trial = trial->number, .phase = phase};
        pacing_reset(tx->pacer);
        tx->measured_ns      = steady_ns(); /* Of no use in the other parts */
        const uint64_t began = now_ns();
        uint64_t       now   = began;
        uint64_t       sent  = 0;
        while (now - began < lasts_ns[phase] && !ctx->cancel_requested) {
            const bool     may = phase == PHASE_WARMUP || trial->sends == TWOWAY_DOWN || out->heard;
            const uint32_t count = may ? send_due(ctx, trial, tx, id) : 0;
            id.seq += count;
            sent += count;
            do {
                receive(ctx, trial, phase, tx, seen, &delays, out);
                now = now_ns();
            } while (now - began < lasts_ns[phase] && !pacing_due(tx->pacer) &&
                     !ctx->cancel_requested);
        }
        if (phase == PHASE_MEASURED) {
            out->frames_sent = sent;
            note_measured_part(tx, now - began, out);
        }
    }
    const uint64_t ended = now_ns();
    uint64_t       now   = ended;
    while (!ctx->cancel_requested &&
           (now - ended < TWOWAY_LATE_NS ||
            (now - ended < TWOWAY_LATE_MOST_NS && now - tx->heard_ns < TWOWAY_EMPTY_NS))) {
        receive(ctx, trial, now - ended < TWOWAY_LATE_NS ? PHASE_DONE : PHASE_EMPTYING, tx, seen,
                &delays, out);
        now = now_ns();
    }
    for (int i = 0; i < TWOWAY_DELAY_PARTS; i++) {
        out->delays[i].frames = delays.frames[i];
        if (delays.frames[i] > 0) {
            out->delays[i].mean_ns = (double)delays.sum_ns[i] / (double)delays.frames[i];
        }
    }
}

int twoway_run_trial(rfc2544_ctx_t *ctx, const twoway_trial_t *trial, twoway_outcome_t *out)
{
    if (!ctx || !trial || !out || trial->frame_size < EXTENDED_MIN_FRAME_SIZE ||
        trial->warmup_sec == 0 || trial->measured_sec == 0 || ctx->line_rate == 0 ||
        !(trial->rate_pct > 0 && trial->rate_pct <= 100.0)) {
        return -EINVAL;
    }
    memset(out, 0, sizeof(*out));
    int ret = rfc2544_prepare_platform(ctx);
    if (ret < 0) {
        return ret;
    }
    frames_seen_t *seen = frames_seen_create();
    if (!seen) {
        return -ENOMEM;
    }
    twoway_tx_t tx;
    ret = tx_open(ctx, trial, &tx);
    if (ret < 0) {
        free(seen);
        return ret;
    }
    atomic_store(&ctx->twoway_bytes_sent, 0);
    atomic_store(&ctx->twoway_frames_heard, 0);
    atomic_store(&ctx->twoway_frames_answering, 0);
    tx.heard_ns        = now_ns();
    worker_ctx_t *wctx = &ctx->workers[0];
    take_kernel_drops(ctx, wctx);
    send_and_receive(ctx, trial, &tx, seen, out);
    /* Of the whole trial: a socket that is full drops the newest frames, so the drops can't be
     * told apart by the phase of the frames that are read. */
    out->receive_drops = take_kernel_drops(ctx, wctx);
    tx_close(&tx);
    free(seen);
    return ctx->cancel_requested ? -ECANCELED : 0;
}

void twoway_progress(const rfc2544_ctx_t *ctx, twoway_progress_t *progress)
{
    progress->bytes_sent   = atomic_load_explicit(&ctx->twoway_bytes_sent, memory_order_relaxed);
    progress->frames_heard = atomic_load_explicit(&ctx->twoway_frames_heard, memory_order_relaxed);
    progress->frames_answering =
        atomic_load_explicit(&ctx->twoway_frames_answering, memory_order_relaxed);
}

int twoway_cut_off(const rfc2544_ctx_t *ctx, int instead)
{
    if (ctx->num_workers == 0 || ctx->packet_path.path != STEM_PATH_AF_PACKET) {
        return -ENOTSUP;
    }
    return packet_cut_off(&ctx->workers[0], instead);
}
