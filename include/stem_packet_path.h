/*
 * The packet path a dataplane reached, as facts (ADR-0014 §2 and §4).
 *
 * The C side records what happened: the path, the XDP attach mode, and when
 * XDP failed, the step that failed and its errno. One errno means different
 * things at different steps (EPERM from the capability check is a missing
 * capability; EPERM from the map create in a user namespace is a container),
 * so the Go layer maps step plus errno to the operator's fallback reason.
 *
 * Portable: no Linux headers, so every build and the cgo bindings include it.
 */

#ifndef STEM_PACKET_PATH_H
#define STEM_PACKET_PATH_H

#include <stdbool.h>

typedef enum {
    STEM_PATH_NONE      = 0,
    STEM_PATH_XDP       = 1,
    STEM_PATH_AF_PACKET = 2,
} stem_path_t;

typedef enum {
    STEM_XDP_ATTACH_NONE    = 0,
    STEM_XDP_ATTACH_NATIVE  = 1, /* XDP_FLAGS_DRV_MODE */
    STEM_XDP_ATTACH_GENERIC = 2, /* XDP_FLAGS_SKB_MODE */
} stem_xdp_attach_t;

typedef enum {
    STEM_XDP_STAGE_NONE      = 0,
    STEM_XDP_STAGE_NOT_BUILT = 1, /* built without AF_XDP */
    STEM_XDP_STAGE_KERNEL    = 2, /* older than 5.9: no BPF-link XDP attach */
    STEM_XDP_STAGE_CAPS      = 3, /* CAP_BPF, CAP_NET_ADMIN or CAP_NET_RAW missing */
    STEM_XDP_STAGE_UMEM      = 4, /* UMEM registration, charged to RLIMIT_MEMLOCK */
    STEM_XDP_STAGE_LOAD      = 5, /* XSKMAP create or program load */
    STEM_XDP_STAGE_ATTACH    = 6, /* both native and generic attach refused */
    STEM_XDP_STAGE_BIND      = 7, /* AF_XDP socket create or bind */
    STEM_XDP_STAGE_MTU       = 8, /* the interface MTU does not fit one UMEM frame */
    STEM_XDP_STAGE_LIBRARY   = 9, /* libxdp is not installed */
} stem_xdp_stage_t;

/* For the one log line a fallback writes; the operator's wording is the Go
 * layer's fallback reason. */
static inline const char *stem_xdp_stage_name(stem_xdp_stage_t stage)
{
    switch (stage) {
    case STEM_XDP_STAGE_NOT_BUILT:
        return "not built";
    case STEM_XDP_STAGE_KERNEL:
        return "kernel";
    case STEM_XDP_STAGE_CAPS:
        return "capabilities";
    case STEM_XDP_STAGE_UMEM:
        return "UMEM";
    case STEM_XDP_STAGE_LOAD:
        return "program load";
    case STEM_XDP_STAGE_ATTACH:
        return "attach";
    case STEM_XDP_STAGE_BIND:
        return "socket bind";
    case STEM_XDP_STAGE_MTU:
        return "MTU";
    case STEM_XDP_STAGE_LIBRARY:
        return "libxdp";
    case STEM_XDP_STAGE_NONE:
        break;
    }
    return "none";
}

/* Whether XDP was tried and refused. The other stages rule it out beforehand: the build, the
 * kernel's version, the rights, the MTU or a library that is missing. */
static inline bool stem_xdp_was_tried(stem_xdp_stage_t stage)
{
    return stage == STEM_XDP_STAGE_UMEM || stage == STEM_XDP_STAGE_LOAD ||
           stage == STEM_XDP_STAGE_ATTACH || stage == STEM_XDP_STAGE_BIND;
}

/* The XDP step that failed and its errno (positive). */
typedef struct {
    stem_xdp_stage_t stage;
    int              err;
} stem_xdp_failure_t;

/* Why XDP is not used after both tries, the in-kernel program and AF_XDP: the second one's
 * failure, unless that is only the libxdp that the refused first one does not need. */
static inline stem_xdp_failure_t stem_xdp_cause(stem_xdp_failure_t in_kernel,
                                                stem_xdp_failure_t af_xdp)
{
    bool first = af_xdp.stage == STEM_XDP_STAGE_NONE ||
                 (af_xdp.stage == STEM_XDP_STAGE_LIBRARY && stem_xdp_was_tried(in_kernel.stage));
    return first ? in_kernel : af_xdp;
}

typedef struct {
    stem_path_t       path;
    stem_xdp_attach_t xdp_attach;
    bool              zero_copy;
    /* The XDP program answers the frames itself (XDP_TX); no AF_XDP socket. */
    bool in_kernel_reflect;
    int  queues;
    /* Workers running SCHED_FIFO, out of `queues`. */
    int realtime_workers;
    /* Why XDP is not the path; stage NONE when it is. */
    stem_xdp_failure_t xdp_failure;
} stem_packet_path_t;

#endif /* STEM_PACKET_PATH_H */
