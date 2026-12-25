/*
 * test_imix_trial.c - an IMIX trial sends one mixed stream and counts what
 * came back (D-STEM-109)
 *
 * The old IMIX ran a fixed-size throughput test per size, averaged them, and
 * copied the transmit count into the receive count, so loss was always 0. A
 * mixed trial must put every size of the mix on the wire in its ratio, pace
 * on the mean frame size, and report loss from the frames that came back: a
 * peer that returns everything but the 1518-byte frames loses one in twelve.
 */

#include <errno.h>
#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

#define WIRE_LEN_SMALL  (64 - RFC2544_FCS_SIZE)
#define WIRE_LEN_MEDIUM (570 - RFC2544_FCS_SIZE)
#define WIRE_LEN_LARGE  (1518 - RFC2544_FCS_SIZE)

static const imix_config_t simple = {.entry_count = 3, .entries = {{64, 7}, {570, 4}, {1518, 1}}};

static uint64_t sent_small;
static uint64_t sent_medium;
static uint64_t sent_large;
static uint64_t sent_other;
static bool     drop_large;
static int      ring_room; /* Frames the send ring takes of a burst; 0 for all */

static void reset_counts(void)
{
    sent_small  = 0;
    sent_medium = 0;
    sent_large  = 0;
    sent_other  = 0;
}

/* Records each frame's length; with drop_large the peer returns every frame
 * except the 1518-byte ones. Unlike fake_send it does not slow the generator:
 * here the pacer is what sets the rate. */
static int mix_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    if (ring_room > 0 && count > ring_room) {
        count = ring_room;
    }
    for (int i = 0; i < count; i++) {
        switch (pkts[i].len) {
        case WIRE_LEN_SMALL:
            sent_small++;
            break;
        case WIRE_LEN_MEDIUM:
            sent_medium++;
            break;
        case WIRE_LEN_LARGE:
            sent_large++;
            break;
        default:
            sent_other++;
            break;
        }
        if ((drop_large && pkts[i].len == WIRE_LEN_LARGE) || fake_echoed_count >= FAKE_ECHO_DEPTH) {
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            continue;
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp};
    }
    return count;
}

static const struct platform_ops mix_ops = {
    .name             = "mix",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = mix_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

/* A 10 Mb/s line: Simple IMIX at 50 % is ~1670 frames a second, well inside
 * what the fake generator reaches, so the pacer and not the generator sets the
 * rate. */
static rfc2544_ctx_t *mix_context(bool lose_large)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        return NULL;
    }
    ctx->platform  = &mix_ops;
    ctx->line_rate = 10000000ULL;
    drop_large     = lose_large;
    reset_counts();
    return ctx;
}

static int fail(const char *what)
{
    fprintf(stderr, "FAIL: %s\n", what);
    return 1;
}

/* Every size in its ratio, nothing else: each stream starts the mix anew and may
 * end part way through it, so counts are within one frame a stream of n*w/12. */
static int check_ratio(const char *path, uint32_t streams)
{
    const uint64_t n = sent_small + sent_medium + sent_large;
    fprintf(stderr, "%s: sent %lu small, %lu medium, %lu large, %lu other\n", path, sent_small,
            sent_medium, sent_large, sent_other);
    if (n < 120 || sent_other != 0) {
        return fail("the trial did not send a mixed stream of the three sizes");
    }
    if (fabs((double)sent_small - n * 7.0 / 12.0) > streams ||
        fabs((double)sent_medium - n * 4.0 / 12.0) > streams ||
        fabs((double)sent_large - n * 1.0 / 12.0) > streams) {
        return fail("the sizes on the wire are not 7:4:1");
    }
    return 0;
}

static int mixed_stream_paced_on_the_mean(void)
{
    rfc2544_ctx_t *ctx = mix_context(false);
    if (!ctx) {
        return fail("context");
    }
    trial_result_t result;
    int            ret = run_trial_mix(ctx, &simple, 50.0, 1, 0, &result);
    const uint64_t pps = imix_max_pps(ctx->line_rate, &simple);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("run_trial_mix");
    }
    if (check_ratio("run_trial_mix", 1)) {
        return 1;
    }

    /* Half the line, counted on the wire: each frame's bytes plus 20 of
     * preamble and gap. A pacer on 64-byte frames would offer 4.4x as many
     * frames; one on 1518-byte frames a quarter as many. */
    const double expected = pps * 0.5 * result.elapsed_sec;
    const double wire_mbps =
        (result.bytes_sent + 20.0 * result.packets_sent) * 8.0 / (result.elapsed_sec * 1e6);
    fprintf(stderr, "sent %lu frames (%.0f expected), %.3f Mb/s on the wire, loss %.4f%%\n",
            result.packets_sent, expected, wire_mbps, result.loss_pct);
    if (fabs((double)result.packets_sent - expected) > expected * 0.05) {
        return fail("the pacer did not offer the mean frame size's rate");
    }
    if (fabs(wire_mbps - 5.0) > 0.25) {
        return fail("the stream did not carry half of a 10 Mb/s line");
    }
    if (result.bytes_sent != 64 * sent_small + 570 * sent_medium + 1518 * sent_large) {
        return fail("bytes_sent is not the sum of the frames sent");
    }
    if (result.packets_recv != result.packets_sent || result.loss_pct != 0.0) {
        return fail("a peer that returned every frame showed loss");
    }
    return 0;
}

/* A full send ring takes part of a burst. The frames it refused are the next
 * due, so the mix keeps its ratio (stem#2523): skipping them sent whatever
 * sizes happened to lead each burst. */
static int full_ring_keeps_the_ratio(void)
{
    rfc2544_ctx_t *ctx = mix_context(false);
    if (!ctx) {
        return fail("context");
    }
    /* Far more than the ring takes, so every burst is cut to five frames. */
    ctx->line_rate = 100000000000ULL;
    ring_room      = 5;
    trial_result_t result;
    int            ret = run_trial_mix(ctx, &simple, 100.0, 1, 0, &result);
    ring_room          = 0;
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("run_trial_mix");
    }
    return check_ratio("run_trial_mix, full ring", 1);
}

static int loss_counted_from_what_came_back(void)
{
    rfc2544_ctx_t *ctx = mix_context(true);
    if (!ctx) {
        return fail("context");
    }
    trial_result_t result;
    int            ret = run_trial_mix(ctx, &simple, 50.0, 1, 0, &result);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("run_trial_mix");
    }
    fprintf(stderr, "dropping 1518s: sent %lu, received %lu, loss %.4f%%\n", result.packets_sent,
            result.packets_recv, result.loss_pct);
    if (result.packets_recv != result.packets_sent - sent_large) {
        return fail("received is not every frame but the 1518-byte ones");
    }
    if (fabs(result.loss_pct - 100.0 / 12.0) > 100.0 / (double)result.packets_sent) {
        return fail("loss is not one frame in twelve");
    }
    return 0;
}

static int throughput_row_is_the_mix(void)
{
    rfc2544_ctx_t *ctx = mix_context(false);
    if (!ctx) {
        return fail("context");
    }
    throughput_result_t result;
    int                 ret = rfc2544_imix_throughput_test(ctx, &simple, &result);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("rfc2544_imix_throughput_test");
    }
    fprintf(stderr, "IMIX throughput: frame_size %u, mean %.2f, %.2f%% of line, %u iterations\n",
            result.frame_size, result.avg_frame_size, result.max_rate_pct, result.iterations);
    if (result.frame_size != 0 || fabs(result.avg_frame_size - 4246.0 / 12.0) > 1e-9) {
        return fail("the IMIX row does not carry the mix's mean frame size");
    }
    if (result.iterations == 0 || result.frames_received == 0) {
        return fail("the search measured nothing");
    }
    return check_ratio("rfc2544_imix_throughput_test", result.iterations);
}

static int latency_over_the_mix(void)
{
    rfc2544_ctx_t *ctx = mix_context(false);
    if (!ctx) {
        return fail("context");
    }
    latency_result_t result;
    int              ret = rfc2544_imix_latency_test(ctx, &simple, 50.0, &result);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        return fail("rfc2544_imix_latency_test");
    }
    fprintf(stderr, "IMIX latency: %lu samples, avg %.0f ns\n", result.latency.count,
            result.latency.avg_ns);
    if (result.latency.count == 0) {
        return fail("no latency sample came from the mixed stream");
    }
    return check_ratio("rfc2544_imix_latency_test", 1);
}

static int y1564_emix(void)
{
    rfc2544_ctx_t *ctx = mix_context(false);
    if (!ctx) {
        return fail("context");
    }
    ctx->config.y1564.step_duration_sec = 1;
    y1564_service_t service             = {
                    .service_id = 1,
                    .enabled    = true,
                    .emix       = {.entry_count = 3, .entries = {{570, 4}, {1518, 1}, {128, 7}}},
    };
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps = 5.0;
    y1564_perf_result_t result;
    int                 ret = y1564_perf_test(ctx, &service, 1, 1, &result);
    if (ret < 0) {
        rfc2544_cleanup(ctx);
        return fail("y1564_perf_test");
    }
    fprintf(stderr, "EMIX: tx %lu, rx %lu, 570s %lu, 1518s %lu, other %lu\n", result.frames_tx,
            result.frames_rx, sent_medium, sent_large, sent_other);
    const uint64_t n = sent_medium + sent_large + sent_other;
    if (sent_medium == 0 || sent_large == 0 || fabs((double)sent_large - n / 12.0) > 1.0 ||
        fabs((double)sent_medium - n * 4.0 / 12.0) > 1.0) {
        rfc2544_cleanup(ctx);
        return fail("the Y.1564 stream is not the EMIX 7:4:1 mix");
    }
    if (result.frames_rx == 0 || result.frames_rx > result.frames_tx) {
        rfc2544_cleanup(ctx);
        return fail("EMIX frames received were not counted");
    }

    /* Simple IMIX's 64-byte frames cannot carry the Y.1564 payload. */
    service.emix = simple;
    ret          = y1564_perf_test(ctx, &service, 1, 1, &result);
    rfc2544_cleanup(ctx);
    if (ret != -EINVAL) {
        return fail("an EMIX with 64-byte frames was not refused");
    }
    return 0;
}

int main(void)
{
    if (mixed_stream_paced_on_the_mean() || full_ring_keeps_the_ratio() ||
        loss_counted_from_what_came_back() || throughput_row_is_the_mix() ||
        latency_over_the_mix() || y1564_emix()) {
        return 1;
    }
    fprintf(stderr, "PASS: test_imix_trial\n");
    return 0;
}
