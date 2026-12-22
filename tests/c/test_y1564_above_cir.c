/*
 * test_y1564_above_cir.c - the EIR and traffic policing tests (Y.1564 (02/2016)
 * clause 8, B.2 and C.2), against devices whose policer is known
 *
 * CIR is 1 Mbps and EIR 0.5, so the EIR test offers 1.5 Mbps and the policing
 * test 1 + 125 % of 0.5 = 1.625, which passes up to 1.53.
 */

#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"

#define FRAME_SIZE 512
/* Deep enough for the frames a busy host sends at once to catch up; the warmup
 * empties it before a rate above the policer is measured. */
#define BUCKET_BITS (16.0 * FRAME_SIZE * 8)
#define NO_POLICER  0.0
#define NOT_RUN     (-1)

static double   policed_mbps;    /* The device's policer; NO_POLICER for none */
static double   collapses_above; /* Offered more than this, it drops half; 0 never */
static double   bucket;
static uint64_t last_ns;
static uint64_t second_began_ns;
static double   bits_this_second, bits_last_second;

static bool forwards(uint64_t at, double bits)
{
    if (at - second_began_ns >= 500000000ULL) {
        bits_last_second = bits_this_second * 2;
        bits_this_second = 0;
        second_began_ns  = at;
    }
    bits_this_second += bits;
    if (collapses_above > 0 && bits_last_second > collapses_above * 1e6) {
        static bool odd;
        odd = !odd;
        return odd;
    }
    if (policed_mbps <= NO_POLICER) {
        return true;
    }
    bucket += (double)(at - last_ns) * policed_mbps / 1e3;
    bucket  = bucket > BUCKET_BITS ? BUCKET_BITS : bucket;
    last_ns = at;
    if (bucket < bits) {
        return false;
    }
    bucket -= bits;
    return true;
}

static int policing_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    for (int i = 0; i < count; i++) {
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        if (!forwards(pkts[i].timestamp, (pkts[i].len + RFC2544_FCS_SIZE) * 8.0)) {
            continue;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp + 1000};
    }
    return count;
}

static const struct platform_ops policing_ops = {
    .name             = "policing",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = policing_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

typedef struct {
    const char *name;
    double      eir, policed, collapse;
    int         excess, policing; /* 1 passes, 0 fails, NOT_RUN */
    double      policing_rate;    /* What the policing test must offer */
} case_t;

static const case_t cases[] = {
    {"policed at CIR + EIR", 0.5, 1.5, 0, 1, 1, 1.625},
    {"no policer", 0.5, NO_POLICER, 0, 1, 0, 1.625},
    {"policed too loosely", 0.5, 1.6, 0, 1, 0, 1.625},
    {"loses its CIR when offered more", 0.5, NO_POLICER, 1.3, 0, NOT_RUN, 0},
    {"no EIR, policed at the CIR", 0, 1.0, 0, NOT_RUN, 1, 1.25},
};

static int failures;

static void check(const case_t *c, const char *what, const y1564_rate_check_t *got, int want)
{
    const int outcome = got->ran ? (got->passed ? 1 : 0) : NOT_RUN;
    if (got->ran) {
        fprintf(stderr, "%-32s %-8s offered %.3f, received %.3f, passes %.3f to %.3f\n", c->name,
                what, got->offered_rate_mbps, got->received_rate_mbps, got->lowest_passing_mbps,
                got->highest_passing_mbps);
    }
    if (outcome != want) {
        fprintf(stderr, "FAIL: %s: %s = %d, want %d\n", c->name, what, outcome, want);
        failures++;
    }
}

static void run(const case_t *c)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform                       = &policing_ops;
    ctx->line_rate                      = 10000000ULL;
    ctx->config.y1564.step_duration_sec = 1;
    policed_mbps                        = c->policed;
    collapses_above                     = c->collapse;
    bucket                              = BUCKET_BITS;
    last_ns                             = 0;
    bits_this_second = bits_last_second = 0;

    y1564_service_t service = {
        .service_id = 1, .frame_size = FRAME_SIZE, .enabled = true, .policing = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps          = 1.0;
    service.sla.eir_mbps          = c->eir;
    service.sla.flr_threshold_pct = 2.0;
    /* Delay is the host's here, not the device's. */
    service.sla.fd_threshold_ms  = 1000;
    service.sla.fdv_threshold_ms = 1000;

    y1564_config_result_t r;
    const int             ret = y1564_config_test(ctx, &service, &r);
    rfc2544_cleanup(ctx);
    if (ret < 0) {
        fprintf(stderr, "FAIL: %s: %d\n", c->name, ret);
        failures++;
        return;
    }
    check(c, "EIR", &r.excess, c->excess);
    check(c, "policing", &r.policing, c->policing);
    if (r.policing.ran && fabs(r.policing.target_rate_mbps - c->policing_rate) > 1e-9) {
        fprintf(stderr, "FAIL: %s: policing offered %.4f, want %.4f\n", c->name,
                r.policing.target_rate_mbps, c->policing_rate);
        failures++;
    }
    const bool want_pass = c->excess != 0 && c->policing == 1;
    if (r.service_pass != want_pass) {
        fprintf(stderr, "FAIL: %s: service_pass = %d\n", c->name, r.service_pass);
        failures++;
    }
}

int main(void)
{
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        run(&cases[i]);
    }
    return failures > 0 ? 1 : 0;
}
