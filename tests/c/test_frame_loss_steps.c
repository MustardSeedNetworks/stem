/*
 * test_frame_loss_steps.c - the frame loss sweep runs the configured steps (#1759)
 *
 * The operator's step size was dropped on the way to the dataplane, so every
 * sweep ran 10 % steps. The rates are asserted on the results of a sweep on the
 * fake platform. The caller's array is asserted too: the sweep used to write as
 * many points as the step produced, whatever the array held.
 */

#include <errno.h>
#include <math.h>

#include "fake_platform.h"

#define FINEST_STEP_LEVELS 901U /* 100 % down to 10 % in 0.1 % steps */

static int fail(const char *what)
{
    fprintf(stderr, "FAIL: %s\n", what);
    return 1;
}

static int sweep_runs_the_configured_steps(rfc2544_ctx_t *ctx)
{
    static const double want[] = {100.0, 60.0, 20.0};
    const uint32_t      n      = sizeof(want) / sizeof(want[0]);
    frame_loss_point_t  points[3];
    uint32_t            count = 0;

    ctx->config.loss_step_pct = 40.0;
    if (rfc2544_frame_loss_test(ctx, FRAME_SIZE_64, points, n, &count) < 0) {
        return fail("rfc2544_frame_loss_test");
    }
    if (count != n) {
        fprintf(stderr, "count=%u\n", count);
        return fail("a 40 % step must offer three loads");
    }
    for (uint32_t i = 0; i < n; i++) {
        fprintf(stderr, "load %u: %.2f%%\n", i, points[i].offered_rate_pct);
        if (fabs(points[i].offered_rate_pct - want[i]) > 1e-9) {
            return fail("the sweep did not offer the configured load");
        }
    }
    return 0;
}

static int sweep_never_outgrows_the_array(rfc2544_ctx_t *ctx)
{
    static frame_loss_point_t points[FINEST_STEP_LEVELS];
    uint32_t                  count = 0;

    ctx->config.loss_step_pct = 0.1;
    if (rfc2544_frame_loss_test(ctx, FRAME_SIZE_64, points, FINEST_STEP_LEVELS - 1, &count) !=
        -ENOSPC) {
        return fail("a sweep one load longer than the array must be refused");
    }
    ctx->cancel_requested = true; /* the sizing is under test, not 901 trials */
    int ret = rfc2544_frame_loss_test(ctx, FRAME_SIZE_64, points, FINEST_STEP_LEVELS, &count);
    ctx->cancel_requested = false;
    if (ret < 0) {
        return fail("a sweep that fits the array exactly must be accepted");
    }

    ctx->config.loss_step_pct = 0.0;
    if (rfc2544_frame_loss_test(ctx, FRAME_SIZE_64, points, FINEST_STEP_LEVELS, &count) !=
        -EINVAL) {
        return fail("a step of 0 never ends and must be refused");
    }
    return 0;
}

int main(void)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        return fail("fake context");
    }
    int failures = sweep_runs_the_configured_steps(ctx);
    failures += sweep_never_outgrows_the_array(ctx);
    rfc2544_cleanup(ctx);
    return failures == 0 ? 0 : 1;
}
