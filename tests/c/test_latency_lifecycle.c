#include <errno.h>
#include <stdio.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"

int main(void)
{
    rfc2544_ctx_t *ctx = NULL;
    if (rfc2544_init(&ctx, "lo") < 0) {
        return 1;
    }

    rfc2544_config_t config;
    rfc2544_default_config(&config);
    snprintf(config.interface, sizeof(config.interface), "lo");
    config.line_rate          = 10000000000ULL; /* The driver of lo reports none. */
    config.force_packet       = true;
    config.frame_size         = 128;
    config.trial_duration_sec = 1;
    config.warmup_sec         = 0;
    config.resolution_pct     = 99;
    config.max_iterations     = 1;

    if (rfc2544_configure(ctx, &config) < 0) {
        rfc2544_cleanup(ctx);
        return 1;
    }

    latency_result_t result;
    int              ret = rfc2544_latency_test(ctx, config.frame_size, 10.0, &result);

    if (ret == 0) {
        throughput_result_t throughput[1];
        uint32_t            count = 1;
        if (rfc2544_throughput_test(ctx, FRAME_SIZE_64, throughput, &count) < 0 || count != 1 ||
            throughput[0].iterations != 1) {
            rfc2544_cleanup(ctx);
            return 1;
        }

        config.force_packet = false;
        if (rfc2544_configure(ctx, &config) < 0 || ctx->platform || ctx->workers) {
            rfc2544_cleanup(ctx);
            return 1;
        }
    }
    rfc2544_cleanup(ctx);

    /* Unprivileged runs cannot open the AF_PACKET socket; init reports the
     * real errno rather than a flattened -EIO. */
    if (ret != 0 && ret != -EPERM) {
        fprintf(stderr, "unexpected latency result: %d\n", ret);
        return 1;
    }
    return 0;
}
