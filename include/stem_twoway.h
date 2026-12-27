/*
 * stem_twoway.h - both ends of a paired session send at once, each at a rate of its own
 *
 * The test master sends up and the far end sends down. Neither answers the other's frames:
 * each end counts what arrives, and loss is the sender's count against the receiver's. The delay
 * is only compared with itself, so the two clocks need not agree.
 *
 * Every frame carries its number, its trial, its phase and when it was sent, and the mark of
 * stem_broadcast.h over all four, one half of it for each direction. The far end's also say
 * whether it hears the test master, which then needs no message beside the frames. Only the holder
 * of the session's key can make a frame that counts, and one that a loop or a reflector sends back
 * carries the wrong half.
 */

#ifndef STEM_TWOWAY_H
#define STEM_TWOWAY_H

#include "rfc2544_internal.h"

typedef enum {
    TWOWAY_UP,  /* What the test master sends */
    TWOWAY_DOWN /* What the far end sends */
} twoway_direction_t;

typedef struct {
    twoway_direction_t sends;
    uint32_t           number; /* Of the trial; a session never gives one twice */
    uint32_t           frame_size;
    double             rate_pct;
    /* The stream runs this long before the measured part and as long after it, so that the
     * other end measures with this one's load on the path although it began later. */
    uint32_t warmup_sec;
    uint32_t measured_sec;
} twoway_trial_t;

/* The measured part in this many parts, in each of which the delay is averaged: a queue that fills
 * shows in their course, though it delivers every frame in the end. */
#define TWOWAY_DELAY_PARTS 20

typedef struct {
    uint64_t frames;  /* Arrived, of those sent in this part */
    double   mean_ns; /* Their mean delay, all parts with the same unknown amount added */
} twoway_delay_t;

typedef struct {
    /* What this end sent in its measured part */
    uint64_t frames_sent;
    uint64_t frames_not_sent; /* Due, and neither sent nor lost */
    uint64_t host_frames;     /* Sent unevenly, which can cost frames at a queue or policer */
    double   offered_rate_pct;
    double   sent_sec;

    /* What arrived of the other end's */
    uint64_t frames_received;
    uint64_t duplicates;
    uint64_t foreign;       /* With this test's signature, and not made by the other end */
    uint64_t receive_drops; /* Lost in this end's own socket in the whole trial, or not known */
    /* Any frame of the trial; without one, the path may be blocked. After its warm-up a test
     * master sends only once it has heard one: until then its own frames would only be in the way
     * of the session's messages. */
    bool heard;
    /* The other end's frames were here before this end began to measure. If both ends say so,
     * neither began later than the warm-up lasts, and each measured with the other's load on
     * the path to its end. */
    bool           overlapped;
    twoway_delay_t delays[TWOWAY_DELAY_PARTS];
} twoway_outcome_t;

/* The far end's side of a session. The addresses are the session's own, in network order. */
typedef struct {
    uint8_t  key[16];
    uint8_t  local_ip[4];
    uint8_t  master_ip[4];
    uint16_t port; /* The far end's, which the master sends to */
    uint64_t line_rate_bps;
} twoway_far_end_t;

/* Readies ctx as the far end, before anything else opened its packet path: from here on the
 * master's frames are kept for twoway_await_master. It always takes AF_PACKET. The reflector's
 * own XDP program stays on the port, and only with a packet socket can twoway_cut_off work: the
 * card may go on taking frames from an AF_XDP ring without a system call. */
int twoway_open_far_end(rfc2544_ctx_t *ctx, const twoway_far_end_t *far_end);

/* The far end waits for the test master's first frame of this trial and takes from it what
 * its own frames need to go back the same way: the MAC address, the VLAN tag and the UDP
 * port, which a router on the way may have changed. Frames from any address but the one
 * given to rfc2544_set_peer are ignored, and so are those after the master's warm-up.
 * -ETIMEDOUT if none comes within timeout_ms: past the warm-up no trial can begin. */
int twoway_await_master(rfc2544_ctx_t *ctx, uint32_t number, uint32_t timeout_ms);

/* Runs this end's half of one trial. -ECANCELED if it was stopped: there is no result. */
int twoway_run_trial(rfc2544_ctx_t *ctx, const twoway_trial_t *trial, twoway_outcome_t *out);

/* What a trial has done so far, all its phases together. Any thread may ask while it runs. */
typedef struct {
    /* Of whole frames as the trial names them, with their checksum: a VLAN tag is not in the
     * session's rates either. On the cable it takes 4 bytes more. */
    uint64_t bytes_sent;
    uint64_t frames_heard;     /* The other end's of this trial, repeated ones too */
    uint64_t frames_answering; /* Those of them that say that the far end hears this one */
} twoway_progress_t;

void twoway_progress(const rfc2544_ctx_t *ctx, twoway_progress_t *progress);

/* Stops a far end that does not heed rfc2544_cancel: `instead`, a descriptor that is no socket,
 * takes the place of its packet socket's. Any thread may call it until ctx is cleaned up. The trial
 * itself goes on to its end without sending. */
int twoway_cut_off(const rfc2544_ctx_t *ctx, int instead);

#endif /* STEM_TWOWAY_H */
