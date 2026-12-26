/*
 * test_integrity.c - changed bits are counted exactly, and a lost frame is never one of them
 *
 * The path here changes, drops, repeats and adds frames by number, so every figure of the trial
 * is known before it is read. Then what this computer dropped itself: it is no loss on the link,
 * and without its counters nothing is said about the link.
 */

#include <errno.h>

#include <arpa/inet.h>
#include <linux/ethtool.h>
#include <linux/sockios.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <sys/wait.h>

#include <net/if.h>
#include <unistd.h>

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
    CHANGES_BOTH_ALIKE,
    CHANGES_BOTH_HIGH_BITS,
    CUTS_FOUR_BYTES,
    DROPS,
    DROPS_AND_FLIPS,
    REPEATS,
    ADDS_OTHER_TRAFFIC,
    CHANGES_ONE_BIT,      /* of a number, and later frames come back twice or not at all */
    HOLDS_WARM_UP_FRAMES, /* until the measured part, two of them changed */
} fault_t;

static fault_t  fault;
static uint32_t tag_len;
static uint64_t acted;       /* Frames that the path did something to */
static uint64_t bits_put_in; /* Wrong ones, counted by the path */
static uint64_t own_drops;
static uint32_t warm_up_sec;
static uint32_t changed_bit; /* Of the first number, or from 32 on of the second */
static bool     twice;       /* What the path changed comes back twice */
static uint64_t line_rate = 10000000;
static bool     stalls;      /* This computer, for 50 ms now and then */
static packet_t held[3];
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
    case CHANGES_ONE_BIT:
        flip(&frame[PAYLOAD + (changed_bit / 32) * STAMP + NUMBER + 3 - changed_bit % 32 / 8],
             (uint8_t)(1U << changed_bit % 8));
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
    case CHANGES_BOTH_ALIKE:
        frame[PAYLOAD + NUMBER] ^= 0x80;
        frame[PAYLOAD + STAMP + NUMBER] ^= 0x80;
        break;
    case CHANGES_BOTH_HIGH_BITS: /* The pattern fits both numbers, and the trial neither. */
        flip(&frame[PAYLOAD + NUMBER], 0x80);
        flip(&frame[PAYLOAD + STAMP + NUMBER], 0x40);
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
        if ((fault == DROPS && place == 3) || (fault == DROPS_AND_FLIPS && place == 4) ||
            (fault == CHANGES_ONE_BIT && place == 5)) {
            continue;
        }
        if (fault == HOLDS_WARM_UP_FRAMES && !measuring && acted < 3) {
            packet_t *late = &held[acted];
            *late          = copied(&pkts[i]);
            if (acted == 1) {
                late->data[PATTERN] ^= 0xff;
            } else if (acted == 2) {
                late->data[PAYLOAD + NUMBER] ^= 0x80;
            }
            comes_back(copied(late));
            acted++;
        }
        for (size_t n = 0; measuring && n < 3; n++) {
            if (held[n].data) {
                comes_back(held[n]);
                held[n].data = NULL;
                acted++;
            }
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
        } else if (place == 3 && fault != HOLDS_WARM_UP_FRAMES) {
            act(&back);
            if (fault == REPEATS || twice) {
                comes_back(copied(&back));
            }
        } else if ((fault == CHANGES_ONE_BIT || fault == CHANGES_BOTH_HIGH_BITS) && place == 4) {
            comes_back(copied(&back));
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
    ctx->line_rate   = line_rate;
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
        expect(cases[i].name, "duplicates", r.duplicates, cases[i].fault == REPEATS ? acted : 0);
        expect(cases[i].name, "loss", r.loss, LOSS_NONE);
    }
}

/* It arrived and was changed, but which frame it was cannot be told. */
static void changed_beyond_reading(void)
{
    static const struct {
        const char *name;
        fault_t     fault;
    } cases[] = {
        {"both numbers", CHANGES_BOTH_NUMBERS},
        {"both numbers alike", CHANGES_BOTH_ALIKE},
        {"cut short", CUTS_FOUR_BYTES},
    };
    for (size_t i = 0; i < 6; i++) {
        /* Nothing tells the two apart, but more never arrive than were sent. */
        twice                         = i >= 3;
        const char              *name = cases[i % 3].name;
        const integrity_result_t r    = trial("lo", cases[i % 3].fault, 512);
        const uint64_t           back = twice ? 2 * acted : acted;
        expect(name, "arrived", r.arrived, r.sent);
        expect(name, "unreadable", r.unreadable, back);
        expect(name, "changed", r.changed, back);
        expect(name, "wrong bits", r.bits_wrong, 0);
        expect(name, "missing", r.missing, 0);
    }
    twice                      = false;
    const integrity_result_t r = trial("lo", CHANGES_BOTH_HIGH_BITS, 512);
    expect("both high bits", "arrived", r.arrived, r.sent);
    expect("both high bits", "changed", r.changed, acted);
    expect("both high bits", "wrong bits", r.bits_wrong, bits_put_in);
    expect("both high bits", "unreadable", r.unreadable, 0);
    expect("both high bits", "duplicates", r.duplicates, one_in_ten(r.sent, 4));
}

/* More frames than the pattern's pieces can tell apart by themselves */
static void a_long_trial(void)
{
    line_rate = 4000000000;
    twice     = true;
    for (changed_bit = 20; changed_bit < 64; changed_bit += 32) {
        const integrity_result_t r = trial("lo", CHANGES_ONE_BIT, 128);
        expect("a long trial", "is long", r.sent > 1200000, true);
        expect("a long trial", "arrived", r.arrived, r.sent - one_in_ten(r.sent, 5));
        expect("a long trial", "duplicates", r.duplicates,
               one_in_ten(r.sent, 3) + one_in_ten(r.sent, 4));
        expect("a long trial", "changed", r.changed, one_in_ten(r.sent, 3));
        expect("a long trial", "wrong bits", r.bits_wrong, bits_put_in);
    }
    twice     = false;
    line_rate = 10000000;
}

/* A damaged number must not move the window: from then on a frame that comes back twice would
 * count as two, and hide one that was lost. */
static void any_bit_of_a_number(void)
{
    static const uint32_t frame_sizes[] = {128, 1518, 4178, 9000}; /* 4178: 4096 bytes of pattern */
    for (size_t i = 0; i < 5; i++) {
        tag_len             = i < 4 ? 0 : 4;
        const uint32_t size = frame_sizes[i % 4];
        for (changed_bit = 0; changed_bit < 64; changed_bit++) {
            char name[64];
            snprintf(name, sizeof(name), "bit %u, %u bytes, tag of %u", changed_bit, size, tag_len);
            const integrity_result_t r = trial("lo", CHANGES_ONE_BIT, size);
            expect(name, "arrived", r.arrived, r.sent - one_in_ten(r.sent, 5));
            expect(name, "duplicates", r.duplicates, one_in_ten(r.sent, 4));
            expect(name, "changed", r.changed, one_in_ten(r.sent, 3));
            expect(name, "wrong bits", r.bits_wrong, bits_put_in);
            expect(name, "unreadable", r.unreadable, 0);
        }
    }
    tag_len = 0;
}

/* The same rules on a long trial, one frame at a time */
static const uint8_t signature[] = {'R', 'F', 'C', '2', '5', '4'};

static bool reads(uint64_t sent, uint32_t newest, uint32_t first, uint32_t second,
                  integrity_frame_t *out)
{
    enum {
        FRAME = 1514
    };
    static uint8_t          frame[FRAME];
    const integrity_tally_t tally     = {.local_port  = LOCAL,
                                         .remote_port = REMOTE,
                                         .payload_len = FRAME - PAYLOAD,
                                         .sent        = sent,
                                         .newest      = newest};
    const uint16_t          ports[]   = {htons(REMOTE), htons(LOCAL)};
    const uint32_t          numbers[] = {htonl(first), htonl(second)};
    frame[23]                         = 17;
    memcpy(frame + 34, ports, sizeof(ports));
    memcpy(frame + PAYLOAD, signature, NUMBER);
    memcpy(frame + PAYLOAD + NUMBER, &numbers[0], 4);
    integrity_fill(frame + PAYLOAD, FRAME - PAYLOAD, first);
    memcpy(frame + PAYLOAD + STAMP + NUMBER, &numbers[1], 4);
    return integrity_read(&tally, frame, FRAME, out);
}

static void which_number_is_right(void)
{
    enum {
        AGAIN = 1 << 20 /* The pattern's pieces come again */
    };
    static const struct {
        const char *name;
        uint64_t    sent;
        uint32_t    newest, first, second, number;
        bool        numbered;
    } cases[] = {
        {"the second is nearer", 5000000, 3000000, 3000001 - AGAIN, 3000001, 3000001, true},
        {"the first is nearer", 5000000, 3000000, 3000001, 3000001 + AGAIN, 3000001, true},
        {"both are far away", 9000000, 1000000, 5000000, 5000000 + AGAIN, 0, false},
        {"both were not sent yet", 1000, 990, 1000, 1000 + AGAIN, 0, false},
        {"the same twice, not sent yet", 1000, 990, 1000, 1000, 0, false},
        {"the same twice, the last sent", 1000, 990, 999, 999, 999, true},
        {"the same twice, after an outage", 9000000, 1000, 8999999, 8999999, 8999999, true},
        {"past 32 bits", (1ULL << 32) + 10, UINT32_MAX, 5, 5 + AGAIN, 5, true},
    };
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        integrity_frame_t frame;
        expect(cases[i].name, "read",
               reads(cases[i].sent, cases[i].newest, cases[i].first, cases[i].second, &frame),
               true);
        expect(cases[i].name, "readable", frame.readable,
               cases[i].numbered || cases[i].first != cases[i].second);
        expect(cases[i].name, "numbered", frame.numbered, cases[i].numbered);
        expect(cases[i].name, "wrong bits", frame.wrong_bits,
               (uint64_t)__builtin_popcount(cases[i].first ^ cases[i].second));
        if (cases[i].numbered) {
            expect(cases[i].name, "number", frame.seq, cases[i].number);
        }
    }
}

/* The numbers start again after the warm-up, while its last frames are still on their way. */
static void late_warm_up_frames(void)
{
    warm_up_sec                = 1;
    const integrity_result_t r = trial("lo", HOLDS_WARM_UP_FRAMES, 512);
    warm_up_sec                = 0;
    expect("held from the warm-up", "held and let go", acted, 6);
    expect("held from the warm-up", "arrived", r.arrived, r.sent);
    expect("held from the warm-up", "duplicates", r.duplicates, 0);
    expect("held from the warm-up", "changed", r.changed, 0);
    expect("held from the warm-up", "unreadable", r.unreadable, 0);
    expect("held from the warm-up", "wrong bits", r.bits_wrong, 0);
    expect("held from the warm-up", "bits compared", r.bits_compared,
           r.sent * (512 - 4 - PAYLOAD) * 8);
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
    expect("lost", "dropped here", r.dropped_here.frames, 0);
    expect("lost", "dropped here known", r.dropped_here.known, true);
    expect("lost, no card", "checksum errors known", r.checksum_errors.known, false);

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
    const port_count_t before  = {true, 40};
    const port_count_t after   = {true, 47};
    const port_count_t unknown = {false, 50};
    expect("a trial", "known", counted_between(before, after).known, true);
    expect("a trial", "dropped", counted_between(before, after).frames, 7);
    expect("no count before", "known", counted_between(unknown, after).known, false);
    expect("no count after", "known", counted_between(before, unknown).known, false);
    expect("a card set up again", "known", counted_between(after, before).known, false);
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

static void checksum_counters_by_name(void)
{
    /* igb, i40e, mlx5, bnxt, tg3, nfp and mvneta; then what is not a received frame's checksum */
    static const char *const ours[]   = {"rx_crc_errors",      "port.rx_crc_errors",
                                         "rx_crc_errors_phy",  "rx_fcs_err_frames",
                                         "rx_fcs_errors",      "mac.rx_frame_check_sequence_errors",
                                         "crc_errors_received"};
    static const char *const others[] = {"rx_errors", "rx_csum_offload_errors", "fcoe_bad_fccrc",
                                         "tx_fcs_errors", "rx_dropped"};
    for (size_t i = 0; i < sizeof(ours) / sizeof(ours[0]); i++) {
        expect(ours[i], "is a checksum error", is_checksum_error_counter(ours[i]), true);
    }
    for (size_t i = 0; i < sizeof(others) / sizeof(others[0]); i++) {
        expect(others[i], "is a checksum error", is_checksum_error_counter(others[i]), false);
    }
}

static void write_counter(const char *dir, const char *name, const char *text)
{
    char path[400];
    snprintf(path, sizeof(path), "%s/%s", dir, name);
    FILE *f = fopen(path, "w");
    if (!f || fputs(text, f) < 0 || fclose(f) != 0) {
        abort();
    }
}

static char sysfs[] = "/tmp/stem-port-XXXXXX";

static void make(const char *port, const char *what)
{
    char path[300];
    snprintf(path, sizeof(path), "%s/%s/%s", sysfs, port, what);
    if (mkdir(path, 0700) != 0) {
        abort();
    }
}

/* A port on which `missed` frames were dropped, and one more for each other reason */
static void add_port(const char *port, const char *missed)
{
    char path[300];
    make(port, "");
    make(port, "statistics");
    snprintf(path, sizeof(path), "%s/%s/statistics", sysfs, port);
    write_counter(path, "rx_missed_errors", missed);
    write_counter(path, "rx_fifo_errors", "1\n");
    write_counter(path, "rx_dropped", "1\n");
    write_counter(path, "tx_dropped", "1\n");
}

static void expect_drops(const char *port, bool known, uint64_t frames)
{
    const port_count_t drops = port_drops(sysfs, port);
    expect(port, "known", drops.known, known);
    if (known) {
        expect(port, "dropped", drops.frames, frames);
    }
}

/* The cards whose drivers answer here */
typedef struct {
    const char *port;
    uint32_t    count;
    const char *names[3];
    uint64_t    values[3];
} fake_card_t;

static fake_card_t cards[] = {
    {"card0", 3, {"rx_missed_errors", "rx_crc_errors", "rx_long_length_errors"}, {4, 9, 70}},
    {"card1", 3, {"rx_crc_errors", "rx_crc_errors_phy", "rx_dropped"}, {5, 6, 0}},
    {"silent0", 2, {"rx_packets", "rx_errors"}, {1000, 3}},
};

int __real_ioctl(int fd, unsigned long op, void *arg);
int __wrap_ioctl(int fd, unsigned long op, void *arg);

int __wrap_ioctl(int fd, unsigned long op, void *arg)
{
    if (op != SIOCETHTOOL) {
        return __real_ioctl(fd, op, arg);
    }
    const struct ifreq *ifr  = arg;
    const fake_card_t  *card = NULL;
    for (size_t i = 0; i < sizeof(cards) / sizeof(cards[0]); i++) {
        if (strcmp(cards[i].port, ifr->ifr_name) == 0) {
            card = &cards[i];
        }
    }
    if (!card) {
        return __real_ioctl(fd, op, arg);
    }
    void    *request = ifr->ifr_data;
    uint32_t cmd;
    memcpy(&cmd, request, sizeof(cmd));
    if (cmd == ETHTOOL_GDRVINFO) {
        struct ethtool_drvinfo *info = request;
        info->n_stats                = card->count;
    } else if (cmd == ETHTOOL_GSTRINGS) {
        struct ethtool_gstrings *names = request;
        names->len                     = card->count;
        for (uint32_t i = 0; i < card->count; i++) {
            snprintf((char *)names->data + (size_t)i * ETH_GSTRING_LEN, ETH_GSTRING_LEN, "%s",
                     card->names[i]);
        }
    } else if (cmd == ETHTOOL_GSTATS) {
        struct ethtool_stats *stats = request;
        stats->n_stats              = card->count;
        memcpy(stats->data, card->values, card->count * sizeof(card->values[0]));
    } else {
        return -1;
    }
    return 0;
}

static void set_values(size_t card, uint64_t first, uint64_t second, uint64_t third)
{
    cards[card].values[0] = first;
    cards[card].values[1] = second;
    cards[card].values[2] = third;
}

static checksum_counts_t errors_so_far(const char *port)
{
    checksum_counts_t counts;
    read_checksum_counts(sysfs, port, &counts);
    return counts;
}

/* The errors that `port` says it had since `before` */
static void expect_checksum_errors(const char *port, const checksum_counts_t *before, bool known,
                                   uint64_t frames)
{
    const checksum_counts_t after  = errors_so_far(port);
    const port_count_t      errors = checksum_errors_between(before, &after);
    expect(port, "checksum errors known", errors.known, known);
    if (known) {
        expect(port, "checksum errors", errors.frames, frames);
    }
}

static void expect_errors_not_known(const char *port)
{
    const checksum_counts_t counts = errors_so_far(port);
    expect(port, "checksum errors counted", counts.known, false);
    expect_checksum_errors(port, &counts, false, 0);
}

/* Only cards have a cable; what stands on them has their errors. */
static void checksum_errors_of_a_port(void)
{
    enum {
        CARD0,
        CARD1
    };
    add_port("card0", "4\n");
    make("card0", "device");
    expect_drops("card0", true, 7);
    const checksum_counts_t card0 = errors_so_far("card0");
    expect_checksum_errors("card0", &card0, true, 0);
    set_values(CARD0, 4, 18, 700);
    expect_checksum_errors("card0", &card0, true, 9);

    /* The counter that rose is behind the one that did not. */
    add_port("card1", "0\n");
    make("card1", "device");
    set_values(CARD1, 100, 10, 0);
    const checksum_counts_t card1 = errors_so_far("card1");
    set_values(CARD1, 100, 50, 0);
    expect_checksum_errors("card1", &card1, true, 40);
    set_values(CARD1, 103, 50, 0);
    expect_checksum_errors("card1", &card1, true, 40);
    set_values(CARD1, 99, 50, 0);
    expect_checksum_errors("card1", &card1, false, 0);

    expect_errors_not_known("virtual2");
    expect_errors_not_known("silent0");
    expect_errors_not_known("none0");
    expect_checksum_errors("card0", &card1, false, 0);

    add_port("bond1", "0\n");
    make("bond1", "lower_card0");
    make("bond1", "lower_card1");
    make("bond1", "lower_virtual2");
    const checksum_counts_t bond1 = errors_so_far("bond1");
    set_values(CARD0, 4, 20, 700);
    set_values(CARD1, 100, 55, 0);
    expect_checksum_errors("bond1", &bond1, true, 2 + 5);
    make("bond1", "lower_silent0");
    expect_checksum_errors("bond1", &bond1, false, 0);
    expect_errors_not_known("bond1");
}

static void counters_of_a_port(void)
{
    char statistics[300];
    if (!mkdtemp(sysfs)) {
        abort();
    }
    add_port("virtual0", "4\n");
    expect_drops("virtual0", true, 7);
    expect_drops("none0", false, 0);
    snprintf(statistics, sizeof(statistics), "%s/virtual0/statistics", sysfs);
    write_counter(statistics, "rx_dropped", "\n");
    expect_drops("virtual0", false, 0);
    write_counter(statistics, "rx_dropped", "12x\n");
    expect_drops("virtual0", false, 0);
    snprintf(statistics, sizeof(statistics), "%s/virtual0/statistics/rx_dropped", sysfs);
    remove(statistics);
    expect_drops("virtual0", false, 0);

    /* A card whose driver does not say what it counts: the kernel shows 0 for that. */
    add_port("silent0", "0\n");
    make("silent0", "device");
    expect_drops("silent0", false, 0);

    /* What stands on other ports: their drops never reach it. */
    add_port("vlan10", "0\n");
    make("vlan10", "lower_virtual1");
    add_port("virtual1", "20\n");
    expect_drops("vlan10", true, 3 + 23);
    add_port("bond0", "0\n");
    make("bond0", "lower_virtual1");
    make("bond0", "lower_virtual2");
    add_port("virtual2", "300\n");
    expect_drops("bond0", true, 3 + 23 + 303);
    add_port("bridge0", "0\n");
    make("bridge0", "lower_bond0");
    expect_drops("bridge0", true, 3 + 329);
    make("bond0", "lower_silent0");
    expect_drops("bond0", false, 0);
    expect_drops("bridge0", false, 0);
    add_port("vlan20", "0\n");
    make("vlan20", "lower_none0");
    expect_drops("vlan20", false, 0);
    /* In a container: the host's port below a macvlan is not listed; a veth has none. */
    add_port("eth0", "0\n");
    snprintf(statistics, sizeof(statistics), "%s/eth0", sysfs);
    write_counter(statistics, "ifindex", "7\n");
    write_counter(statistics, "iflink", "2\n");
    write_counter(statistics, "uevent", "INTERFACE=eth0\nIFINDEX=7\n");
    expect_drops("eth0", true, 3);
    write_counter(statistics, "uevent", "DEVTYPE=macvlan\nINTERFACE=eth0\n");
    expect_drops("eth0", false, 0);
    write_counter(statistics, "iflink", "7\n");
    expect_drops("eth0", true, 3);

    /* Each port counts once, also where two others stand on it or the ports form a circle. */
    add_port("bridge1", "0\n");
    make("bridge1", "lower_vlan10");
    make("bridge1", "lower_vlan11");
    add_port("vlan11", "0\n");
    make("vlan11", "lower_virtual1");
    expect_drops("bridge1", true, 3 + 3 + 3 + 23);
    make("virtual1", "lower_vlan10");
    expect_drops("vlan10", true, 3 + 23);

    /* 128 ports are looked at, no more. */
    add_port("bridge2", "0\n");
    for (int n = 0; n < 128; n++) {
        char name[32];
        char lower[64];
        snprintf(name, sizeof(name), "many%d", n);
        snprintf(lower, sizeof(lower), "lower_%s", name);
        add_port(name, "0\n");
        if (n == 127) {
            expect_drops("bridge2", true, 128 * 3);
        }
        make("bridge2", lower);
    }
    expect_drops("bridge2", false, 0);

    checksum_errors_of_a_port();

    const pid_t child = fork();
    if (child == 0) {
        execlp("rm", "rm", "-r", sysfs, (char *)NULL);
        _exit(127);
    }
    int status = -1;
    if (child < 0 || waitpid(child, &status, 0) != child || status != 0) {
        abort();
    }
}

int main(void)
{
    rfc2544_set_log_level(LOG_ERROR);
    changed_bits();
    changed_beyond_reading();
    any_bit_of_a_number();
    which_number_is_right();
    a_long_trial();
    late_warm_up_frames();
    sizes();
    lost_frames();
    drops_during_a_trial();
    counters_by_name();
    checksum_counters_by_name();
    counters_of_a_port();
    if (failures > 0) {
        return EXIT_FAILURE;
    }
    printf("PASS: test_integrity\n");
    return EXIT_SUCCESS;
}
