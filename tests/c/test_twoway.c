/*
 * test_twoway.c - both ends of a test send at once, and each counts only the other's frames
 *
 * The path of the fake platform holds the other end: it builds its frames itself, byte by
 * byte, and sends them by the test's clock while the engine sends its own.
 */

#define CLOCK_READ_NS 1000ULL
#include <errno.h>
#include <math.h>

#include "fake_clock.h"
#include "fake_platform.h"
#include "stem_twoway.h"

#define TRIAL      7
#define FRAME_SIZE 512
#define PACKET_LEN (FRAME_SIZE - RFC2544_FCS_SIZE)
#define OWN_PORT   5001
#define PEER_PORT  40321
#define PAYLOAD    42
#define LINE_RATE  1000000000ULL
#define OWN_TAG    0x8100a064U /* VLAN 100, priority 5 */

static const uint8_t own_ip[4]      = {192, 0, 2, 1};
static const uint8_t peer_ip[4]     = {192, 0, 2, 2};
static const uint8_t stranger_ip[4] = {203, 0, 113, 9};
static const uint8_t peer_mac[6]    = {2, 0, 0, 0, 0, 9};
static const uint8_t signature[7]   = {'T', 'W', 'O', 'W', 'A', 'Y', ' '};
static const uint8_t key[16]        = "the session key";
static const uint8_t wrong_key[16]  = "another key";
#define HEARS 0x80U /* Beside the phase: the far end hears the test master */

/* What the other end and the path do in a case */
typedef struct {
    const char        *name;
    twoway_direction_t own;
    uint64_t           peer_every_ns;
    uint64_t           peer_late_ns; /* It begins this much after this end */
    uint32_t           lose_one_in;  /* Of its measured frames; 0 for none */
    uint32_t           repeat_one_in;
    uint32_t           peer_trial;
    const uint8_t     *peer_key;
    const uint8_t     *from_ip;
    bool               own_come_back; /* A device sends this end's frames back to it */
    uint32_t           refuse_one_in; /* Of this end's bursts, at its card */
    uint64_t           drops;         /* At this end's own socket */
    bool               want_heard;
    bool               want_overlapped;
} case_t;

static const case_t cases[] = {
    {"clean, up", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, key, peer_ip, false, 0, 0, true, true},
    {"clean, down", TWOWAY_DOWN, 40000, 0, 0, 0, TRIAL, key, peer_ip, false, 0, 0, true, true},
    {"1 % lost", TWOWAY_UP, 100000, 0, 100, 0, TRIAL, key, peer_ip, false, 0, 0, true, true},
    {"repeated", TWOWAY_UP, 100000, 0, 0, 10, TRIAL, key, peer_ip, false, 0, 0, true, true},
    {"repeats hide no loss", TWOWAY_UP, 100000, 0, 10, 10, TRIAL, key, peer_ip, false, 0, 0, true,
     true},
    {"own frames come back", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, key, peer_ip, true, 0, 0, true,
     true},
    {"another key", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, wrong_key, peer_ip, false, 0, 0, false,
     false},
    {"an earlier trial", TWOWAY_UP, 100000, 0, 0, 0, TRIAL - 1, key, peer_ip, false, 0, 0, false,
     false},
    {"a stranger", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, key, stranger_ip, false, 0, 0, false, false},
    {"a little late", TWOWAY_UP, 100000, 300000000, 0, 0, TRIAL, key, peer_ip, false, 0, 0, true,
     true},
    {"too late", TWOWAY_UP, 100000, 1500000000, 0, 0, TRIAL, key, peer_ip, false, 0, 0, true,
     false},
    {"a far end that hears nobody", TWOWAY_DOWN, 100000, 0, 0, 0, TRIAL, wrong_key, peer_ip, false,
     0, 0, false, false},
    {"card refuses", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, key, peer_ip, false, 4, 0, true, true},
    {"socket drops", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, key, peer_ip, false, 0, 25, true, true},
    {"socket drops not known", TWOWAY_UP, 100000, 0, 0, 0, TRIAL, key, peer_ip, false, 0,
     KERNEL_DROPS_UNKNOWN, true, true},
};

/* What the path does with the other end's measured frames beside a case */
typedef struct {
    const char *name;
    double      slower;        /* It delivers this much more slowly than they are sent */
    uint64_t    odd_late_ns;   /* Every other frame waits this long */
    uint64_t    lose_from_ns;  /* Those sent from here on */
    uint64_t    lose_until_ns; /* ... to here are lost */
    double      grows_ms;      /* ... in each twentieth of the second */
    double      within_ms;
} delay_case_t;

/* Of frames that wait 30 ms every other time, fewer wait in the first 30 ms. A twentieth that has
 * frames in one half only is off by half of what it grows. The last one would have only frames that
 * did not wait. */
static const delay_case_t delay_cases[] = {
    {"a steady path", 0, 0, 0, 0, 0, 0.2},
    {"a path that is 5 % too slow", 0.05, 0, 0, 0, 2.5, 2.4},
    {"one that catches up", -0.05, 0, 0, 0, -2.5, 2.4},
    {"jitter", 0, 30000000, 0, 0, 0, 4},
    {"5 % too slow, with jitter", 0.05, 30000000, 950000000, SECOND_NS, 2.5, 6},
    {"the first frames lost", 0.05, 0, 0, 80000000, 2.5, 2.4},
    {"the last frames lost", 0.05, 0, 950000000, SECOND_NS, 2.5, 2.4},
    {"all but two twentieths lost", 0.05, 0, 0, 900000000, 2.5, 2.4},
};

static const delay_case_t *delays = &delay_cases[0];
static const case_t       *now_running;
static uint64_t            peer_began_ns;
static uint64_t            peer_next_ns;
static uint64_t            peer_sent; /* Measured frames, those the path lost among them */
static uint64_t            path_lost;
static uint64_t            path_repeated;
static uint64_t            own_measured;
static uint64_t            own_before;
static uint64_t            own_after;
static uint64_t            own_returned;
static uint64_t            own_badly_built;
static uint64_t            own_measured_ns; /* When the measured part began */
static uint64_t            own_hears;       /* Own frames that say that they are answered */
static uint64_t            peer_hears;      /* The other end's, while this end still sent */
static bool                peer_never_ends;
static uint32_t            bursts;
static bool                drops_told;
static int                 failures;

static void expect(const char *what, uint64_t got, uint64_t want)
{
    if (got != want) {
        fprintf(stderr, "FAIL: %s, %s: %llu, want %llu\n",
                now_running ? now_running->name : "way back", what, (unsigned long long)got,
                (unsigned long long)want);
        failures++;
    }
}

static void put_big_endian(uint8_t *at, uint64_t value, int len)
{
    for (int i = len - 1; i >= 0; i--, value >>= 8) {
        at[i] = (uint8_t)value;
    }
}

static uint64_t big_endian(const uint8_t *at, int len)
{
    uint64_t value = 0;
    for (int i = 0; i < len; i++) {
        value = value << 8 | at[i];
    }
    return value;
}

static void put_mark(uint8_t *payload, twoway_direction_t direction, const uint8_t *with)
{
    const stem_broadcast_key_t  k = stem_broadcast_key(with);
    const stem_broadcast_tags_t t = stem_broadcast_tags(&k, payload + 7);
    stem_put_tag(payload + 19, direction == TWOWAY_UP ? t.frame : t.answer);
}

/* A frame of the other end: signature, number, time of sending, trial and phase, mark. The time is
 * in tenths of a millisecond since the measured part began. */
static void build_sent(uint8_t *f, const uint8_t *from, twoway_direction_t direction,
                       uint32_t number, uint64_t sent, uint32_t trial, uint8_t phase,
                       const uint8_t *with)
{
    memset(f, 0, PACKET_LEN);
    memcpy(f + 6, peer_mac, sizeof(peer_mac));
    put_big_endian(f + 12, 0x0800, 2);
    f[14] = 0x45;
    f[23] = 17;
    memcpy(f + 26, from, 4);
    memcpy(f + 30, own_ip, 4);
    put_big_endian(f + 34, PEER_PORT, 2);
    put_big_endian(f + 36, OWN_PORT, 2);
    memcpy(f + PAYLOAD, signature, sizeof(signature));
    put_big_endian(f + PAYLOAD + 7, number, 4);
    put_big_endian(f + PAYLOAD + 11, sent << 40 | (uint64_t)trial << 8 | phase, 8);
    put_mark(f + PAYLOAD, direction, with);
}

static void build(uint8_t *f, const uint8_t *from, twoway_direction_t direction, uint32_t number,
                  uint32_t trial, uint8_t phase, const uint8_t *with)
{
    build_sent(f, from, direction, number, 0, trial, phase, with);
}

static void arrive(const uint8_t *frame, uint32_t len, vlan_tag_t tag)
{
    uint8_t *copy = malloc(len);
    if (!copy || fake_echoed_count == FAKE_ECHO_DEPTH) {
        abort();
    }
    memcpy(copy, frame, len);
    fake_echoed[fake_echoed_count++] = (packet_t){.data = copy, .len = len, .vlan_tag = tag};
}

static bool one_in(uint32_t n, uint64_t number)
{
    return n > 0 && number % n == n - 1;
}

/* The frames of the other end that are due, 1 s before, 1 s measured and 1 s after. */
static void peer_sends(void)
{
    const case_t *c = now_running;
    while (peer_next_ns <= clock_ns && fake_echoed_count + 2 <= FAKE_ECHO_DEPTH) {
        static uint32_t number;
        const uint64_t  since = peer_next_ns - peer_began_ns;
        const bool      sends = since + c->peer_late_ns < 3 * SECOND_NS; /* This end, still */
        uint8_t         phase = (uint8_t)(since / SECOND_NS);
        if (phase > 2) {
            if (!peer_never_ends) {
                return;
            }
            phase = 2;
        }
        number = since % SECOND_NS == 0 ? 0 : number + 1;
        peer_next_ns += c->peer_every_ns;
        uint8_t    frame[PACKET_LEN];
        const bool hears    = c->own == TWOWAY_UP && number % 2 == 1;
        const bool measured = phase == 1;
        /* It comes now, so what the path adds is how much earlier it was sent. */
        uint64_t sent_ns =
            measured ? (uint64_t)((double)(since % SECOND_NS) / (1 + delays->slower)) : 0;
        if (number % 2 == 1 && sent_ns > delays->odd_late_ns) {
            sent_ns -= delays->odd_late_ns;
        }
        build_sent(frame, c->from_ip, c->own == TWOWAY_UP ? TWOWAY_DOWN : TWOWAY_UP, number,
                   sent_ns / 100000, c->peer_trial, phase | (hears ? HEARS : 0), c->peer_key);
        peer_sent += measured;
        if (measured && (one_in(c->lose_one_in, number) ||
                         (sent_ns >= delays->lose_from_ns && sent_ns < delays->lose_until_ns))) {
            path_lost++;
            continue;
        }
        arrive(frame, sizeof(frame), 0);
        peer_hears += hears && sends;
        if (measured && one_in(c->repeat_one_in, number + 1)) {
            path_repeated++;
            peer_hears += hears && sends;
            arrive(frame, sizeof(frame), 0);
        }
    }
}

/* A device that answers every frame changes the addresses round and nothing else. */
static void send_back(const uint8_t *sent)
{
    uint8_t frame[PACKET_LEN];
    memcpy(frame, sent, sizeof(frame));
    memcpy(frame + 26, sent + 30, 4);
    memcpy(frame + 30, sent + 26, 4);
    memcpy(frame + 34, sent + 36, 2);
    memcpy(frame + 36, sent + 34, 2);
    arrive(frame, sizeof(frame), 0);
    own_returned++;
}

static void check_own(const uint8_t *f, uint32_t len)
{
    uint8_t marked[PACKET_LEN];
    memcpy(marked, f, sizeof(marked));
    put_mark(marked + PAYLOAD, now_running->own, key);
    const uint64_t rest  = big_endian(f + PAYLOAD + 11, 8);
    const uint8_t  phase = (uint8_t)rest & (HEARS - 1);
    /* The time that a frame carries is the one it goes out at, to 1 ms. */
    const uint64_t sent = (rest >> 40) * 100000;
    if (phase == 1 && own_measured == 0) {
        /* The first one waits for the other end. */
        own_measured_ns = clock_ns - (now_running->peer_late_ns > 0 ? sent : 0);
    }
    const uint64_t now = phase == 1 ? clock_ns - own_measured_ns : 0;
    if (len != PACKET_LEN || memcmp(f, peer_mac, 6) != 0 || memcmp(f + 26, own_ip, 4) != 0 ||
        memcmp(f + 30, peer_ip, 4) != 0 || big_endian(f + 34, 2) != OWN_PORT ||
        big_endian(f + 36, 2) != PEER_PORT ||
        memcmp(f + PAYLOAD, signature, sizeof(signature)) != 0 || (uint32_t)(rest >> 8) != TRIAL ||
        phase > 2 || sent > now + 1000000 || now > sent + 1000000 ||
        memcmp(marked, f, sizeof(marked)) != 0 ||
        (phase == 1 && big_endian(f + PAYLOAD + 7, 4) != own_measured)) {
        own_badly_built++;
    }
    own_hears += (rest & HEARS) != 0;
    own_before += phase == 0;
    own_measured += phase == 1;
    own_after += phase == 2;
}

static int path_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    if (one_in(now_running->refuse_one_in, bursts++)) {
        return 0;
    }
    for (int i = 0; i < count; i++) {
        check_own(pkts[i].data, pkts[i].len);
        if (now_running->own_come_back && fake_echoed_count < FAKE_ECHO_DEPTH) {
            send_back(pkts[i].data);
        }
    }
    return count;
}

static int path_recv(worker_ctx_t *wctx, packet_t *pkts, int most)
{
    if (now_running) {
        peer_sends();
    }
    return fake_recv(wctx, pkts, most);
}

/* The socket had dropped frames before the trial too, which are not the trial's. */
static uint64_t path_drops(worker_ctx_t *wctx)
{
    (void)wctx;
    const bool before = !drops_told;
    drops_told        = true;
    return before ? 1000 : now_running->drops;
}

static const struct platform_ops path_ops = {
    .name              = "path",
    .init              = fake_init,
    .cleanup           = fake_cleanup,
    .send_batch        = path_send,
    .recv_batch        = path_recv,
    .release_batch     = fake_release,
    .get_tx_timestamp  = fake_timestamp,
    .get_rx_timestamp  = fake_timestamp,
    .take_kernel_drops = path_drops,
};

/* The mean delays are as the path of now makes them. Only their differences say anything. */
static void expect_course(const char *what, const twoway_outcome_t *out, bool heard)
{
    const uint64_t part_ns = SECOND_NS / TWOWAY_DELAY_PARTS;
    int            first   = -1;
    for (int i = 0; i < TWOWAY_DELAY_PARTS; i++) {
        const uint64_t from = (uint64_t)i * part_ns;
        const bool lost = from >= delays->lose_from_ns && from + part_ns <= delays->lose_until_ns;
        const twoway_delay_t *part = &out->delays[i];
        expect(what, part->frames > 0, heard && !lost);
        if (part->frames == 0) {
            continue;
        }
        if (first < 0) {
            first = i;
        }
        const double grown = (part->mean_ns - out->delays[first].mean_ns) / 1e6;
        expect(what, fabs(grown - (i - first) * delays->grows_ms) > delays->within_ms, 0);
    }
}

static void run(rfc2544_ctx_t *ctx, const case_t *c)
{
    now_running   = c;
    peer_began_ns = clock_ns + c->peer_late_ns;
    peer_next_ns  = peer_began_ns;
    peer_sent = path_lost = path_repeated = own_measured = own_before = own_after = own_returned =
        own_badly_built = own_hears = peer_hears = 0;
    bursts                                       = 0;
    drops_told                                   = false;

    const twoway_trial_t trial = {
        .sends        = c->own,
        .number       = TRIAL,
        .frame_size   = FRAME_SIZE,
        .rate_pct     = 2.0,
        .warmup_sec   = 1,
        .measured_sec = 1,
    };
    twoway_outcome_t out;
    expect("result", (uint64_t)-twoway_run_trial(ctx, &trial, &out), 0);

    /* A test master that hears nobody holds its frames back after the warm-up. */
    const bool silent = c->own == TWOWAY_UP && !c->want_heard;
    /* 2 % of 1 Gbit/s: 20 Mbit/s of frames that take 532 bytes of the line each */
    const uint64_t due = 4699;
    /* The time the measured part was open, however late its last frame went out: a paired test
     * master refuses counts of less than was planned. */
    expect("measured part whole", out.sent_sec >= trial.measured_sec && out.sent_sec < 1.01, 1);
    expect("own frames badly built", own_badly_built, 0);
    expect("own frames sent", out.frames_sent, own_measured);
    /* The other end needs this load before and after, however late it began. */
    expect("own load before", own_before + 5 >= own_measured, 1);
    expect("own load after", own_after + 5 >= own_measured && (own_after > 0) == !silent, 1);
    expect("own frames due",
           silent ? out.frames_sent == 0
                  : out.frames_sent + out.frames_not_sent + 5 >= due &&
                        out.frames_sent + out.frames_not_sent <= due + 5,
           1);
    expect("own frames not sent", out.frames_not_sent > due / 8,
           c->refuse_one_in > 0 || (c->want_heard && !c->want_overlapped));
    expect("heard", out.heard, c->want_heard);
    expect("overlapped", out.overlapped, c->want_overlapped);
    expect("the other end sent", peer_sent, SECOND_NS / c->peer_every_ns);
    expect("received", out.frames_received, c->want_heard ? peer_sent - path_lost : 0);
    expect("duplicates", out.duplicates, path_repeated);
    expect("foreign", c->peer_key == key ? out.foreign : out.foreign > 0,
           c->peer_key == key ? own_returned : 1);
    expect("receive drops", out.receive_drops, c->drops);
    /* A frame that comes "too late" was still sent at a time of its own. */
    expect_course("the delay", &out, c->want_heard);

    twoway_progress_t progress;
    twoway_progress(ctx, &progress);
    expect("bytes told", progress.bytes_sent, (own_before + own_measured + own_after) * FRAME_SIZE);
    expect("frames heard told", progress.frames_heard >= out.frames_received + out.duplicates, 1);
    expect("none heard", progress.frames_heard > 0, c->want_heard);
    expect("frames that say they hear", progress.frames_answering, c->want_heard ? peer_hears : 0);
    /* A far end says so for half a second after the last frame, and a test master never does. */
    const uint64_t own  = own_before + own_measured + own_after;
    const uint64_t want = c->own == TWOWAY_UP ? 0 : c->want_heard ? own : own_before / 2;
    expect("own frames that say it", own_hears + 5 >= want && own_hears <= want + 5, 1);
}

/* Marked as the master's, but altered on the way: where they lead, nobody or everybody is. */
static void check_ways_that_lead_nowhere(rfc2544_ctx_t *ctx)
{
    static const struct {
        const char *name;
        uint8_t     at;
        uint8_t     bytes[6];
        uint8_t     count;
        vlan_tag_t  tag;
    } altered[] = {
        {"from everybody", 6, {0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, 6, 0},
        {"from a group", 6, {1, 0, 0x5e, 0, 0, 1}, 6, 0},
        {"from nobody", 6, {0}, 6, 0},
        {"from port 0", 34, {0}, 2, 0},
        {"on VLAN 4095", 6, {2, 0, 0, 0, 0, 9}, 6, 0x81000fffU},
    };
    for (size_t i = 0; i < sizeof(altered) / sizeof(altered[0]); i++) {
        uint8_t frame[PACKET_LEN];
        build(frame, peer_ip, TWOWAY_UP, 0, TRIAL, 0, key);
        memcpy(frame + altered[i].at, altered[i].bytes, altered[i].count);
        arrive(frame, sizeof(frame), altered[i].tag);
        expect(altered[i].name, (uint64_t)-twoway_await_master(ctx, TRIAL, 50), ETIMEDOUT);
    }
    expect("port still unchanged", ctx->remote_port, 1);
}

static void check_way_back(rfc2544_ctx_t *ctx)
{
    now_running             = NULL;
    const uint8_t nobody[6] = {0};
    uint8_t       frame[PACKET_LEN];
    expect("peer set", (uint64_t)rfc2544_set_peer(ctx, nobody, own_ip, peer_ip, OWN_PORT, 1), 0);

    const uint64_t began = clock_ns;
    expect("nothing came", (uint64_t)-twoway_await_master(ctx, TRIAL, 50), ETIMEDOUT);
    expect("ms waited", (clock_ns - began) / 1000000, 50);
    build(frame, stranger_ip, TWOWAY_UP, 0, TRIAL, 0, key);
    arrive(frame, sizeof(frame), 0);
    build(frame, peer_ip, TWOWAY_UP, 0, TRIAL, 0, wrong_key);
    arrive(frame, sizeof(frame), 0);
    build(frame, peer_ip, TWOWAY_DOWN, 0, TRIAL, 0, key);
    arrive(frame, sizeof(frame), 0);
    build(frame, peer_ip, TWOWAY_UP, 0, TRIAL - 1, 0, key);
    arrive(frame, sizeof(frame), 0);
    for (uint8_t phase = 1; phase <= 3; phase++) {
        build(frame, peer_ip, TWOWAY_UP, 0, TRIAL, phase, key);
        arrive(frame, sizeof(frame), 0);
    }
    expect("only others came", (uint64_t)-twoway_await_master(ctx, TRIAL, 50), ETIMEDOUT);
    expect("port unchanged", ctx->remote_port, 1);
    check_ways_that_lead_nowhere(ctx);

    build(frame, peer_ip, TWOWAY_UP, 0, TRIAL, 0, key);
    arrive(frame, sizeof(frame), OWN_TAG);
    expect("the master came", (uint64_t)-twoway_await_master(ctx, TRIAL, 50), 0);
    expect("its MAC address", (uint64_t)memcmp(ctx->way.remote_mac, peer_mac, 6), 0);
    expect("its port", ctx->remote_port, PEER_PORT);
    expect("its tag", ctx->way.vlan_tag, OWN_TAG);

    uint8_t tagged[PACKET_LEN + VLAN_HDR_LEN];
    memcpy(tagged + VLAN_HDR_LEN, frame, sizeof(frame));
    vlan_put_tag(tagged, OWN_TAG);
    arrive(tagged, sizeof(tagged), OWN_TAG);
    expect("two tags", (uint64_t)-twoway_await_master(ctx, TRIAL, 50), EPROTONOSUPPORT);
}

/* A frame every two seconds: no phase waits for one that is due after its end. */
static void check_low_rate(rfc2544_ctx_t *ctx, twoway_direction_t own)
{
    const case_t low = {.name          = "less than a frame a second",
                        .own           = own,
                        .peer_every_ns = 100000,
                        .peer_trial    = TRIAL,
                        .peer_key      = key,
                        .from_ip       = peer_ip};
    now_running      = &low;
    peer_began_ns = peer_next_ns = clock_ns;
    own_measured = own_before = own_after = 0;
    const twoway_trial_t trial            = {
                   .sends        = own,
                   .number       = TRIAL,
                   .frame_size   = FRAME_SIZE,
                   .rate_pct     = 50.0 * (FRAME_SIZE + 20) * 8 / LINE_RATE,
                   .warmup_sec   = 1,
                   .measured_sec = 1,
    };
    twoway_outcome_t out;
    const uint64_t   began = clock_ns;
    expect("result", (uint64_t)-twoway_run_trial(ctx, &trial, &out), 0);
    expect("tenths of a second", (clock_ns - began) / (SECOND_NS / 10), 50);
    expect("measured part whole", out.sent_sec >= trial.measured_sec && out.sent_sec < 1.01, 1);
    expect("frames before", own_before, 1);
    expect("frames measured", own_measured, 1);
    expect("frames after", own_after, 1);
    now_running = &cases[0];
}

static void check_delays(rfc2544_ctx_t *ctx)
{
    now_running                = &cases[0];
    const twoway_trial_t trial = {TWOWAY_UP, TRIAL, FRAME_SIZE, 2.0, 1, 1};
    for (size_t i = 0; i < sizeof(delay_cases) / sizeof(delay_cases[0]); i++) {
        twoway_outcome_t out;
        delays        = &delay_cases[i];
        peer_began_ns = peer_next_ns = clock_ns;
        expect(delays->name, (uint64_t)-twoway_run_trial(ctx, &trial, &out), 0);
        expect_course(delays->name, &out, true);
    }
    delays = &delay_cases[0];
}

/* The other end's frames were in a queue for so long that all of them come after this end's own.
 * Those of the first two seconds count, and this end waits for the last ones, within a bound. */
static void check_long_queue(rfc2544_ctx_t *ctx, bool never_ends, uint64_t want_tenths)
{
    static const case_t late = {.name          = "a long queue",
                                .own           = TWOWAY_UP,
                                .peer_every_ns = 100000,
                                .peer_trial    = TRIAL,
                                .peer_key      = key,
                                .from_ip       = peer_ip};
    now_running              = &late;
    peer_never_ends          = never_ends;
    peer_began_ns = peer_next_ns = clock_ns + 7 * SECOND_NS / 2;
    peer_sent                    = 0;
    const twoway_trial_t trial   = {TWOWAY_UP, TRIAL, FRAME_SIZE, 2.0, 1, 1};
    twoway_outcome_t     out;
    twoway_progress_t    progress;
    const uint64_t       began = clock_ns;
    expect("result", (uint64_t)-twoway_run_trial(ctx, &trial, &out), 0);
    /* The last frame comes just before its half second is full. */
    expect("tenths of a second", (clock_ns - began + SECOND_NS / 20) / (SECOND_NS / 10),
           want_tenths);
    expect("received", (out.frames_received + 50) / 100, 50);
    expect("of", peer_sent, 10000);
    expect("overlapped", out.overlapped, false);
    /* What they say of this end is long past. */
    twoway_progress(ctx, &progress);
    expect("frames that say they hear", progress.frames_answering, 0);
    peer_never_ends = false;
    now_running     = &cases[0];
}

/* The descriptor of a socket that may still feed a card from memory stops nothing. */
static void check_far_end_refusals(rfc2544_ctx_t *ctx)
{
    twoway_far_end_t far_end = {.port = OWN_PORT, .line_rate_bps = LINE_RATE};
    expect("a path already open", (uint64_t)-twoway_open_far_end(ctx, &far_end), EINVAL);
    expect("no packet socket to cut", (uint64_t)-twoway_cut_off(ctx, STDERR_FILENO), ENOTSUP);

    rfc2544_ctx_t *fresh = NULL;
    expect("another context", (uint64_t)-rfc2544_init(&fresh, "lo"), 0);
    expect("nothing to cut", (uint64_t)-twoway_cut_off(fresh, STDERR_FILENO), ENOTSUP);
    expect("nothing to wait on", (uint64_t)-twoway_await_master(fresh, TRIAL, 50), EINVAL);
    far_end.port = 0;
    expect("no port", (uint64_t)-twoway_open_far_end(fresh, &far_end), EINVAL);
    far_end.port          = OWN_PORT;
    far_end.line_rate_bps = 0;
    expect("no link speed", (uint64_t)-twoway_open_far_end(fresh, &far_end), EINVAL);
    rfc2544_cleanup(fresh);
}

static void check_refusals(rfc2544_ctx_t *ctx)
{
    now_running               = &cases[0];
    const twoway_trial_t good = {TWOWAY_UP, TRIAL, FRAME_SIZE, 2.0, 1, 1};
    twoway_outcome_t     out;
    twoway_trial_t       bad = good;
    bad.rate_pct             = 0;
    expect("no rate", (uint64_t)-twoway_run_trial(ctx, &bad, &out), EINVAL);
    bad.rate_pct = 100.1;
    expect("above the link", (uint64_t)-twoway_run_trial(ctx, &bad, &out), EINVAL);
    bad            = good;
    bad.warmup_sec = 0;
    expect("no warm-up", (uint64_t)-twoway_run_trial(ctx, &bad, &out), EINVAL);
    bad            = good;
    bad.frame_size = 64;
    expect("no room for the mark", (uint64_t)-twoway_run_trial(ctx, &bad, &out), EINVAL);
    ctx->line_rate = 0;
    expect("link speed unknown", (uint64_t)-twoway_run_trial(ctx, &good, &out), EINVAL);
    ctx->line_rate        = LINE_RATE;
    ctx->cancel_requested = true;
    expect("stopped", (uint64_t)-twoway_run_trial(ctx, &good, &out), ECANCELED);
    expect("stopped waiting", (uint64_t)-twoway_await_master(ctx, TRIAL, 50), ECANCELED);
}

int main(void)
{
    rfc2544_ctx_t *ctx = fake_context(false);
    if (!ctx) {
        return 1;
    }
    ctx->platform      = &path_ops;
    ctx->line_rate     = LINE_RATE;
    ctx->broadcast_key = stem_broadcast_key(key);

    check_way_back(ctx);
    expect("peer set",
           (uint64_t)rfc2544_set_peer(ctx, peer_mac, own_ip, peer_ip, OWN_PORT, PEER_PORT), 0);
    ctx->way.vlan_tag = 0;
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        run(ctx, &cases[i]);
    }
    check_low_rate(ctx, TWOWAY_UP);
    check_low_rate(ctx, TWOWAY_DOWN);
    check_delays(ctx);
    check_long_queue(ctx, false, 70);
    check_long_queue(ctx, true, 90);
    check_far_end_refusals(ctx);
    check_refusals(ctx);
    rfc2544_cleanup(ctx);
    if (failures == 0) {
        fprintf(stderr, "PASS: test_twoway\n");
    }
    return failures == 0 ? 0 : 1;
}
