/*
 * stem_integrity.h - whether the frames that come back carry what was sent
 *
 * A damaged cable makes a frame's checksum wrong, and the next card or switch drops the frame:
 * it is lost, not changed. A frame that arrives with other data was changed by a device that
 * gave it a new checksum. So changed and missing frames are counted apart.
 *
 * Each frame carries its stamp twice, then the pattern of stem_pattern.h. The number in the
 * stamp says which piece it is, and with one copy damaged the pattern shows which one is right.
 */

#ifndef STEM_INTEGRITY_H
#define STEM_INTEGRITY_H

#include <stdbool.h>
#include <stdint.h>

#include "rfc2544.h"

/* The shortest that leaves the pattern room to tell a right number from a wrong one */
#define INTEGRITY_MIN_FRAME_SIZE 128U

/* The frames that a port has counted, if it can say */
typedef struct {
    bool     known;
    uint64_t frames;
} port_count_t;

/* What the frames that did not come back say about the link */
typedef enum {
    LOSS_NONE,
    LOSS_ON_THE_WAY,   /* `lost` at least; this computer can have dropped the rest */
    LOSS_PERHAPS_HERE, /* This computer can have dropped them all */
    LOSS_CANNOT_TELL,  /* This computer cannot say what it dropped */
} loss_verdict_t;

typedef struct {
    uint64_t sent;
    /* Each once, changed or not, and never more than were sent. A changed one that lost its number
     * can be in here twice. */
    uint64_t arrived;
    uint64_t duplicates; /* That came back again */
    uint64_t changed;
    uint64_t unreadable; /* Changed ones that do not say which they were; no bits counted */
    uint64_t bits_compared;
    uint64_t bits_wrong;

    uint64_t       missing;
    port_count_t   dropped_here; /* That this computer can have dropped; other traffic counts too */
    uint64_t       lost;
    loss_verdict_t loss;
    /* With a wrong checksum at this computer's card, of all its traffic: damaged on the last
     * cable. Not known where no card counts them. */
    port_count_t checksum_errors;
    double       elapsed_sec;
} integrity_result_t;

/* Sends frames with the pattern at rate_pct of the line and compares what the reflector sends
 * back. 0 or a negative error. */
int run_integrity_trial(rfc2544_ctx_t *ctx, uint32_t frame_size, double rate_pct,
                        uint32_t duration_sec, uint32_t warmup_sec, integrity_result_t *result);

/* The frames that the card and the kernel in front of the sockets have dropped since they
 * started, of all the port's traffic. `sysfs` is SYSFS_NET but in a test. */
#define SYSFS_NET "/sys/class/net"
port_count_t port_drops(const char *sysfs, const char *interface);

/* Each counter of the cards of a port for frames that arrived with a wrong checksum. The cards
 * drop them. Not known if there is no card, or one that does not count them. */
#define PORT_NAME_SIZE        16 /* The kernel's own limit */
#define MAX_CHECKSUM_COUNTERS 128
typedef struct {
    bool     known;
    uint32_t count;
    struct {
        char     port[PORT_NAME_SIZE];
        uint32_t index; /* Among the driver's counters */
        uint64_t frames;
    } counters[MAX_CHECKSUM_COUNTERS];
} checksum_counts_t;

void read_checksum_counts(const char *sysfs, const char *interface, checksum_counts_t *counts);

/* What the cards counted in between, together. A driver may count under two names that do not
 * agree, as stmmac does for itself and for its hardware: the one that rose the most is right. Not
 * known if a counter went back, or if they are not the same ones. */
port_count_t checksum_errors_between(const checksum_counts_t *before,
                                     const checksum_counts_t *after);

/* Whether a driver's counter of this name is one of received frames with a wrong checksum */
bool is_checksum_error_counter(const char *name);

/* Whether a driver's counter of this name is one of frames that the card had no room for */
bool is_receive_drop_counter(const char *name);

/* Not known if the counters went back in between, as they do when a card is set up again. */
port_count_t counted_between(port_count_t before, port_count_t after);

/* `missing` frames did not come back. How many of them were lost on the way? */
loss_verdict_t judge_loss(uint64_t missing, port_count_t own, uint64_t *lost);

/* For the trial itself (core.c) */

typedef struct {
    uint32_t seq;
    uint64_t sent_ns;
    uint32_t wrong_bits;
    bool     readable; /* False: it was changed, and its wrong bits cannot be counted */
    bool     numbered; /* False: `seq` says nothing */
} integrity_frame_t;

typedef struct {
    uint16_t local_port, remote_port;
    uint32_t payload_len; /* UDP payload of each frame */
    uint64_t sent;        /* So far; no frame has this number or a higher one */
    uint32_t newest;      /* The highest number that came back */
    uint64_t changed, unreadable, unnumbered, bits_wrong;
} integrity_tally_t;

/* Fills a frame of the trial whose payload begins at `payload` and has its first stamp. */
void integrity_fill(uint8_t *payload, uint32_t payload_len, uint32_t seq);

/* Reads an untagged frame between the two ends. False if it is none of this trial's. */
bool integrity_read(const integrity_tally_t *tally, const uint8_t *frame, uint32_t len,
                    integrity_frame_t *out);

#endif /* STEM_INTEGRITY_H */
