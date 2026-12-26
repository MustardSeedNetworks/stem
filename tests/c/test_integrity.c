/*
 * test_integrity.c - changed bits are counted exactly, and a lost frame is never one of them
 *
 * The path here changes, drops, repeats and adds frames by number, so every figure of the trial
 * is known before it is read. Then what this computer dropped itself: it is no loss on the link,
 * and without its counters nothing is said about the link.
 */

#include <errno.h>

#include <arpa/inet.h>
#include <sys/stat.h>

#include "fake_clock.h"
#include "fake_platform.h"
#include "stem_integrity.h"

#define PAYLOAD 42
#define STAMP   18
#define NUMBER  6
#define TIME    10
#define PATTERN (PAYLOAD + 2 * STAMP)
#define EVERY   10
#define LOCAL   5001
#define REMOTE  3842

static int failures;

static void expect(const char *test, const char *what, uint64_t got, uint64_t want)
{
    if (got != want) {
        fprintf(stderr, "FAIL: %s: %s is %llu, want %llu\n", test, what, (unsigned long long)got,
                (unsigned long long)want);
        failures++;
    }
}

/* What the path does to one frame in ten */
typedef enum {
    NOTHING,
    FLIPS_THREE_BITS,
    CLEARS_THE_DATA,
    CHANGES_THE_NUMBER,
    CHANGES_THE_COPY,
    CHANGES_THE_TIME,
    CHANGES_THE_SIGNATURE,
    CHANGES_BOTH_NUMBERS,
    CUTS_FOUR_BYTES,
    DROPS,
    DROPS_AND_FLIPS,
    REPEATS,
    ADDS_OTHER_TRAFFIC,
    HOLDS_A_WARM_UP_FRAME, /* until the measured part, and changes both copies */
} fault_t;

static fault_t  fault;
static uint32_t tag_len;
static uint64_t acted;       /* Frames that the path did something to */
static uint64_t bits_put_in; /* Wrong ones, counted by the path */
static uint64_t own_drops;
static uint32_t warm_up_sec;
static bool     stalls; /* This computer, for 50 ms now and then */
static packet_t held;
/* The trial takes the count of drops when its measured part begins and when it ends. */
static bool measuring;

static uint32_t ones(const uint8_t *data, uint32_t len)
{
    uint32_t n = 0;
    for (uint32_t i = 0; i < len; i++) {
        n += (uint32_t)__builtin_popcount(data[i]);
    }
    return n;
}

static void flip(uint8_t *byte, uint8_t bits)
{
    *byte ^= bits;
    bits_put_in += (uint64_t)__builtin_popcount(bits);
}

static packet_t copied(const packet_t *pkt)
{
    packet_t copy = {.data = malloc(pkt->len), .len = pkt->len, .timestamp = pkt->timestamp + 1000};
    if (!copy.data) {
        abort();
    }
    memcpy(copy.data, pkt->data, pkt->len);
    return copy;
}

static void act(packet_t *pkt)
{
    uint8_t *frame = pkt->data + tag_len;
    acted++;
    switch (fault) {
    case FLIPS_THREE_BITS:
    case DROPS_AND_FLIPS:
        flip(&frame[PATTERN], 0x80);
        flip(&pkt->data[pkt->len - 1], 0x03);
        break;
    case CLEARS_THE_DATA:
        bits_put_in += ones(&frame[PATTERN], pkt->len - tag_len - PATTERN);
        memset(&frame[PATTERN], 0, pkt->len - tag_len - PATTERN);
        break;
    case CHANGES_THE_NUMBER:
        flip(&frame[PAYLOAD + NUMBER + 1], 0x11);
        break;
    case CHANGES_THE_COPY:
        flip(&frame[PAYLOAD + STAMP + NUMBER + 3], 0x01);
        break;
    case CHANGES_THE_TIME:
        flip(&frame[PAYLOAD + TIME + 7], 0x01);
        break;
    case CHANGES_THE_SIGNATURE:
        flip(&frame[PAYLOAD], 0x20);
        break;
    case CHANGES_BOTH_NUMBERS:
        frame[PAYLOAD + NUMBER + 1] ^= 0x11;
        frame[PAYLOAD + STAMP + NUMBER + 1] ^= 0x22;
        break;
    case CUTS_FOUR_BYTES:
        pkt->len -= 4;
        break;
    default:
        break;
    }
}

static void comes_back(packet_t pkt)
{
    fake_echoed[fake_echoed_count++] = pkt;
}

static int path_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    if (stalls && pkts[0].seq_num % (4 * EVERY) == 1) {
        usleep(50000);
    }
    for (int i = 0; i < count; i++) {
        if (fake_echoed_count + 2 > FAKE_ECHO_DEPTH) {
            return i;
        }
        const uint32_t place = pkts[i].seq_num % EVERY;
        if ((fault == DROPS && place == 3) || (fault == DROPS_AND_FLIPS && place == 4)) {
            continue;
        }
        if (fault == HOLDS_A_WARM_UP_FRAME && acted == 0) {
            held = copied(&pkts[i]);
            held.data[PATTERN] ^= 0xff;
            comes_back(copied(&held));
            acted++;
        } else if (held.data && measuring) {
            comes_back(held);
            held.data = NULL;
            acted++;
        }
        packet_t back = copied(&pkts[i]);
        if (fault == ADDS_OTHER_TRAFFIC && place == 3) {
            packet_t other = copied(&pkts[i]);
            other.data[PATTERN] ^= 0xff;
            const uint16_t port = htons(pkts[i].seq_num % (2 * EVERY) == 3 ? 443 : LOCAL);
            memcpy(other.data + 34, &port, sizeof(port));
            if (port == htons(LOCAL)) {
                other.data[23] = 6; /* TCP, between the same ports */
            }
            comes_back(other);
        } else if (place == 3 && fault != HOLDS_A_WARM_UP_FRAME) {
            act(&back);
            if (fault == REPEATS) {
                comes_back(copied(&back));
            }
        }
        comes_back(back);
    }
    return count;
}

static uint64_t path_own_drops(worker_ctx_t *wctx)
{
    (void)wctx;
    measuring = !measuring;
    return measuring ? 0 : own_drops;
}

static const struct platform_ops path_ops = {
    .name              = "path",
    .init              = fake_init,
    .cleanup           = fake_cleanup,
    .send_batch        = path_send,
    .recv_batch        = fake_recv,
    .release_batch     = fake_release,
    .get_tx_timestamp  = fake_timestamp,
    .get_rx_timestamp  = fake_timestamp,
    .take_kernel_drops = path_own_drops,
};

static integrity_result_t trial(const char *interface, fault_t what, uint32_t frame_size)
{
    rfc2544_ctx_t *ctx = fake_context(true);
    if (!ctx) {
        abort();
    }
    ctx->platform    = &path_ops;
    ctx->line_rate   = 10000000ULL;
    ctx->source_port = LOCAL;
    ctx->remote_port = REMOTE;
    snprintf(ctx->config.interface, sizeof(ctx->config.interface), "%s", interface);
    if (tag_len > 0 && rfc2544_set_vlan(ctx, 7, 0) < 0) {
        abort();
    }
    fault             = what;
    acted             = 0;
    bits_put_in       = 0;
    fake_echoed_count = 0;
    integrity_result_t result;
    const int          ret = run_integrity_trial(ctx, frame_size, 50.0, 1, warm_up_sec, &result);
    if (ret < 0 || result.sent < 50) {
        fprintf(stderr, "FAIL: a trial of %u bytes returned %d, sent %llu\n", frame_size, ret,
                (unsigned long long)result.sent);
        failures++;
    }
    rfc2544_cleanup(ctx);
    return result;
}

static uint64_t one_in_ten(uint64_t sent, uint64_t place)
{
    return (sent + EVERY - 1 - place) / EVERY;
}

/* Every frame arrives, and each wrong bit is counted, wherever in the frame it is. */
static void changed_bits(void)
{
    static const struct {
        const char *name;
        fault_t     fault;
        bool        changes;
    } cases[] = {
        {"an honest path", NOTHING, false},
        {"three bits of the data", FLIPS_THREE_BITS, true},
        {"all of the data", CLEARS_THE_DATA, true},
        {"the number", CHANGES_THE_NUMBER, true},
        {"the number's copy", CHANGES_THE_COPY, true},
        {"the time", CHANGES_THE_TIME, true},
        {"the signature", CHANGES_THE_SIGNATURE, true},
        {"a frame twice", REPEATS, false},
        {"other traffic", ADDS_OTHER_TRAFFIC, false},
    };
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        const integrity_result_t r = trial("lo", cases[i].fault, 512);
        expect(cases[i].name, "arrived", r.arrived, r.sent);
        expect(cases[i].name, "changed", r.changed, cases[i].changes ? acted : 0);
        expect(cases[i].name, "wrong bits", r.bits_wrong, bits_put_in);
        expect(cases[i].name, "bits compared", r.bits_compared, r.sent * (512 - 4 - PAYLOAD) * 8);
        expect(cases[i].name, "unreadable", r.unreadable, 0);
        expect(cases[i].name, "loss", r.loss, LOSS_NONE);
    }
}

/* It arrived and was changed, but which frame it was cannot be told. */
static void changed_beyond_reading(void)
{
    static const fault_t faults[] = {CHANGES_BOTH_NUMBERS, CUTS_FOUR_BYTES};
    for (size_t i = 0; i < 2; i++) {
        const char              *name = i == 0 ? "both numbers" : "cut short";
        const integrity_result_t r    = trial("lo", faults[i], 512);
        expect(name, "arrived", r.arrived, r.sent);
        expect(name, "unreadable", r.unreadable, acted);
        expect(name, "changed", r.changed, acted);
        expect(name, "wrong bits", r.bits_wrong, 0);
        expect(name, "missing", r.missing, 0);
    }
}

static void a_late_warm_up_frame(void)
{
    warm_up_sec                = 1;
    const integrity_result_t r = trial("lo", HOLDS_A_WARM_UP_FRAME, 512);
    warm_up_sec                = 0;
    expect("held from the warm-up", "held and let go", acted, 2);
    expect("held from the warm-up", "arrived", r.arrived, r.sent);
    expect("held from the warm-up", "changed", r.changed, 0);
}

static void sizes(void)
{
    static const uint32_t frame_sizes[] = {128, 1518, 9000};
    for (size_t i = 0; i < 6; i++) {
        tag_len                       = i < 3 ? 0 : 4;
        const uint32_t           size = frame_sizes[i % 3];
        const integrity_result_t r    = trial("lo", FLIPS_THREE_BITS, size);
        expect("a size", "arrived", r.arrived, r.sent);
        expect("a size", "wrong bits", r.bits_wrong, bits_put_in);
        expect("a size", "bits compared", r.bits_compared,
               r.sent * (size - 4 - PAYLOAD - tag_len) * 8);
    }
    tag_len                = 0;
    rfc2544_ctx_t     *ctx = fake_context(true);
    integrity_result_t r;
    expect("127 bytes", "refused", (uint64_t)-run_integrity_trial(ctx, 127, 1, 1, 0, &r), EINVAL);
    rfc2544_cleanup(ctx);
}

/* Dropped frames are missing, never wrong bits; and only what this computer cannot have dropped
 * itself was lost on the way. */
static void lost_frames(void)
{
    own_drops            = 0;
    integrity_result_t r = trial("lo", DROPS_AND_FLIPS, 512);
    expect("lost and changed", "missing", r.missing, one_in_ten(r.sent, 4));
    expect("lost and changed", "changed", r.changed, one_in_ten(r.sent, 3));
    expect("lost and changed", "wrong bits", r.bits_wrong, bits_put_in);

    r                      = trial("lo", DROPS, 512);
    const uint64_t dropped = one_in_ten(r.sent, 3);
    expect("lost", "missing", r.missing, dropped);
    expect("lost", "wrong bits", r.bits_wrong, 0);
    expect("lost", "verdict", r.loss, LOSS_ON_THE_WAY);
    expect("lost", "on the way", r.lost, dropped);
    expect("lost", "dropped here", r.dropped_here, 0);

    /* What it sends ahead of the rate afterwards is not what it dropped. */
    stalls = true;
    r      = trial("lo", DROPS, 512);
    stalls = false;
    expect("lost, with stalls", "on the way", r.lost, one_in_ten(r.sent, 3));

    own_drops = 2;
    r         = trial("lo", DROPS, 512);
    expect("two dropped here", "on the way", r.lost, r.missing - 2);
    expect("two dropped here", "verdict", r.loss, LOSS_ON_THE_WAY);

    own_drops = r.missing + 5;
    r         = trial("lo", DROPS, 512);
    expect("all dropped here", "on the way", r.lost, 0);
    expect("all dropped here", "verdict", r.loss, LOSS_PERHAPS_HERE);

    own_drops = KERNEL_DROPS_UNKNOWN;
    r         = trial("lo", DROPS, 512);
    expect("a socket that doesn't say", "missing", r.missing, one_in_ten(r.sent, 3));
    expect("a socket that doesn't say", "on the way", r.lost, 0);
    expect("a socket that doesn't say", "verdict", r.loss, LOSS_CANNOT_TELL);
    r = trial("lo", NOTHING, 512);
    expect("nothing lost, no counter", "verdict", r.loss, LOSS_NONE);

    own_drops = 0;
    r         = trial("none0", DROPS, 512);
    expect("a port without counters", "on the way", r.lost, 0);
    expect("a port without counters", "verdict", r.loss, LOSS_CANNOT_TELL);
}

static void drops_during_a_trial(void)
{
    const own_drops_t before = {true, 40}, after = {true, 47}, unknown = {false, 50};
    expect("a trial", "known", drops_between(before, after).known, true);
    expect("a trial", "dropped", drops_between(before, after).frames, 7);
    expect("no count before", "known", drops_between(unknown, after).known, false);
    expect("no count after", "known", drops_between(before, unknown).known, false);
    expect("a card set up again", "known", drops_between(after, before).known, false);
}

static void counters_by_name(void)
{
    static const struct {
        const char *name;
        bool        counts;
    } cases[] =
        {
            {"rx_missed_errors", true},   {"rx_out_of_buffer", true},
            {"rx_no_buffer_count", true}, {"rx_total_discard_pkts", true},
            {"InDroppedDma", true}, /* atlantic, whose queues have XdpDrop too */
            {"Queue[0] XdpDrop", false},  {"tx_dropped", false},
            {"InPackets", false},
        };
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        expect(cases[i].name, "counts", is_receive_drop_counter(cases[i].name), cases[i].counts);
    }
}

static void write_counter(const char *dir, const char *name, const char *text)
{
    char path[300];
    snprintf(path, sizeof(path), "%s/%s", dir, name);
    FILE *f = fopen(path, "w");
    if (!f || fputs(text, f) < 0 || fclose(f) != 0) {
        abort();
    }
}

static void counters_of_a_port(void)
{
    char root[] = "/tmp/stem-port-XXXXXX";
    char dir[256];
    if (!mkdtemp(root)) {
        abort();
    }
    snprintf(dir, sizeof(dir), "%s/p0", root);
    mkdir(dir, 0700);
    snprintf(dir, sizeof(dir), "%s/p0/statistics", root);
    mkdir(dir, 0700);
    write_counter(dir, "rx_missed_errors", "4\n");
    write_counter(dir, "rx_fifo_errors", "30\n");
    write_counter(dir, "rx_dropped", "200\n");
    expect("one counter is missing", "known", port_drops(root, "p0").known, false);
    write_counter(dir, "tx_dropped", "1000\n");
    expect("a virtual port", "known", port_drops(root, "p0").known, true);
    expect("a virtual port", "dropped", port_drops(root, "p0").frames, 1234);
    write_counter(dir, "rx_dropped", "\n");
    expect("an empty counter", "known", port_drops(root, "p0").known, false);
    write_counter(dir, "rx_dropped", "12x\n");
    expect("a counter that is no number", "known", port_drops(root, "p0").known, false);
    write_counter(dir, "rx_dropped", "0\n");
    /* The kernel shows 0 for what a driver doesn't count, and no driver answers for this one. */
    snprintf(dir, sizeof(dir), "%s/p0/device", root);
    mkdir(dir, 0700);
    expect("a card that doesn't say", "known", port_drops(root, "p0").known, false);
    expect("no such port", "known", port_drops(root, "p1").known, false);

    char command[64];
    snprintf(command, sizeof(command), "rm -r %s", root);
    if (system(command) != 0) {
        abort();
    }
}

int main(void)
{
    rfc2544_set_log_level(LOG_ERROR);
    changed_bits();
    changed_beyond_reading();
    a_late_warm_up_frame();
    sizes();
    lost_frames();
    drops_during_a_trial();
    counters_by_name();
    counters_of_a_port();
    if (failures > 0) {
        return EXIT_FAILURE;
    }
    printf("PASS: test_integrity\n");
    return EXIT_SUCCESS;
}
