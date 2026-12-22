/*
 * test_pathcheck_criteria.c - each path check setting decides the verdict
 * (stem#2520)
 *
 * The target rate, RTT limits, window and stream count were accepted and never
 * read. This peer returns every frame after a fixed delay, dropping one in
 * every drop_every; each case changes one setting, or one property of the path,
 * from a run that passes, and names the check that must turn.
 */

#include "fake_clock.h"
#include "fake_platform.h"

static uint64_t rtt_ns;
static uint32_t drop_every; /* 0: none */
static bool     slow_host;  /* The test master cannot offer the target */

static int path_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    if (slow_host) {
        usleep(20000);
        count = 1;
    } else {
        usleep(20);
    }
    for (int i = 0; i < count; i++) {
        if (drop_every > 0 && pkts[i].seq_num % drop_every == 0) {
            continue;
        }
        /* A full echo buffer would be loss the case did not ask for. */
        if (fake_echoed_count == FAKE_ECHO_DEPTH) {
            return i;
        }
        uint8_t *copy = malloc(pkts[i].len);
        if (!copy) {
            abort();
        }
        memcpy(copy, pkts[i].data, pkts[i].len);
        fake_echoed[fake_echoed_count++] =
            (packet_t){.data = copy, .len = pkts[i].len, .timestamp = pkts[i].timestamp + rtt_ns};
    }
    return count;
}

static const struct platform_ops path_ops = {
    .name             = "path",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = path_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

typedef struct {
    const char *name;
    double      target, min_rtt, max_rtt;
    uint32_t    window, streams;
    uint32_t    drop_every;
    bool        slow_host;
    bool        rate, rtt, window_ok, delivery, generator_limited;
} path_case_t;

/* A 10 ms path. One 65,535-byte window allows 52.4 Mbps on it, one of 8,192
 * bytes 6.6 Mbps. */
static const path_case_t cases[] = {
    {"meets every limit", 10, 5, 15, 65535, 1, 0, false, true, true, true, true, false},
    {"RTT below its minimum", 10, 12, 15, 65535, 1, 0, false, true, false, true, true, false},
    {"RTT above its maximum", 10, 0, 8, 65535, 1, 0, false, true, false, true, true, false},
    {"window too small", 10, 5, 15, 8192, 1, 0, false, true, true, false, true, false},
    {"small window, four streams", 10, 5, 15, 8192, 4, 0, false, true, true, true, true, false},
    {"one frame in 15 lost", 10, 5, 15, 65535, 1, 15, false, true, true, true, false, false},
    {"path carries half the target", 10, 5, 15, 65535, 1, 2, false, false, true, true, false,
     false},
    {"test master too slow", 10, 5, 15, 65535, 1, 0, true, false, true, true, true, true},
};

static int run(const path_case_t *c)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &path_ops;
    ctx->line_rate = 100000000ULL;
    rtt_ns         = 10000000ULL;
    drop_every     = c->drop_every;
    slow_host      = c->slow_host;

    pathcheck_config_t config;
    pathcheck_default_config(&config);
    config.target_rate_mbps  = c->target;
    config.min_rtt_ms        = c->min_rtt;
    config.max_rtt_ms        = c->max_rtt;
    config.rwnd_size         = c->window;
    config.parallel_streams  = c->streams;
    config.test_duration_sec = 2;

    pathcheck_result_t r;
    const int          ret = pathcheck_throughput_test(ctx, &config, &r);
    rfc2544_cleanup(ctx);

    fprintf(stderr,
            "%-30s %5.1f of %.0f Mbps, RTT %.1f ms, window %.1f Mbps, delivered %.1f%%: rate=%d "
            "rtt=%d window=%d delivery=%d limited=%d passed=%d\n",
            c->name, r.delivered_rate_mbps, r.target_rate_mbps, r.path.rtt_min_ms,
            r.window_limit_mbps, r.delivery_pct, r.rate_passed, r.path.rtt_passed, r.window_passed,
            r.delivery_passed, r.generator_limited, r.passed);

    const bool want = c->rate && c->rtt && c->window_ok && c->delivery;
    if (ret < 0 || r.rate_passed != c->rate || r.path.rtt_passed != c->rtt ||
        r.window_passed != c->window_ok || r.delivery_passed != c->delivery ||
        r.generator_limited != c->generator_limited || r.passed != want) {
        fprintf(stderr, "FAIL: %s\n", c->name);
        return 1;
    }
    return 0;
}

int main(void)
{
    int failures = 0;
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        failures += run(&cases[i]);
    }
    return failures > 0 ? 1 : 0;
}
