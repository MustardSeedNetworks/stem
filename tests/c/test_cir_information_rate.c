/*
 * test_cir_information_rate.c - a CIR is offered in frame bits (stem#2549)
 *
 * Y.1564 and MEF counted each frame's 20 bytes of preamble and gap towards the
 * CIR, so they offered 77.8 % of it at 70 bytes and 98.7 % at 1518, and a
 * service that carries less than its CIR could pass with small frames. The rate
 * is checked against the frames that reached the platform, not the test's own
 * figure.
 */

#include <errno.h>
#include <math.h>

#include "fake_platform.h"

#define CIR_MBPS 1.0
#define TRIES    3 /* A busy host can fall short of the rate; the test says so */

typedef struct {
    double   target, offered, received;
    uint64_t frames;
    bool     limited;
} outcome_t;

static rfc2544_ctx_t *line_context(void)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->line_rate = 10000000ULL;
    return ctx;
}

static int y1564(uint32_t size, double cir, outcome_t *out)
{
    rfc2544_ctx_t  *ctx     = line_context();
    y1564_service_t service = {.service_id = 1, .frame_size = size, .enabled = true};
    y1564_default_sla(&service.sla);
    service.sla.cir_mbps = cir;
    y1564_perf_result_t r;
    const int           ret = y1564_perf_test(ctx, &service, 1, &r);
    rfc2544_cleanup(ctx);
    *out = (outcome_t){r.target_rate_mbps, r.offered_rate_mbps, r.received_rate_mbps, r.frames_tx,
                       r.generator_limited};
    return ret;
}

static int mef(uint32_t size, double cir, outcome_t *out)
{
    rfc2544_ctx_t *ctx = line_context();
    mef_config_t   config;
    mef_default_config(&config);
    config.frame_size             = size;
    config.bw_profile.cir_kbps    = (uint32_t)(cir * 1000);
    config.perf_test_duration_sec = 1;
    mef_perf_result_t r;
    const int         ret = mef_perf_test(ctx, &config, &r);
    rfc2544_cleanup(ctx);
    *out = (outcome_t){r.target_rate_mbps, r.offered_rate_mbps, r.received_rate_mbps, r.frames_tx,
                       r.generator_limited};
    return ret;
}

typedef int (*service_test_t)(uint32_t, double, outcome_t *);

static int check(const char *name, service_test_t test, uint32_t size)
{
    outcome_t o   = {0};
    int       ret = 0;
    for (int i = 0; i < TRIES; i++) {
        ret = test(size, CIR_MBPS, &o);
        if (ret < 0 || !o.limited) {
            break;
        }
    }
    const double frame_mbps = (double)o.frames * size * 8 / 1e6; /* In a one-second trial */
    fprintf(stderr,
            "%-7s %4u bytes: %llu frames, %.4f Mb/s of frame bits; reports %.4f sent, %.4f "
            "back\n",
            name, size, (unsigned long long)o.frames, frame_mbps, o.offered, o.received);
    /* One frame's worth either way is the trial's own granularity. */
    const double slack = CIR_MBPS * 0.01 + size * 8 / 1e6;
    if (ret < 0 || o.limited || fabs(frame_mbps - CIR_MBPS) > slack ||
        fabs(o.offered - frame_mbps) > slack || fabs(o.received - o.offered) > slack ||
        fabs(o.target - CIR_MBPS) > 1e-9) {
        fprintf(stderr, "FAIL: %s at %u bytes did not offer and report the CIR in frame bits\n",
                name, size);
        return 1;
    }
    return 0;
}

int main(void)
{
    static const uint32_t sizes[]  = {70, 128, 1518};
    int                   failures = 0;
    for (size_t i = 0; i < sizeof(sizes) / sizeof(sizes[0]); i++) {
        failures += check("Y.1564", y1564, sizes[i]);
        failures += check("MEF", mef, sizes[i]);
    }

    /* 10 Mb/s of line carries 8.648 Mb/s of 128-byte frames. */
    outcome_t o;
    if (y1564(128, 8.7, &o) != -ERANGE || mef(128, 8.7, &o) != -ERANGE) {
        fprintf(stderr, "FAIL: a CIR the line cannot carry was tested anyway\n");
        failures++;
    }
    return failures > 0 ? 1 : 0;
}
