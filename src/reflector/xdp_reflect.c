/*
 * xdp_reflect.c - load, attach and read the in-kernel reflection program
 *
 * The program is compiled with clang -target bpf at build time and its object
 * is embedded here, so nothing is read from disk at run time (ADR-0014 §3).
 * libbpf opens it from memory; bpftool's generated skeleton would do the
 * same, and would add bpftool to every build image for no gain.
 */

#include <errno.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include <linux/if_link.h>

#include <bpf/bpf.h>
#include <bpf/libbpf.h>
#include <unistd.h>

#include "stem_xdp_reflect.h"
#include "stem_xsk_prog.h"

#ifndef STEM_XDP_REFLECT_OBJ
#define STEM_XDP_REFLECT_OBJ "build/stem_xdp_reflect.bpf.o"
#endif

/* The object's bytes, and their length computed by the assembler: C may not
 * subtract pointers to two different objects. */
__asm__(".pushsection .rodata\n"
        ".balign 8\n"
        "stem_xdp_reflect_obj_size:\n"
        ".quad 2f - 1f\n"
        "stem_xdp_reflect_obj:\n"
        "1:\n"
        ".incbin \"" STEM_XDP_REFLECT_OBJ "\"\n"
        "2:\n"
        ".popsection\n");
extern const unsigned char stem_xdp_reflect_obj[];
extern const uint64_t      stem_xdp_reflect_obj_size;

/* xdp_check_mtu keeps every frame the program sees inside one XDP frame, so
 * a checksum span it cannot sum never reaches it on a frame it should answer. */
static_assert(FRAME_SIZE - XDP_PACKET_HEADROOM <= STEM_XDP_REFLECT_MAX_CSUM_LEN,
              "an XDP frame must fit the program's checksum span");

struct stem_xdp_reflect {
    struct bpf_object *obj;
    int                prog_fd;
    int                cfg_fd;
    int                counters_fd;
    int                link_fd;
    /* Counts at the last reset: the program's counters are never zeroed
     * under it, so a reset cannot lose a concurrent increment. */
    struct stem_xdp_reflect_stats base;
};

static struct stem_xdp_reflect_cfg program_cfg(const reflector_config_t *c)
{
    struct stem_xdp_reflect_cfg cfg = {
        .filter_dst_mac     = c->filter_dst_mac,
        .filter_oui         = c->filter_oui,
        .software_checksum  = c->software_checksum,
        .reflect_mode       = (__u8)c->reflect_mode,
        .sig_filter         = (__u8)c->sig_filter,
        .port               = c->ito_port,
        .broadcast_session  = c->broadcast_session,
        .broadcast_key      = c->broadcast_key,
        .broadcast_until_ns = c->broadcast_until_ns,
    };
    memcpy(cfg.broadcast_peer, c->broadcast_peer, sizeof(cfg.broadcast_peer));
    memcpy(cfg.mac, c->mac, sizeof(cfg.mac));
    memcpy(cfg.oui, c->oui, sizeof(cfg.oui));
    return cfg;
}

int stem_xdp_reflect_load(struct stem_xdp_reflect **out, const reflector_config_t *config,
                          stem_xdp_failure_t *fail)
{
    *out  = NULL;
    *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_LOAD, .err = 0};

    struct stem_xdp_reflect *r = calloc(1, sizeof(*r));
    if (!r) {
        fail->err = ENOMEM;
        return -ENOMEM;
    }
    r->link_fd = -1;

    struct bpf_object_open_opts opts = {.sz = sizeof(opts), .object_name = "stem_xdp_reflect"};
    r->obj = bpf_object__open_mem(stem_xdp_reflect_obj, (size_t)stem_xdp_reflect_obj_size, &opts);
    int             err     = r->obj ? 0 : -errno;
    struct bpf_map *cfg_map = err ? NULL : bpf_object__find_map_by_name(r->obj, ".data.cfg");
    if (!err && !cfg_map) {
        err = -ENOENT;
    }
    if (!err) {
        struct stem_xdp_reflect_cfg cfg = program_cfg(config);
        err                             = bpf_map__set_initial_value(cfg_map, &cfg, sizeof(cfg));
    }
    if (!err) {
        err = bpf_object__load(r->obj);
    }
    if (err) {
        fail->err = -err;
        stem_xdp_reflect_close(r);
        return err;
    }

    r->prog_fd     = bpf_program__fd(bpf_object__find_program_by_name(r->obj, "stem_xdp_reflect"));
    r->cfg_fd      = bpf_map__fd(cfg_map);
    r->counters_fd = bpf_object__find_map_fd_by_name(r->obj, "stem_reflect_counters");
    if (r->prog_fd < 0 || r->counters_fd < 0) {
        fail->err = ENOENT;
        stem_xdp_reflect_close(r);
        return -ENOENT;
    }

    *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_NONE, .err = 0};
    *out  = r;
    return 0;
}

int stem_xdp_reflect_attach(struct stem_xdp_reflect *r, int ifindex, bool native,
                            stem_xdp_attach_t *attach, stem_xdp_failure_t *fail)
{
    int link_fd = stem_xdp_link_attach(r->prog_fd, ifindex, native, attach);
    if (link_fd < 0) {
        *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_ATTACH, .err = -link_fd};
        return link_fd;
    }
    r->link_fd = link_fd;
    *fail      = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_NONE, .err = 0};
    return 0;
}

int stem_xdp_reflect_set_config(const struct stem_xdp_reflect *r, const reflector_config_t *config)
{
    struct stem_xdp_reflect_cfg cfg = program_cfg(config);
    uint32_t                    key = 0;
    return bpf_map_update_elem(r->cfg_fd, &key, &cfg, BPF_ANY) ? -errno : 0;
}

int stem_xdp_reflect_prog_fd(const struct stem_xdp_reflect *r)
{
    return r->prog_fd;
}

/* Counter `c` of `s`, in enum stem_xdp_counter's order. */
static __u64 *stats_field(struct stem_xdp_reflect_stats *s, uint32_t c)
{
    switch (c) {
    case STEM_XDP_RECEIVED:
        return &s->received;
    case STEM_XDP_REFLECTED:
        return &s->reflected;
    case STEM_XDP_BYTES_RECEIVED:
        return &s->bytes_received;
    case STEM_XDP_BYTES_BROADCAST:
        return &s->bytes_broadcast;
    case STEM_XDP_BYTES_REFLECTED:
        return &s->bytes_reflected;
    case STEM_XDP_DROPPED:
        return &s->dropped;
    default:
        return &s->sig[c - STEM_XDP_SIG_FIRST];
    }
}

static int read_totals(const struct stem_xdp_reflect *r, struct stem_xdp_reflect_stats *out)
{
    int ncpu = libbpf_num_possible_cpus();
    if (ncpu < 0) {
        return ncpu;
    }
    __u64 *per_cpu = calloc((size_t)ncpu, sizeof(*per_cpu));
    if (!per_cpu) {
        return -ENOMEM;
    }
    *out = (struct stem_xdp_reflect_stats){0};
    for (uint32_t c = 0; c < STEM_XDP_COUNTERS; c++) {
        if (bpf_map_lookup_elem(r->counters_fd, &c, per_cpu)) {
            int err = -errno;
            free(per_cpu);
            return err;
        }
        __u64 *field = stats_field(out, c);
        for (int cpu = 0; cpu < ncpu; cpu++) {
            *field += per_cpu[cpu];
        }
    }
    free(per_cpu);
    return 0;
}

int stem_xdp_reflect_read_stats(const struct stem_xdp_reflect *r,
                                struct stem_xdp_reflect_stats *out)
{
    int err = read_totals(r, out);
    if (err) {
        return err;
    }
    struct stem_xdp_reflect_stats base = r->base;
    for (uint32_t c = 0; c < STEM_XDP_COUNTERS; c++) {
        *stats_field(out, c) -= *stats_field(&base, c);
    }
    return 0;
}

int stem_xdp_reflect_reset_stats(struct stem_xdp_reflect *r)
{
    return read_totals(r, &r->base);
}

void stem_xdp_reflect_close(struct stem_xdp_reflect *r)
{
    if (!r) {
        return;
    }
    if (r->link_fd >= 0) {
        close(r->link_fd);
    }
    bpf_object__close(r->obj);
    free(r);
}
