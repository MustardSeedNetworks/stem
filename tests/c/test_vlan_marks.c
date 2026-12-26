/*
 * test_vlan_marks.c - on a VLAN every stream carries the tag, and what the path does
 * to it is told apart from loss (D-STEM-176)
 *
 * The fake path hands frames back as the two platforms do: with the tag in the frame
 * (AF_XDP) or beside it (AF_PACKET). A frame whose tag changed came back all the same,
 * so it counts, and only the comparison of the tags says so.
 */

#include <arpa/inet.h>

#include "fake_clock.h"
#include "fake_platform.h"

#define SENT_TAG  0x8100a064U /* VLAN 100, priority 5 */
#define ADDED_TAG 0x88a80005U

typedef enum {
    TAG_IN_FRAME,
    TAG_BESIDE,
    DROP_ELIGIBLE,
    PRIORITY_LOST,
    TAG_LOST,
    SECOND_IN_FRAME,
    SECOND_BESIDE,
    PATHS
} path_t;

static const char *const path_names[] = {"tag in the frame",
                                         "tag beside the frame",
                                         "marked drop eligible",
                                         "priority set to 0",
                                         "tag removed",
                                         "a second tag in the frame",
                                         "a second tag beside the frame"};

static path_t   path;
static uint64_t bad_frames; /* Sent without the tag, or with another size than asked */
static uint32_t frame_size;

/* What the path passes, 0 for everything, and what it still may of a burst */
#define BURST_BITS 9000.0
static double   policed_mbps;
static double   may_pass_bits = BURST_BITS;
static uint64_t policed_at_ns;

static bool policer_drops(uint64_t at_ns, double bits)
{
    if (policed_mbps <= 0) {
        return false;
    }
    may_pass_bits += (double)(at_ns - policed_at_ns) * policed_mbps / 1e3;
    may_pass_bits = may_pass_bits > BURST_BITS ? BURST_BITS : may_pass_bits;
    policed_at_ns = at_ns;
    if (may_pass_bits < bits) {
        return true;
    }
    may_pass_bits -= bits;
    return false;
}

static int vlan_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    for (int i = 0; i < count; i++) {
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        if (vlan_tag_of(pkts[i].data, pkts[i].len) != SENT_TAG ||
            pkts[i].len + RFC2544_FCS_SIZE != frame_size) {
            bad_frames++;
        }
        if (policer_drops(pkts[i].timestamp, frame_size * 8.0)) {
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len + VLAN_HDR_LEN);
        if (!copy) {
            abort();
        }
        packet_t back = {
            .data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp + FAKE_ROUND_TRIP_NS};
        memcpy(copy, pkts[i].data, pkts[i].len);
        if (path == PRIORITY_LOST) {
            copy[14] &= 0x1f;
        } else if (path == DROP_ELIGIBLE) {
            copy[14] |= VLAN_DROP_ELIGIBLE >> 8;
        } else if (path == TAG_BESIDE || path == TAG_LOST) {
            memmove(copy, vlan_untag(copy), pkts[i].len - VLAN_HDR_LEN);
            back.len -= VLAN_HDR_LEN;
            back.vlan_tag = path == TAG_BESIDE ? SENT_TAG : 0;
        } else if (path == SECOND_IN_FRAME) {
            memmove(copy + VLAN_HDR_LEN, copy, pkts[i].len);
            vlan_put_tag(copy, ADDED_TAG);
            back.len += VLAN_HDR_LEN;
        } else if (path == SECOND_BESIDE) {
            back.vlan_tag = ADDED_TAG;
        }
        fake_echoed[fake_echoed_count++] = back;
    }
    return count;
}

static const struct platform_ops vlan_ops = {
    .name             = "vlan",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = vlan_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static int failures;

/* Another test master's frames have the signature, the numbers and later times, so only
 * the addresses and ports say that they are not answers. */
static void others(rfc2544_ctx_t *ctx)
{
    enum {
        SOURCE = 26,
        PORTS  = 34,
        TAGGED = 38 + VLAN_HDR_LEN
    };
    const uint32_t own   = 0x0100000a;
    const uint32_t peer  = 0x0200000a;
    const uint32_t other = 0x0300000a;
    const struct {
        const char *what;
        uint32_t    source;
        uint32_t    destination;
        uint16_t    from;
        uint16_t    to;
        bool        answer;
    } cases[] = {
        {"the peer's answer", peer, own, 3842, 12345, true},
        {"an answer with the addresses left in place", own, peer, 12345, 3842, true},
        {"an answer with only the ports left in place", peer, own, 12345, 3842, true},
        {"another master's frame to the peer", other, peer, 12345, 3842, false},
        {"the peer's answer to another master", peer, other, 3842, 12345, false},
        {"an answer from another reflector", other, own, 3842, 12345, false},
        {"the peer's answer to another master on this computer", peer, own, 3842, 40000, false},
        {"a frame of another master on this computer", own, peer, 40000, 3842, false},
        {"an answer from another port of the peer", peer, own, 3843, 12345, false},
    };
    ctx->way.local_ip  = own;
    ctx->way.remote_ip = peer;
    ctx->source_port   = 12345;
    ctx->remote_port   = 3842;
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        uint8_t        frame[TAGGED] = {[12] = 0x81, [15] = 100, [16] = 0x08};
        const uint32_t addresses[]   = {cases[i].source, cases[i].destination};
        uint32_t       len;
        vlan_tags_t    tags;
        const uint16_t ports[] = {htons(cases[i].from), htons(cases[i].to)};
        memcpy(frame + SOURCE + VLAN_HDR_LEN, addresses, sizeof(addresses));
        memcpy(frame + PORTS + VLAN_HDR_LEN, ports, sizeof(ports));
        const packet_t in_frame = {.data = frame, .len = sizeof(frame)};
        const packet_t cut      = {.data = frame, .len = sizeof(frame) - 1};
        if ((untagged_frame(ctx, &in_frame, &len, &tags) != NULL) != cases[i].answer ||
            untagged_frame(ctx, &cut, &len, &tags) != NULL) {
            fprintf(stderr, "FAIL: %s: want answer %d\n", cases[i].what, cases[i].answer);
            failures++;
        }
    }
}

static void expect(rfc2544_ctx_t *ctx, const char *what, int ret, uint64_t sent, uint64_t returned)
{
    marks_seen_t seen;
    rfc2544_get_marks_seen(ctx, &seen);
    ctx->way.marks_seen         = (marks_seen_t){0};
    const vlan_tags_t came_back = path == PRIORITY_LOST     ? (vlan_tags_t){.outer = 0x81000064U}
                                  : path >= SECOND_IN_FRAME ? (vlan_tags_t){ADDED_TAG, SENT_TAG}
                                                            : (vlan_tags_t){0};
    const bool        changes   = path >= PRIORITY_LOST;
    if (ret < 0 || sent == 0 || returned != sent || bad_frames > 0 || seen.compared != sent ||
        seen.changed != (changes ? sent : 0) || seen.changed_to.outer != came_back.outer ||
        seen.changed_to.inner != came_back.inner) {
        fprintf(stderr,
                "FAIL: %s, %s: ret %d, sent %llu, returned %llu, badly built %llu, compared %llu, "
                "changed %llu to %08x %08x\n",
                path_names[path], what, ret, (unsigned long long)sent, (unsigned long long)returned,
                (unsigned long long)bad_frames, (unsigned long long)seen.compared,
                (unsigned long long)seen.changed, seen.changed_to.outer, seen.changed_to.inner);
        failures++;
    }
    bad_frames = 0;
}

static void every_stream(rfc2544_ctx_t *ctx)
{
    trial_result_t trial;
    frame_size = 68;
    int ret    = run_trial(ctx, frame_size, 50.0, 1, 0, &trial);
    expect(ctx, "run_trial", ret, trial.packets_sent, trial.packets_recv);

    frame_size = 1522;
    ret        = run_trial_custom(ctx, frame_size, 50.0, 1, 0, MEF_SIGNATURE, 0, &trial);
    expect(ctx, "run_trial_custom", ret, trial.packets_sent, trial.packets_recv);

    frame_size = 74;
    ret        = run_probe_trial(ctx, frame_size, 20, 1, Y1731_SIGNATURE, 0, &trial);
    expect(ctx, "run_probe_trial", ret, trial.packets_sent, trial.packets_recv);

    burst_outcome_t burst;
    frame_size = 512;
    ret        = run_burst(ctx, frame_size, 50, (burst_cost_t){.of_pause = 1}, &burst);
    expect(ctx, "run_burst", ret, burst.frames_sent, burst.frames_returned);

    y1564_service_t service = {.service_id = 1, .frame_size = frame_size, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps = 2.0;
    y1564_perf_result_t perf;
    ret = y1564_perf_test(ctx, &service, 1, 1, &perf);
    /* The test counts from its first second, the comparison from its first counted frame. */
    expect(ctx, "y1564_perf_test", ret, perf.frames_tx, perf.frames_rx);
}

/* Four bytes less on each frame that came back are no lost rate. The path passes the CIR
 * and no more, which is what the policing test must find. */
static void small_y1564_frames(rfc2544_ctx_t *ctx)
{
    y1564_service_t service = {.service_id = 1,
                               .frame_size = EXTENDED_MIN_FRAME_SIZE + VLAN_HDR_LEN,
                               .enabled    = true,
                               .policing   = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps                = 1.0;
    frame_size                          = service.frame_size;
    ctx->config.y1564.step_duration_sec = 1;
    policed_mbps                        = service.sla.cir_mbps;
    y1564_config_result_t result;
    const int             ret       = y1564_config_test(ctx, &service, &result);
    policed_mbps                    = 0;
    const y1564_rate_check_t *check = &result.policing;
    if (ret < 0 || !check->ran || !check->passed || !result.service_pass) {
        fprintf(stderr,
                "FAIL: %s, policing: ret %d, received %.3f Mbps, %.3f to %.3f pass, passed %d\n",
                path_names[path], ret, check->received_rate_mbps, check->lowest_passing_mbps,
                check->highest_passing_mbps, check->passed);
        failures++;
    }
}

/* A frame has to hold the test's payload behind the tag. */
static void too_short(rfc2544_ctx_t *ctx)
{
    trial_result_t trial;
    if (run_trial(ctx, 67, 50.0, 1, 0, &trial) >= 0 ||
        run_trial_custom(ctx, 73, 50.0, 1, 0, MEF_SIGNATURE, 0, &trial) >= 0) {
        fprintf(stderr, "FAIL: a tagged frame too short for its payload was sent\n");
        failures++;
    }
}

int main(void)
{
    for (path = TAG_IN_FRAME; path < PATHS; path++) {
        rfc2544_ctx_t *ctx = fake_context(true);
        if (!ctx || rfc2544_set_vlan(ctx, 0, 1) == 0 || rfc2544_set_vlan(ctx, 4095, 0) == 0 ||
            rfc2544_set_vlan(ctx, 100, 8) == 0 || rfc2544_set_vlan(ctx, 100, 5) != 0) {
            fprintf(stderr, "FAIL: rfc2544_set_vlan\n");
            return 1;
        }
        ctx->platform  = &vlan_ops;
        ctx->line_rate = 5000000ULL;
        every_stream(ctx);
        small_y1564_frames(ctx);
        too_short(ctx);
        others(ctx);
        rfc2544_cleanup(ctx);
    }
    return failures > 0 ? 1 : 0;
}
