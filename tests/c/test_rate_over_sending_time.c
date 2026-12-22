/*
 * test_rate_over_sending_time.c - rates are over the time spent sending
 * (D-STEM-144)
 *
 * A trial waits up to 100 ms after its last frame for replies still in flight.
 * That wait was counted in the time the rate was divided by, so every rate on a
 * path with a long round trip, or with loss, read low. This path returns every
 * frame 80 ms after it was sent, so a trial that sends for one second must report
 * the frames it sent as its rate per second. Comparing with the frames sent, not
 * the load asked for, keeps a busy host out of the answer.
 */

#include <math.h>
#include <time.h>

#include "fake_platform.h"

#define PATH_DELAY_NS 80000000ULL
#define IN_FLIGHT_MAX 65536

static packet_t in_flight[IN_FLIGHT_MAX];
static uint32_t flight_head, flight_tail;

static uint64_t now_ns(void)
{
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

static int delaying_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count; i++) {
        if (flight_head - flight_tail == IN_FLIGHT_MAX) {
            return i;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        in_flight[flight_head++ % IN_FLIGHT_MAX] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = now_ns() + PATH_DELAY_NS};
    }
    return count;
}

static int delaying_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    int n = 0;
    while (n < max_count && flight_tail != flight_head &&
           in_flight[flight_tail % IN_FLIGHT_MAX].timestamp <= now_ns()) {
        pkts[n++] = in_flight[flight_tail++ % IN_FLIGHT_MAX];
    }
    return n;
}

static const struct platform_ops delaying_ops = {
    .name             = "delaying",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = delaying_send,
    .recv_batch       = delaying_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static int check(const char *path, double reported, double sent)
{
    const double error = 100.0 * (reported - sent) / sent;
    fprintf(stderr, "%-18s sent %.3f in a second, reported %.3f (%+.2f%%)\n", path, sent, reported,
            error);
    if (fabs(error) > 2.0) {
        fprintf(stderr, "FAIL: %s reports a rate %.2f%% off what it sent\n", path, error);
        return 1;
    }
    return 0;
}

static rfc2544_ctx_t *delaying_context(void)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &delaying_ops;
    ctx->line_rate = 100000000ULL;
    return ctx;
}

int main(void)
{
    int            failures = 0;
    trial_result_t trial;

    rfc2544_ctx_t *ctx = delaying_context();
    if (run_trial(ctx, 512, 10.0, 1, 0, &trial) < 0) {
        return 1;
    }
    failures += check("run_trial", trial.achieved_pps, (double)trial.packets_sent);
    if (run_trial_custom(ctx, 512, 10.0, 1, 0, MEF_SIGNATURE, 0, &trial) < 0) {
        return 1;
    }
    failures += check("run_trial_custom", trial.achieved_pps, (double)trial.packets_sent);
    rfc2544_cleanup(ctx);

    ctx                                 = delaying_context();
    ctx->config.y1564.step_duration_sec = 1;
    y1564_service_t service             = {.service_id = 1, .frame_size = 512, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps = 10.0;
    y1564_config_result_t result;
    if (y1564_config_test(ctx, &service, &result) < 0) {
        return 1;
    }
    const y1564_step_result_t *step = &result.steps[3];
    failures += check("y1564 100 % step", step->achieved_rate_mbps,
                      (double)step->frames_tx * 512 * 8 / 1e6);
    rfc2544_cleanup(ctx);

    return failures > 0 ? 1 : 0;
}
