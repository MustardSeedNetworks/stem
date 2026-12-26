/*
 * test_dscp.c - every stream carries the DSCP value that was set, and each value that
 * comes back is counted (D-STEM-177)
 *
 * Without a setting a frame has the bytes it always had, and nothing is compared.
 */

#include "fake_clock.h"
#include "fake_platform.h"

enum {
    TOS       = 15,
    SENT_DSCP = 46
};

typedef enum {
    KEPT,
    OTHER_BITS, /* The two below the DSCP, which are not part of it */
    ONE_IN_THREE_TO_8,
    PATHS
} path_t;

static path_t   path;
static int      set_to;     /* What rfc2544_set_dscp was given */
static uint64_t bad_frames; /* Sent with another value than that, or a wrong checksum */
static uint64_t sent;
static int      failures;

static uint8_t *ip_of(uint8_t *frame, uint32_t len)
{
    return frame + (vlan_tag_of(frame, len) != 0 ? VLAN_HDR_LEN : 0);
}

static bool checksum_holds(const uint8_t *frame)
{
    uint32_t sum = 0;
    for (int i = 14; i < 34; i += 2) {
        sum += (uint32_t)(frame[i] << 8 | frame[i + 1]);
    }
    return (sum & 0xffff) + (sum >> 16) == 0xffff;
}

static int dscp_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    for (int i = 0; i < count; i++) {
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        const uint8_t *frame = ip_of(pkts[i].data, pkts[i].len);
        if (frame[TOS] != (set_to < 0 ? 0 : set_to << 2) || !checksum_holds(frame)) {
            bad_frames++;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        if (path == OTHER_BITS) {
            ip_of(copy, pkts[i].len)[TOS] ^= 3;
        } else if (path == ONE_IN_THREE_TO_8 && sent % 3 == 0) {
            ip_of(copy, pkts[i].len)[TOS] = 8 << 2;
        }
        sent++;
        fake_echoed[fake_echoed_count++] = (packet_t){
            .data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp + FAKE_ROUND_TRIP_NS};
    }
    return count;
}

static const struct platform_ops dscp_ops = {
    .name             = "dscp",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = dscp_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static void expect(rfc2544_ctx_t *ctx, const char *what, int ret, uint64_t returned)
{
    dscp_seen_t seen;
    rfc2544_get_dscp_seen(ctx, &seen);
    ctx->way.dscp_seen = (dscp_seen_t){0};
    uint64_t all       = 0;
    for (int i = 0; i < DSCP_VALUES; i++) {
        all += seen.came_back[i];
    }
    const uint64_t to_8  = seen.came_back[8];
    const uint64_t same  = set_to < 0 ? 0 : seen.came_back[set_to];
    const uint64_t third = path == ONE_IN_THREE_TO_8 && set_to >= 0 ? returned / 3 : 0;
    /* A test sends some frames that it does not count, so the third is not exact. */
    if (ret < 0 || returned == 0 || bad_frames > 0 || all != (set_to < 0 ? 0 : returned) ||
        same + to_8 != all || to_8 + 1 < third || to_8 > third + (third > 0 ? 1 : 0)) {
        fprintf(stderr,
                "FAIL: path %d, set to %d, %s: ret %d, returned %llu, badly built %llu, compared "
                "%llu, as sent %llu, as 8 %llu\n",
                (int)path, set_to, what, ret, (unsigned long long)returned,
                (unsigned long long)bad_frames, (unsigned long long)all, (unsigned long long)same,
                (unsigned long long)to_8);
        failures++;
    }
    bad_frames = 0;
}

static void every_stream(rfc2544_ctx_t *ctx)
{
    trial_result_t trial;
    int            ret = run_trial(ctx, 512, 50.0, 1, 0, &trial);
    expect(ctx, "run_trial", ret, trial.packets_recv);
    ret = run_trial_custom(ctx, 512, 50.0, 1, 0, MEF_SIGNATURE, 0, &trial);
    expect(ctx, "run_trial_custom", ret, trial.packets_recv);
    ret = run_probe_trial(ctx, 512, 20, 1, Y1731_SIGNATURE, 0, &trial);
    expect(ctx, "run_probe_trial", ret, trial.packets_recv);
    burst_outcome_t burst;
    ret = run_burst(ctx, 512, 50, (burst_cost_t){.of_pause = 1}, &burst);
    expect(ctx, "run_burst", ret, burst.frames_returned);

    y1564_service_t service = {.service_id = 1, .frame_size = 512, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps = 2.0;
    y1564_perf_result_t perf;
    ret = y1564_perf_test(ctx, &service, 1, 1, &perf);
    expect(ctx, "y1564_perf_test", ret, perf.frames_rx);
}

int main(void)
{
    const int values[] = {-1, 0, SENT_DSCP, 63};
    for (path = KEPT; path < PATHS; path++) {
        for (size_t i = 0; i < 2 * sizeof(values) / sizeof(values[0]); i++) {
            rfc2544_ctx_t *ctx = fake_context(true);
            set_to             = values[i / 2];
            if (!ctx || rfc2544_set_dscp(ctx, 64) == 0 || rfc2544_set_dscp(ctx, set_to) != 0 ||
                rfc2544_set_vlan(ctx, i % 2 == 0 ? 0 : 100, 0) != 0) {
                fprintf(stderr, "FAIL: rfc2544_set_dscp\n");
                return 1;
            }
            ctx->platform  = &dscp_ops;
            ctx->line_rate = 5000000ULL;
            every_stream(ctx);
            rfc2544_cleanup(ctx);
        }
    }
    return failures > 0 ? 1 : 0;
}
