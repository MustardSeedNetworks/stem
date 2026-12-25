/*
 * test_y1564_services.c - several Y.1564 services share one line, and each is measured
 * for itself
 *
 * The line carries one frame after another at its rate and holds the next ones at the
 * card. How long a frame waits there is what this computer adds to its delay: a few
 * frames when services fall due together, and more and more when they are sent faster
 * than the line carries them.
 */

#include <errno.h>
#include <math.h>

#include <arpa/inet.h>

/* Coarser than the default: a run is long, and its timing is in milliseconds. */
#define CLOCK_READ_NS 2000ULL
#include "fake_clock.h"
#include "fake_platform.h"

#define SLOW_LINE_BPS  20000000ULL
#define FAST_LINE_BPS  1000000000ULL /* Several frames fall due within one batch */
#define DURATION_SEC   4
#define DELAY_LIMIT_MS 100.0         /* No freeze reaches it */
#define SERVICES       3
#define FREEZE_NS      15000000ULL
#define FREEZE_GAP_NS  1000000ULL
#define QUEUE          8192
#define WIRE_GAP_BYTES 20 /* Preamble and inter-frame gap */
#define PAYLOAD_OFFSET 42

/* The services' frame sizes and how long the path takes for each, in ms. */
static const uint32_t sizes[SERVICES]    = {128, 512, 1518};
static const double   delay_ms[SERVICES] = {1.0, 3.0, 6.0};

/* The second service's sizes in the mixed case: three small frames to a large one. */
static const imix_config_t mix = {.entry_count = 2, .entries = {{128, 3}, {1518, 1}}};

typedef struct {
    const char *name;
    uint64_t    line_bps;        /* SLOW_LINE_BPS unless set */
    double      line_share;      /* What the CIRs take of the line together, 1 for all of it */
    double      parts[SERVICES]; /* Of that, each service; equal unless set */
    bool        mixed;           /* The second service sends two sizes in turn */
    unsigned    freezes;         /* This computer stops for FREEZE_NS, this many times in a row */
    bool        takes_part;      /* The card takes only part of every other batch */
    bool        twice;           /* The path returns every frame twice */
    unsigned    loses;           /* The path drops one in 20 frames of this service; 0 for none */
    /* Expected. */
    bool is_short; /* A frame the card did not take is not made up */
    bool makes_up;
} case_t;

static const case_t cases[] = {
    {.name = "undisturbed", .line_share = 0.5},
    {.name = "a small service beside large ones", .line_share = 0.9, .parts = {0.01, 0.29, 0.7}},
    {.name = "a service of two sizes", .line_share = 0.9, .mixed = true},
    {.name = "every frame back twice", .line_share = 0.5, .twice = true},
    {.name = "one service loses frames", .line_share = 0.5, .loses = 2},
    {.name       = "the card takes part of a batch",
     .line_bps   = FAST_LINE_BPS,
     .line_share = 0.5,
     .takes_part = true,
     .is_short   = true},
    {.name = "a stall, half the line free", .line_share = 0.5, .freezes = 1, .makes_up = true},
    {.name = "a stall, a tenth free", .line_share = 0.9, .freezes = 1, .makes_up = true},
    {.name = "the line full", .line_share = 1.0},
    {.name = "stalls, the line full", .line_share = 1.0, .freezes = 12, .is_short = true},
};

typedef struct {
    uint64_t sent, small, wrong_size, out_of_order;
    uint32_t next_seq;
} seen_t;

static const case_t *now_running;
static uint64_t      line_bps;
static bool          measuring;
static unsigned      freezes_left, batches, shared_cuts;
static uint64_t      freeze_at_ns, line_free_ns, longest_wait_ns;
static seen_t        seen[SERVICES];
static double        share[SERVICES]; /* Of the frames, by the rates asked for */
static double        most_off;        /* The most frames that a service was off its share */
static packet_t      in_flight[SERVICES][QUEUE];
static unsigned      head[SERVICES], tail[SERVICES];

/* A trial asks for the frames its socket dropped when its measurement starts, and again
 * when it ends. */
static uint64_t device_own_drops(worker_ctx_t *wctx)
{
    (void)wctx;
    measuring = !measuring;
    if (measuring) {
        memset(seen, 0, sizeof(seen));
        longest_wait_ns = 0;
        most_off        = 0;
        freezes_left    = now_running->freezes;
        freeze_at_ns    = clock_ns + SECOND_NS;
    }
    return 0;
}

static void return_frame(unsigned s, const packet_t *pkt, uint64_t at)
{
    uint8_t *copy = malloc(pkt->len);
    if (!copy || head[s] - tail[s] == QUEUE) {
        abort();
    }
    memcpy(copy, pkt->data, pkt->len);
    in_flight[s][head[s]++ % QUEUE] = (packet_t){.data = copy, .len = pkt->len, .timestamp = at};
}

/* The Y.1564 payload: signature, sequence number, timestamp, service. */
static void read_payload(const packet_t *pkt, uint32_t *seq, uint32_t *service)
{
    const uint8_t *payload = pkt->data + PAYLOAD_OFFSET + Y1564_SIG_LEN;
    memcpy(seq, payload, sizeof(*seq));
    memcpy(service, payload + sizeof(uint32_t) + sizeof(uint64_t), sizeof(*service));
    *seq     = ntohl(*seq);
    *service = ntohl(*service);
}

static int device_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    batches++;
    const int taken = now_running->takes_part && batches % 2 == 0 ? count / 2 : count;
    uint32_t  seq;
    uint32_t  service;
    if (measuring && taken > 0 && taken < count) {
        uint32_t refused;
        read_payload(&pkts[0], &seq, &service);
        read_payload(&pkts[count - 1], &seq, &refused);
        shared_cuts += service != refused;
    }
    for (int i = 0; i < taken; i++) {
        read_payload(&pkts[i], &seq, &service);
        if (service < 1 || service > SERVICES) {
            abort();
        }
        const unsigned s    = service - 1;
        const uint32_t size = pkts[i].len + RFC2544_FCS_SIZE;
        if (line_free_ns < clock_ns) {
            line_free_ns = clock_ns;
        }
        line_free_ns += (size + WIRE_GAP_BYTES) * 8 * SECOND_NS / line_bps;
        const uint64_t wait_ns = line_free_ns - clock_ns;
        if (measuring) {
            seen[s].sent++;
            const bool mixed = now_running->mixed && s == 1;
            seen[s].small += size == mix.entries[0].frame_size;
            seen[s].wrong_size +=
                mixed ? size != mix.entries[0].frame_size && size != mix.entries[1].frame_size
                      : size != sizes[s];
            seen[s].out_of_order += seq != seen[s].next_seq;
            seen[s].next_seq = seq + 1;
            longest_wait_ns  = wait_ns > longest_wait_ns ? wait_ns : longest_wait_ns;
        }
        if (measuring) {
            const uint64_t all = seen[0].sent + seen[1].sent + seen[2].sent;
            for (unsigned other = 0; other < SERVICES; other++) {
                const double off = (double)seen[other].sent - share[other] * (double)all;
                most_off         = fmax(most_off, fabs(off));
            }
        }
        if (now_running->loses == service && seq % 20 == 19) {
            continue;
        }
        const uint64_t back = line_free_ns + (uint64_t)(delay_ms[s] * 1e6);
        return_frame(s, &pkts[i], back);
        if (now_running->twice) {
            return_frame(s, &pkts[i], back);
        }
    }
    return taken;
}

static int device_recv(worker_ctx_t *wctx, packet_t *pkts, int max_count)
{
    (void)wctx;
    clock_ns += 5000;
    if (measuring && freezes_left > 0 && clock_ns >= freeze_at_ns) {
        clock_ns += FREEZE_NS;
        freezes_left--;
        freeze_at_ns = clock_ns + FREEZE_GAP_NS;
    }
    int n = 0;
    for (unsigned s = 0; s < SERVICES; s++) {
        for (; tail[s] != head[s] && n < max_count &&
               in_flight[s][tail[s] % QUEUE].timestamp <= clock_ns;
             tail[s]++) {
            /* As the kernel stamps it: when it came, not when it was read. */
            pkts[n++] = in_flight[s][tail[s] % QUEUE];
        }
    }
    return n;
}

static const struct platform_ops device_ops = {
    .name              = "device",
    .init              = fake_init,
    .cleanup           = fake_cleanup,
    .send_batch        = device_send,
    .recv_batch        = device_recv,
    .release_batch     = fake_release,
    .get_tx_timestamp  = fake_timestamp,
    .get_rx_timestamp  = fake_timestamp,
    .take_kernel_drops = device_own_drops,
};

/* What may wait at the card: one frame of each service, one more of the largest, and what
 * the pacer lets leave together. */
static uint64_t most_wait_ns(void)
{
    uint64_t bytes = sizes[SERVICES - 1] + WIRE_GAP_BYTES;
    for (unsigned s = 0; s < SERVICES; s++) {
        bytes += sizes[s] + WIRE_GAP_BYTES;
    }
    return bytes * 8 * SECOND_NS / line_bps + 50000;
}

static double size_of(const case_t *c, unsigned s)
{
    return c->mixed && s == 1 ? imix_mean_frame_size(&mix) : sizes[s];
}

/* Services with the same part of the line differ in their information rates. */
static double cir_of(const case_t *c, unsigned s)
{
    const double part = c->parts[s] > 0 ? c->parts[s] : 1.0 / SERVICES;
    const double size = size_of(c, s);
    return (double)line_bps / 1e6 * c->line_share * part * size / (size + WIRE_GAP_BYTES);
}

static void set_shares(const case_t *c)
{
    double all = 0;
    for (unsigned s = 0; s < SERVICES; s++) {
        share[s] = cir_of(c, s) / size_of(c, s);
        all += share[s];
    }
    for (unsigned s = 0; s < SERVICES; s++) {
        share[s] /= all;
    }
}

static unsigned check(const case_t *c, unsigned s, const y1564_perf_result_t *r)
{
    unsigned wrong = 0;
#define EXPECT(what)                                                                    \
    do {                                                                                \
        if (!(what)) {                                                                  \
            fprintf(stderr, "  %s, service %u: not true: %s\n", c->name, s + 1, #what); \
            wrong++;                                                                    \
        }                                                                               \
    } while (0)
    const double cir   = cir_of(c, s);
    const bool   loses = c->loses == s + 1;
    EXPECT(r->service_id == s + 1);
    EXPECT(fabs(r->target_rate_mbps - cir) < 1e-9);
    /* Each service is counted for itself, whatever the others do. */
    EXPECT(r->frames_tx > 0 && r->frames_tx == seen[s].sent);
    EXPECT(seen[s].wrong_size == 0);
    EXPECT(seen[s].out_of_order == 0);
    EXPECT(!c->mixed || s != 1 || fabs((double)seen[s].small - 0.75 * (double)seen[s].sent) <= 1.5);
    EXPECT(r->generator_limited == c->is_short);
    EXPECT(c->is_short || r->offered_rate_mbps >= 0.99 * cir);
    /* 10 of a stall's 15 ms can be made up. Without that, 0.37 % would be missing. */
    EXPECT(!c->makes_up || r->offered_rate_mbps >= 0.9975 * cir);
    EXPECT(r->offered_rate_mbps <= 1.01 * cir);
    EXPECT(loses ? fabs(r->flr_pct - 5.0) < 0.5 : r->frames_rx == r->frames_tx);
    EXPECT(r->service_pass == !loses);
    /* A stall may hold a stamped frame; without one the delay is the path's own, the
     * frame's time on the line and the wait at the card. */
    EXPECT(r->fd_min_ms >= delay_ms[s]);
    EXPECT(r->fd_max_ms <= delay_ms[s] + (double)most_wait_ns() / 1e6 + 0.1);
#undef EXPECT
    return wrong;
}

/* Refused before a frame is sent. */
static unsigned check_refused(void)
{
    static const case_t c     = {.name = "refused", .line_share = 1.0};
    unsigned            wrong = 0;
    now_running               = &c;
    line_bps                  = SLOW_LINE_BPS;
    batches                   = 0;
    rfc2544_ctx_t *ctx        = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform  = &device_ops;
    ctx->line_rate = line_bps;
    y1564_perf_result_t r[Y1564_MAX_SERVICES + 1];
    y1564_service_t     services[Y1564_MAX_SERVICES + 1] = {0};
    for (unsigned s = 0; s <= Y1564_MAX_SERVICES; s++) {
        services[s].service_id = s + 1;
        services[s].frame_size = 512;
        y1564_default_sla(&services[s].sla);
        services[s].sla.cir_mbps = 1.0;
    }
    wrong += y1564_perf_test(ctx, services, 0, 1, r) != -EINVAL;
    wrong += y1564_perf_test(ctx, services, Y1564_MAX_SERVICES + 1, 1, r) != -EINVAL;
    /* Each fits on the line alone. */
    services[0].sla.cir_mbps = services[1].sla.cir_mbps = 10.0;
    wrong += y1564_perf_test(ctx, services, 2, 1, r) != -ERANGE;
    services[1].sla.cir_mbps = 1.0;
    services[1].service_id   = 1;
    wrong += y1564_perf_test(ctx, services, 2, 1, r) != -EINVAL;
    wrong += batches != 0;
    rfc2544_cleanup(ctx);
    if (wrong > 0) {
        fprintf(stderr, "  %u of the plans that cannot run were not refused\n", wrong);
    }
    return wrong;
}

int main(void)
{
    unsigned failures = check_refused() > 0;
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        const case_t *c = &cases[i];
        now_running     = c;
        line_bps        = c->line_bps > 0 ? c->line_bps : SLOW_LINE_BPS;
        clock_ns        = SECOND_NS;
        line_free_ns    = 0;
        measuring       = false;
        freezes_left    = 0;
        batches         = 0;
        shared_cuts     = 0;
        set_shares(c);
        rfc2544_ctx_t *ctx = fake_context(true);
        if (!ctx) {
            abort();
        }
        ctx->platform  = &device_ops;
        ctx->line_rate = line_bps;

        y1564_service_t services[SERVICES] = {0};
        for (unsigned s = 0; s < SERVICES; s++) {
            services[s].service_id = s + 1;
            services[s].frame_size = sizes[s];
            if (c->mixed && s == 1) {
                services[s].emix = mix;
            }
            y1564_default_sla(&services[s].sla);
            services[s].sla.cir_mbps          = cir_of(c, s);
            services[s].sla.fd_threshold_ms   = DELAY_LIMIT_MS;
            services[s].sla.fdv_threshold_ms  = DELAY_LIMIT_MS;
            services[s].sla.flr_threshold_pct = 0.5;
        }
        y1564_perf_result_t r[SERVICES];
        const uint64_t      started = clock_ns;
        const int           ret     = y1564_perf_test(ctx, services, SERVICES, DURATION_SEC, r);
        unsigned            wrong   = ret != 0;
        for (unsigned s = 0; ret == 0 && s < SERVICES; s++) {
            wrong += check(c, s, &r[s]);
        }
        if (c->takes_part && shared_cuts == 0) {
            fprintf(stderr, "  %s: no cut batch held two services\n", c->name);
            wrong++;
        }
        /* Also when frames were refused: the next ones due are theirs. */
        if (most_off >= 1.0) {
            fprintf(stderr, "  %s: a service was %.2f frames off its share\n", c->name, most_off);
            wrong++;
        }
        /* All at once: one warm-up and one duration, not one after the other. */
        const double took_sec = (double)(clock_ns - started) / SECOND_NS;
        if (took_sec > 5 + DURATION_SEC + 1) {
            fprintf(stderr, "  %s: took %.1f s\n", c->name, took_sec);
            wrong++;
        }
        /* Catching up included, the services together never outrun the line. */
        if (longest_wait_ns > most_wait_ns()) {
            fprintf(stderr, "  %s: a frame waited %.2f ms at the card, more than %.2f\n", c->name,
                    (double)longest_wait_ns / 1e6, (double)most_wait_ns() / 1e6);
            wrong++;
        }
        fprintf(stderr,
                "%-32s ret %d, offered %.2f %.2f %.2f %% of the CIR, longest wait %.2f ms, %.2f "
                "frames off%s\n",
                c->name, ret, 100 * r[0].offered_rate_mbps / cir_of(c, 0),
                100 * r[1].offered_rate_mbps / cir_of(c, 1),
                100 * r[2].offered_rate_mbps / cir_of(c, 2), (double)longest_wait_ns / 1e6,
                most_off, wrong ? "   <- WRONG" : "");
        failures += wrong > 0;
        rfc2544_cleanup(ctx);
        for (unsigned s = 0; s < SERVICES; s++) {
            for (; tail[s] != head[s]; tail[s]++) {
                free(in_flight[s][tail[s] % QUEUE].data);
            }
        }
    }
    if (failures > 0) {
        fprintf(stderr, "FAIL: %u of the runs are wrong\n", failures);
        return 1;
    }
    fprintf(stderr, "PASS: test_y1564_services\n");
    return 0;
}
