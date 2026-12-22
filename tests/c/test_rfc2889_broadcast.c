/*
 * test_rfc2889_broadcast.c - the broadcast test sends to everybody, in its
 * session, and counts only the reflector's answers (RFC 2889 section 5.10)
 *
 * test_broadcast_session.c has the reflector's side of the same frames.
 */

#include "fake_platform.h"

#define SESSION 0x0a0b0c0dU
#define BODY    42 /* Ethernet, IPv4 and UDP headers */

typedef enum {
    ANSWERS,
    ECHOES,
    DROPS_A_QUARTER
} peer_t;

static peer_t   peer;
static uint64_t wrong_frames; /* Not to everybody, or not of the session */

static int broadcast_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    static const uint8_t everybody[6] = {0xff, 0xff, 0xff, 0xff, 0xff, 0xff};
    static const uint8_t session[4]   = {0x0a, 0x0b, 0x0c, 0x0d};
    static uint64_t      frames;
    const int            before = fake_echoed_count;
    for (int i = 0; i < count; i++) {
        wrong_frames += memcmp(pkts[i].data, everybody, sizeof(everybody)) != 0 ||
                        memcmp(pkts[i].data + BODY, BROADCAST_SIGNATURE, BROADCAST_SIG_LEN) != 0 ||
                        memcmp(pkts[i].data + BODY + BROADCAST_SESSION_OFFSET, session, 4) != 0;
    }
    const int sent = fake_send(wctx, pkts, count);
    int       kept = before;
    for (int i = before; i < fake_echoed_count; i++) {
        if (peer == DROPS_A_QUARTER && ++frames % 4 == 0) {
            free(fake_echoed[i].data);
            continue;
        }
        if (peer != ECHOES) {
            fake_echoed[i].data[BODY + BROADCAST_KIND_OFFSET] =
                (uint8_t)BROADCAST_ANSWER_SIGNATURE[BROADCAST_KIND_OFFSET];
        }
        fake_echoed[kept++] = fake_echoed[i];
    }
    fake_echoed_count = kept;
    return sent;
}

static const struct platform_ops broadcast_ops = {
    .name             = "broadcast",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = broadcast_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static rfc2889_fwd_result_t run(peer_t with)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    peer           = with;
    ctx->platform  = &broadcast_ops;
    ctx->line_rate = 10000000ULL;
    rfc2889_config_t config;
    rfc2889_default_config(&config);
    config.frame_size         = 512;
    config.trial_duration_sec = 1;
    config.warmup_sec         = 0;
    config.broadcast          = true;
    config.session_id         = SESSION;
    rfc2889_fwd_result_t r    = {0};
    if (rfc2889_forwarding_test(ctx, &config, &r) < 0) {
        fprintf(stderr, "FAIL: the test did not run\n");
        exit(1);
    }
    rfc2544_cleanup(ctx);
    fprintf(stderr,
            "peer %d: sent %llu, answered %llu, throughput %.0f fps, latency of %u frames\n", with,
            (unsigned long long)r.frames_tx, (unsigned long long)r.frames_rx, r.throughput_fps,
            r.latency_frames);
    return r;
}

static int failures;

static void expect(const char *what, bool ok)
{
    if (!ok) {
        fprintf(stderr, "FAIL: %s\n", what);
        failures++;
    }
}

int main(void)
{
    const rfc2889_fwd_result_t answered = run(ANSWERS);
    expect("a reflector that answers gives a throughput",
           answered.throughput_fps > 0 && answered.frames_rx == answered.frames_tx);
    expect("the latency is of single frames, all of them answered", answered.latency_frames == 10);

    const rfc2889_fwd_result_t echoed = run(ECHOES);
    expect("a frame that comes back unanswered is not counted",
           echoed.frames_rx == 0 && echoed.throughput_fps == 0 && echoed.latency_frames == 0);

    const rfc2889_fwd_result_t lossy = run(DROPS_A_QUARTER);
    expect("a switch that drops broadcast frames has no throughput without loss",
           lossy.throughput_fps == 0 && lossy.frames_rx > 0 && lossy.frames_rx < lossy.frames_tx);

    expect("every frame went to everybody, in the session", wrong_frames == 0);
    if (failures == 0) {
        fprintf(stderr, "PASS: test_rfc2889_broadcast\n");
    }
    return failures > 0 ? 1 : 0;
}
