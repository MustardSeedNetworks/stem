/*
 * core.c - Core reflector engine and worker thread management
 */

#include <errno.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <unistd.h>
#ifdef __linux__
#include <arpa/inet.h>
#include <linux/filter.h>
#include <linux/if_ether.h>
#include <linux/if_packet.h>
#include <sys/socket.h>
#endif
#ifndef __APPLE__
#include <pthread.h>
#include <sched.h>
#else
#include <dispatch/dispatch.h>
#endif
#include "platform_config.h"
#include "reflector.h"
#include "stem_errno.h"
#include "stem_netif.h"
#if HAVE_AF_XDP
#include "stem_xdp_caps.h"
#include "stem_xdp_reflect.h"
#endif

/* Forward declarations */
#if HAVE_AF_XDP
extern const platform_ops_t *get_xdp_platform_ops(void);

/* No worker runs when the kernel answers the frames; only the name is used. */
static const platform_ops_t in_kernel_ops = {.name = "Linux XDP_TX (in-kernel)"};
#endif
#ifdef __linux__
extern const platform_ops_t *get_packet_platform_ops(void);
#endif
#ifdef __APPLE__
extern const platform_ops_t *get_bpf_platform_ops(void);
#endif

/* Global platform ops (set at runtime) */
static const platform_ops_t *platform_ops = NULL;

/* Batched statistics update structure (reduces cache line bouncing) */
typedef struct {
    uint64_t        packets_received;
    uint64_t        packets_reflected;
    uint64_t        bytes_received;
    uint64_t        bytes_reflected;
    uint64_t        sig_probeot_count;
    uint64_t        sig_dataot_count;
    uint64_t        sig_latency_count;
    uint64_t        sig_rfc2544_count;
    uint64_t        sig_y1564_count;
    uint64_t        sig_msn_count;
    uint64_t        sig_unknown_count;
    uint64_t        broadcast_answers;
    uint64_t        broadcast_bytes;
    uint64_t        err_tx_failed;
    latency_stats_t latency_batch;
    int             batch_count;
} stats_batch_t;

/* Flush batched statistics to worker stats */
static inline void flush_stats_batch(reflector_stats_t *stats, stats_batch_t *batch)
{
    if (unlikely(batch->batch_count == 0)) {
        return;
    }

    /* Flush accumulated counters */
    stats->packets_received += batch->packets_received;
    stats->packets_reflected += batch->packets_reflected;
    stats->bytes_received += batch->bytes_received;
    stats->bytes_reflected += batch->bytes_reflected;

    /* Signature counters */
    stats->sig_probeot_count += batch->sig_probeot_count;
    stats->sig_dataot_count += batch->sig_dataot_count;
    stats->sig_latency_count += batch->sig_latency_count;
    stats->sig_rfc2544_count += batch->sig_rfc2544_count;
    stats->sig_y1564_count += batch->sig_y1564_count;
    stats->sig_msn_count += batch->sig_msn_count;
    stats->sig_unknown_count += batch->sig_unknown_count;
    stats->broadcast_answers += batch->broadcast_answers;
    stats->broadcast_bytes += batch->broadcast_bytes;

    /* Error counters */
    stats->err_tx_failed += batch->err_tx_failed;
    stats->tx_errors += batch->err_tx_failed;

    /* Merge latency statistics if any were collected */
    if (batch->latency_batch.count > 0) {
        stats->latency.count += batch->latency_batch.count;
        stats->latency.total_ns += batch->latency_batch.total_ns;

        /* Update min/max */
        if (stats->latency.count == batch->latency_batch.count) {
            /* First batch */
            stats->latency.min_ns = batch->latency_batch.min_ns;
            stats->latency.max_ns = batch->latency_batch.max_ns;
        } else {
            if (batch->latency_batch.min_ns < stats->latency.min_ns) {
                stats->latency.min_ns = batch->latency_batch.min_ns;
            }
            if (batch->latency_batch.max_ns > stats->latency.max_ns) {
                stats->latency.max_ns = batch->latency_batch.max_ns;
            }
        }

        /* Recalculate average */
        stats->latency.avg_ns = (double)stats->latency.total_ns / (double)stats->latency.count;
    }

    /* Reset batch */
    memset(batch, 0, sizeof(*batch));
}

static inline void flush_worker_stats(worker_ctx_t *wctx, stats_batch_t *batch)
{
    pthread_mutex_lock(&wctx->stats_mutex);
    flush_stats_batch(&wctx->stats, batch);
    pthread_mutex_unlock(&wctx->stats_mutex);
}

/* Worker main loop with batched statistics */
#ifdef __APPLE__
static void worker_loop(worker_ctx_t *wctx)
#else
static void *worker_thread(void *arg)
#endif
{
#ifndef __APPLE__
    worker_ctx_t *wctx = (worker_ctx_t *)arg;
#endif
    packet_t      pkts_rx[BATCH_SIZE];
    packet_t      pkts_tx[BATCH_SIZE];
    int           num_tx;
    stats_batch_t stats_batch = {0};

#ifdef __linux__
    if (wctx->cpu_id >= 0) {
        cpu_set_t cpuset;
        CPU_ZERO(&cpuset);
        CPU_SET(wctx->cpu_id, &cpuset);
        int pin_rc = pthread_setaffinity_np(pthread_self(), sizeof(cpuset), &cpuset);
        if (pin_rc == 0) {
            reflector_log(LOG_INFO, "Worker %d pinned to CPU %d", wctx->worker_id, wctx->cpu_id);
        } else {
            reflector_log(LOG_WARN, "Worker %d could not be pinned to CPU %d: %s", wctx->worker_id,
                          wctx->cpu_id, stem_strerror(pin_rc));
        }
    }
    int rt_rc = worker_set_realtime();
    atomic_store(&wctx->realtime_rc, rt_rc);
    if (rt_rc == 0) {
        reflector_log(LOG_INFO, "Worker %d runs at real-time priority %d", wctx->worker_id,
                      WORKER_RT_PRIORITY);
    } else {
        reflector_log(LOG_WARN,
                      "Worker %d runs at normal priority, so replies can wait behind other "
                      "work on its CPU: real-time priority was refused (%s)",
                      wctx->worker_id, stem_strerror(rt_rc));
    }
#endif

    reflector_log(LOG_INFO, "Worker %d started (queue %d)", wctx->worker_id, wctx->queue_id);

    while (wctx->running) {
        /* Receive batch */
        int rcvd = platform_ops->recv_batch(wctx, pkts_rx, BATCH_SIZE);
        if (rcvd <= 0) {
            /* Nothing may follow for hours, and what is not counted by then looks lost. */
            if (stats_batch.batch_count > 0) {
                flush_worker_stats(wctx, &stats_batch);
            }
            continue;
        }

        /* Accumulate RX stats in local batch */
        stats_batch.packets_received += (uint64_t)rcvd;
        for (int i = 0; i < rcvd; i++) {
            stats_batch.bytes_received += pkts_rx[i].len;
        }

        /* Process and reflect ITO packets */
        num_tx = 0;
        for (int i = 0; i < rcvd; i++) {
            /* Prefetch next packet to hide memory latency */
            if (i + 1 < rcvd) {
                PREFETCH_READ(pkts_rx[i + 1].data);
            }

            sig_type_t sig_type;
            if (reflect_frame(pkts_rx[i].data, pkts_rx[i].len, wctx->config, &sig_type)) {
                /* Accumulate signature stats in local batch */
                switch (sig_type) {
                case ITO_SIG_TYPE_PROBEOT:
                    stats_batch.sig_probeot_count++;
                    break;
                case ITO_SIG_TYPE_DATAOT:
                    stats_batch.sig_dataot_count++;
                    break;
                case ITO_SIG_TYPE_LATENCY:
                    stats_batch.sig_latency_count++;
                    break;
                case SIG_TYPE_RFC2544:
                    stats_batch.sig_rfc2544_count++;
                    break;
                case SIG_TYPE_Y1564:
                    stats_batch.sig_y1564_count++;
                    break;
                case SIG_TYPE_MSN:
                    stats_batch.sig_msn_count++;
                    break;
                case SIG_TYPE_BROADCAST:
                    stats_batch.broadcast_answers++;
                    stats_batch.broadcast_bytes += pkts_rx[i].len;
                    break;
                default:
                    stats_batch.sig_unknown_count++;
                    break;
                }

                if (pkts_rx[i].csum_partial) {
                    complete_udp_checksum(pkts_rx[i].data, pkts_rx[i].len);
                }

                /* Accumulate latency stats in local batch if enabled */
                if (wctx->config->measure_latency) {
                    uint64_t tx_time    = get_timestamp_ns();
                    uint64_t latency_ns = tx_time - pkts_rx[i].timestamp;

                    /* Update batch latency stats */
                    stats_batch.latency_batch.count++;
                    stats_batch.latency_batch.total_ns += latency_ns;

                    if (stats_batch.latency_batch.count == 1) {
                        stats_batch.latency_batch.min_ns = latency_ns;
                        stats_batch.latency_batch.max_ns = latency_ns;
                    } else {
                        if (latency_ns < stats_batch.latency_batch.min_ns) {
                            stats_batch.latency_batch.min_ns = latency_ns;
                        }
                        if (latency_ns > stats_batch.latency_batch.max_ns) {
                            stats_batch.latency_batch.max_ns = latency_ns;
                        }
                    }
                }

                /* Add to TX batch (stats counted after successful send) */
                pkts_tx[num_tx++] = pkts_rx[i];
            } else {
                /* Not ITO packet, release buffer */
                if (platform_ops->release_batch) {
                    platform_ops->release_batch(wctx, &pkts_rx[i], 1);
                }
            }
        }

        /* Send reflected packets */
        if (num_tx > 0) {
            int sent = platform_ops->send_batch(wctx, pkts_tx, num_tx);
            if (sent < 0) {
                /* Track TX failures in batch */
                stats_batch.err_tx_failed += (uint64_t)num_tx;
            } else if (sent > 0) {
                /* Count ONLY successfully sent packets */
                for (int i = 0; i < sent; i++) {
                    stats_batch.packets_reflected++;
                    stats_batch.bytes_reflected += pkts_tx[i].len;
                }
            }
        }

        /* Flush batch to worker stats every BATCH_SIZE packets or periodically */
        stats_batch.batch_count++;
        if (unlikely(stats_batch.batch_count >= STATS_FLUSH_BATCHES)) {
            flush_worker_stats(wctx, &stats_batch);
        }
    }

    /* Final flush before exiting */
    flush_worker_stats(wctx, &stats_batch);

    reflector_log(LOG_INFO, "Worker %d stopped", wctx->worker_id);
#ifndef __APPLE__
    return NULL;
#endif
}

/* Initialize reflector */
int reflector_init(reflector_ctx_t *rctx, const char *ifname)
{
    /* Validate input parameters */
    if (!rctx || !ifname) {
        return -EINVAL;
    }

    memset(rctx, 0, sizeof(*rctx));
    atomic_init(&rctx->running, false);

    /* Set defaults */
#ifdef __APPLE__
    strlcpy(rctx->config.ifname, ifname, MAX_IFNAME_LEN);
#else
    strncpy(rctx->config.ifname, ifname, MAX_IFNAME_LEN - 1);
    rctx->config.ifname[MAX_IFNAME_LEN - 1] = '\0';
#endif
    rctx->config.frame_size        = FRAME_SIZE;
    rctx->config.num_frames        = NUM_FRAMES;
    rctx->config.batch_size        = BATCH_SIZE;
    rctx->config.poll_timeout_ms   = 100;
    rctx->config.cpu_affinity      = -1;    /* Auto: use IRQ affinity */
    rctx->config.use_huge_pages    = false; /* Disabled by default */
    rctx->config.software_checksum = false; /* Use NIC offload by default */

    /* ITO packet filtering defaults */
    rctx->config.ito_port     = ITO_UDP_PORT; /* Default: port 3842 */
    rctx->config.filter_oui   = true;         /* Filter by OUI by default */
    rctx->config.oui[0]       = NETALLY_OUI_BYTE0;
    rctx->config.oui[1]       = NETALLY_OUI_BYTE1;
    rctx->config.oui[2]       = NETALLY_OUI_BYTE2;
    rctx->config.reflect_mode = REFLECT_MODE_ALL; /* Full reflection by default */

    /* Get interface info */
    rctx->config.ifindex = get_interface_index(ifname);
    if (rctx->config.ifindex < 0) {
        return -1;
    }

    if (get_interface_mac(ifname, rctx->config.mac) < 0) {
        return -1;
    }

    /* Platform selection occurs in reflector_start after callers apply config. */
#ifdef __linux__
    platform_ops = get_packet_platform_ops();
#elif defined(__APPLE__)
    /* macOS BPF has architectural limitations */
    reflector_log(LOG_WARN,
                  "╔════════════════════════════════════════════════════════════════════╗");
    reflector_log(LOG_WARN, "║                   ⚠️  PLATFORM LIMITATION  ⚠️                      ║");
    reflector_log(LOG_WARN,
                  "╠════════════════════════════════════════════════════════════════════╣");
    reflector_log(LOG_WARN,
                  "║ Platform: macOS BPF (Berkeley Packet Filter)                      ║");
    reflector_log(LOG_WARN,
                  "║                                                                    ║");
    reflector_log(LOG_WARN,
                  "║ ARCHITECTURAL LIMIT: 10-50 Mbps maximum throughput                ║");
    reflector_log(LOG_WARN,
                  "║ Linux AF_XDP:        ~10 Gbps (200x faster)                       ║");
    reflector_log(LOG_WARN,
                  "║                                                                    ║");
    reflector_log(LOG_WARN,
                  "║ This is a macOS kernel limitation, not a bug in this software.    ║");
    reflector_log(LOG_WARN,
                  "║ BPF packet processing in userspace is inherently slow.            ║");
    reflector_log(LOG_WARN,
                  "║                                                                    ║");
    reflector_log(LOG_WARN,
                  "║ For high-performance testing (>50 Mbps):                          ║");
    reflector_log(LOG_WARN,
                  "║   • Use Linux with AF_XDP support                                  ║");
    reflector_log(LOG_WARN,
                  "║   • Install libxdp-dev on Ubuntu/Debian                            ║");
    reflector_log(LOG_WARN,
                  "║   • Use physical hardware (not VM)                                 ║");
    reflector_log(LOG_WARN,
                  "║                                                                    ║");
    reflector_log(LOG_WARN,
                  "║ Current macOS suitability:                                         ║");
    reflector_log(LOG_WARN,
                  "║   ✓ Development and debugging                                      ║");
    reflector_log(LOG_WARN,
                  "║   ✓ Low-rate testing (<10 Mbps)                                    ║");
    reflector_log(LOG_WARN,
                  "║   ✗ Production use                                                 ║");
    reflector_log(LOG_WARN,
                  "║   ✗ Performance testing (>50 Mbps)                                 ║");
    reflector_log(LOG_WARN,
                  "╚════════════════════════════════════════════════════════════════════╝");
    platform_ops = get_bpf_platform_ops();
#else
    reflector_log(LOG_ERROR, "Unsupported platform");
    return -1;
#endif

    /* Get number of queues (Linux only) */
#ifdef __linux__
    int num_queues           = get_num_rx_queues(ifname);
    rctx->config.num_workers = num_queues;
#else
    rctx->config.num_workers = 1;
#endif

    reflector_log(LOG_INFO, "Reflector initialized on %s (%d workers)", ifname,
                  rctx->config.num_workers);

    return 0;
}

/* Initialize every worker's platform with `ops`. On failure the workers
 * already initialized are cleaned up, so another platform starts from none. */
static int init_worker_platforms(reflector_ctx_t *rctx, const platform_ops_t *ops)
{
    for (int i = 0; i < rctx->num_workers; i++) {
        int rc = ops->init(rctx, &rctx->workers[i]);
        if (rc < 0) {
            for (int j = i - 1; j >= 0; j--) {
                ops->cleanup(&rctx->workers[j]);
                rctx->platform_contexts[j] = NULL;
            }
            return rc;
        }
        rctx->platform_contexts[i] = rctx->workers[i].pctx;
    }
    return 0;
}

#if HAVE_AF_XDP
/*
 * ADR-0014 §3: answer in the kernel with XDP_TX. A per-frame latency
 * measurement needs every frame in userspace, so it keeps the workers. A veth
 * attaches generic only: its native XDP_TX frames vanish unless the peer runs
 * NAPI, which this end cannot see. A failure leaves nothing loaded.
 */
static int start_in_kernel(reflector_ctx_t *rctx)
{
    const reflector_config_t *c = &rctx->config;
    if (c->measure_latency || c->ito_port == 0) {
        return -ECANCELED;
    }

    stem_xdp_failure_t fail;
    int                rc = xdp_check_mtu(c, &fail);
    if (rc == 0) {
        rc = stem_xdp_precheck(0, &fail);
    }
    if (rc == 0) {
        rc = stem_xdp_reflect_load(&rctx->xdp_reflect, c, &fail);
    }
    stem_xdp_attach_t attach = STEM_XDP_ATTACH_NONE;
    if (rc == 0) {
        rc = stem_xdp_reflect_attach(rctx->xdp_reflect, c->ifindex, !interface_is_veth(c->ifname),
                                     &attach, &fail);
        if (rc < 0) {
            stem_xdp_reflect_close(rctx->xdp_reflect);
            rctx->xdp_reflect = NULL;
        }
    }
    if (rc < 0) {
        reflector_log(LOG_INFO, "In-kernel reflection is unavailable on %s (%s: %s)", c->ifname,
                      stem_xdp_stage_name(fail.stage), stem_strerror(fail.err));
        return rc;
    }

    rctx->packet_path.path              = STEM_PATH_XDP;
    rctx->packet_path.xdp_attach        = attach;
    rctx->packet_path.in_kernel_reflect = true;
    platform_ops                        = &in_kernel_ops;
    reflector_log(LOG_INFO, "Reflecting in the kernel on %s, XDP program attached in %s mode",
                  c->ifname, attach == STEM_XDP_ATTACH_NATIVE ? "native" : "generic");
    return 0;
}
#endif

#ifdef __linux__
/* Passes the start of each frame to the reflector's port at another host's address. The
 * kernel has taken a VLAN tag out by then, on every packet path. */
static int listen_elsewhere(const reflector_config_t *c)
{
    enum {
        FRAME_START = 14,
        ROOM        = 1,
        DROP        = 10
    };
    const struct sock_filter code[] = {
        BPF_STMT(BPF_LD | BPF_B | BPF_ABS, (uint32_t)(SKF_AD_OFF + SKF_AD_PKTTYPE)),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, PACKET_OTHERHOST, 0, DROP - 2),
        BPF_STMT(BPF_LD | BPF_H | BPF_ABS, ETH_TYPE_OFFSET),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, ETH_P_IP, 0, DROP - 4),
        BPF_STMT(BPF_LD | BPF_B | BPF_ABS, ETH_HDR_LEN + IP_PROTO_OFFSET),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, IPPROTO_UDP, 0, DROP - 6),
        BPF_STMT(BPF_LDX | BPF_B | BPF_MSH, ETH_HDR_LEN),
        BPF_STMT(BPF_LD | BPF_H | BPF_IND, ETH_HDR_LEN + 2),
        BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, c->ito_port, 0, DROP - 9),
        BPF_STMT(BPF_RET | BPF_K, FRAME_START),
        BPF_STMT(BPF_RET | BPF_K, 0),
    };
    const struct sock_fprog  filter = {.len    = sizeof(code) / sizeof(code[0]),
                                       .filter = (struct sock_filter *)code};
    const struct sockaddr_ll port   = {
          .sll_family = AF_PACKET, .sll_protocol = htons(ETH_P_ALL), .sll_ifindex = c->ifindex};
    const int room = ROOM; /* the kernel makes it its minimum: a few frames say it all */
    const int fd   = socket(AF_PACKET, SOCK_RAW | SOCK_CLOEXEC, 0);
    if (fd < 0 || setsockopt(fd, SOL_SOCKET, SO_ATTACH_FILTER, &filter, sizeof(filter)) != 0 ||
        setsockopt(fd, SOL_SOCKET, SO_RCVBUF, &room, sizeof(room)) != 0 ||
        bind(fd, (const struct sockaddr *)&port, sizeof(port)) != 0) {
        reflector_log(LOG_WARN, "Frames for other hosts on %s go unnoticed: %s", c->ifname,
                      stem_strerror(errno));
        if (fd >= 0) {
            close(fd);
        }
        return -1;
    }
    return fd;
}

/*
 * Take every frame on the wire while the reflector runs: many cards otherwise
 * drop the frames of a VLAN that has no interface on this host. The membership
 * is the socket's, so the kernel ends it when the socket closes, even after a
 * crash, and no other program's is touched. Without it the reflector still
 * answers what the card lets through.
 */
static int open_promiscuous(const reflector_config_t *c)
{
    int                fd         = socket(AF_PACKET, SOCK_RAW | SOCK_CLOEXEC, 0);
    struct packet_mreq membership = {.mr_ifindex = c->ifindex, .mr_type = PACKET_MR_PROMISC};
    if (fd < 0 ||
        setsockopt(fd, SOL_PACKET, PACKET_ADD_MEMBERSHIP, &membership, sizeof(membership)) != 0) {
        reflector_log(LOG_WARN,
                      "%s could not be made promiscuous (%s): its card may drop frames of a VLAN "
                      "without an interface on this computer",
                      c->ifname, stem_strerror(errno));
        if (fd >= 0) {
            close(fd);
        }
        return -1;
    }
    reflector_log(LOG_INFO, "%s is promiscuous while the reflector runs", c->ifname);
    return fd;
}

/* ADR-0014 §2: XDP on every queue, or AF_PACKET on every queue, never a mix.
 * The rung reached and, on a fallback, the XDP step that failed are recorded
 * for the status (reflector_get_packet_path). */
static int start_packet_path(reflector_ctx_t *rctx)
{
    stem_packet_path_t *path = &rctx->packet_path;
    *path = (stem_packet_path_t){.path = STEM_PATH_NONE, .queues = rctx->num_workers};

    /* Read at each start: the receive buffers are sized for the MTU the link
     * has now, which may have changed since the reflector was created. */
    int mtu = stem_interface_mtu(rctx->config.ifname);
    if (mtu < 0) {
        reflector_log(LOG_WARN, "Failed to read the MTU of %s (%s); sizing for 1500",
                      rctx->config.ifname, stem_strerror(-mtu));
        mtu = 0;
    }
    rctx->config.mtu = mtu;

    /* The address can change too, and only frames to it are answered. */
    if (get_interface_mac(rctx->config.ifname, rctx->config.mac) < 0) {
        return -errno;
    }

#if HAVE_AF_XDP
    if (!rctx->config.force_packet && start_in_kernel(rctx) == 0) {
        return 0;
    }
    int rc = rctx->config.force_packet ? -ECANCELED
                                       : init_worker_platforms(rctx, get_xdp_platform_ops());
    if (rc == 0) {
        platform_ops     = get_xdp_platform_ops();
        path->path       = STEM_PATH_XDP;
        path->xdp_attach = rctx->workers[0].xdp_attach;
        path->zero_copy  = true;
        for (int i = 0; i < rctx->num_workers; i++) {
            path->zero_copy = path->zero_copy && rctx->workers[i].zero_copy;
        }
        return 0;
    }
    for (int i = 0; i < rctx->num_workers; i++) {
        if (rctx->workers[i].xdp_failure.stage != STEM_XDP_STAGE_NONE) {
            path->xdp_failure = rctx->workers[i].xdp_failure;
            break;
        }
    }
#else
    path->xdp_failure = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_NOT_BUILT, .err = EOPNOTSUPP};
#endif
    if (!rctx->config.force_packet) {
        reflector_log(LOG_INFO, "XDP is unavailable on %s (%s: %s); reflecting with AF_PACKET",
                      rctx->config.ifname, stem_xdp_stage_name(path->xdp_failure.stage),
                      stem_strerror(path->xdp_failure.err));
    }

    int packet_rc = init_worker_platforms(rctx, get_packet_platform_ops());
    if (packet_rc == 0) {
        platform_ops = get_packet_platform_ops();
        path->path   = STEM_PATH_AF_PACKET;
    }
    return packet_rc;
}
#else
static int start_packet_path(reflector_ctx_t *rctx)
{
    rctx->packet_path = (stem_packet_path_t){.path = STEM_PATH_NONE, .queues = rctx->num_workers};
    return init_worker_platforms(rctx, platform_ops);
}
#endif

/* Start reflector workers */
int reflector_start(reflector_ctx_t *rctx)
{
    rctx->promiscuous_fd    = -1;
    rctx->elsewhere_fd      = -1;
    rctx->num_workers       = rctx->config.num_workers;
    rctx->workers           = calloc((size_t)rctx->num_workers, sizeof(worker_ctx_t));
    rctx->platform_contexts = calloc((size_t)rctx->num_workers, sizeof(platform_ctx_t *));
#ifdef __APPLE__
    rctx->worker_queues = calloc((size_t)rctx->num_workers, sizeof(dispatch_queue_t));
    rctx->worker_group  = dispatch_group_create();

    if (!rctx->workers || !rctx->platform_contexts || !rctx->worker_queues || !rctx->worker_group) {
        free(rctx->workers);
        free(rctx->platform_contexts);
        free(rctx->worker_queues);
        if (rctx->worker_group)
            dispatch_release(rctx->worker_group);
        return -ENOMEM;
    }
#else
    rctx->worker_tids = calloc(rctx->num_workers, sizeof(pthread_t));

    if (!rctx->workers || !rctx->platform_contexts || !rctx->worker_tids) {
        free(rctx->workers);
        free(rctx->platform_contexts);
        free(rctx->worker_tids);
        return -ENOMEM;
    }
#endif

    rctx->running = true;

    /* Initialize and start workers */
    for (int i = 0; i < rctx->num_workers; i++) {
        worker_ctx_t *wctx = &rctx->workers[i];
        atomic_init(&wctx->running, true);
        wctx->worker_id = i;
        wctx->queue_id  = i;
        wctx->cpu_id    = (rctx->config.cpu_affinity >= 0) ? rctx->config.cpu_affinity
                                                           : select_worker_cpu(i, rctx->num_workers);
        wctx->config    = &rctx->config;
        wctx->running   = true;
        int mutex_rc    = pthread_mutex_init(&wctx->stats_mutex, NULL);
        if (mutex_rc != 0) {
            reflector_log(LOG_ERROR, "Failed to initialize stats mutex for worker %d", i);
            reflector_stop(rctx);
            return -mutex_rc;
        }
        wctx->stats_mutex_initialized = true;
        atomic_init(&wctx->realtime_rc, -1);
    }

    int init_rc = start_packet_path(rctx);
    if (init_rc < 0) {
        reflector_log(LOG_ERROR, "Failed to initialize the packet path on %s: %s",
                      rctx->config.ifname, stem_strerror(-init_rc));
        reflector_stop(rctx);
        return init_rc;
    }
    reflector_log(LOG_INFO, "Platform: %s", platform_ops->name);
#ifdef __linux__
    rctx->promiscuous_fd      = open_promiscuous(&rctx->config);
    rctx->promiscuous_refused = rctx->promiscuous_fd < 0;
    if (!rctx->promiscuous_refused && rctx->config.ito_port != 0) {
        rctx->elsewhere_fd = listen_elsewhere(&rctx->config);
    }
#endif

    /* No privilege drop here: the reflector runs inside the long-lived daemon,
     * and a setuid() changes every thread's credentials, so the next reflector
     * or test run could not open a raw socket (stem#1231). The service manager
     * decides the daemon's user and capabilities. */
    for (int i = 0; i < rctx->num_workers && !rctx->xdp_reflect; i++) {
        worker_ctx_t *wctx = &rctx->workers[i];

#ifdef __APPLE__
        /* Create GCD queue with QoS for low-latency packet processing */
        char queue_name[64];
        snprintf(queue_name, sizeof(queue_name), "com.reflector.worker%d", i);

        dispatch_queue_attr_t attr = dispatch_queue_attr_make_with_qos_class(
            DISPATCH_QUEUE_SERIAL,
            QOS_CLASS_USER_INTERACTIVE, /* Highest priority for packet processing */
            0                           /* Relative priority within QoS class */
        );

        rctx->worker_queues[i] = dispatch_queue_create(queue_name, attr);
        if (!rctx->worker_queues[i]) {
            reflector_log(LOG_ERROR, "Failed to create GCD queue for worker %d", i);
            reflector_stop(rctx);
            return -ENOMEM;
        }

        /* Launch worker on GCD queue */
        dispatch_group_enter(rctx->worker_group);
        wctx->thread_started = true;
        dispatch_async(rctx->worker_queues[i], ^{
          worker_loop(wctx);
          dispatch_group_leave(rctx->worker_group);
        });
#else
        /* Create pthread (store TID for joining later) */
        int thread_rc = pthread_create(&rctx->worker_tids[i], NULL, worker_thread, wctx);
        if (thread_rc != 0) {
            reflector_log(LOG_ERROR, "Failed to create worker thread %d", i);
            reflector_stop(rctx);
            return -thread_rc;
        }
        wctx->thread_started = true;
#endif
    }

    reflector_log(LOG_INFO, "Reflector started with %d workers", rctx->num_workers);
    return 0;
}

/* Stop reflector */
void reflector_stop(reflector_ctx_t *rctx)
{
    rctx->running = false;

    if (rctx->workers) {
        for (int i = 0; i < rctx->num_workers; i++) {
            rctx->workers[i].running = false;
        }

#ifdef __APPLE__
        /* Wait for all GCD workers to finish */
        if (rctx->worker_group) {
            dispatch_group_wait(rctx->worker_group, DISPATCH_TIME_FOREVER);
        }
#else
        /* Wait for all pthread workers to exit */
        if (rctx->worker_tids) {
            for (int i = 0; i < rctx->num_workers; i++) {
                if (rctx->workers[i].thread_started) {
                    pthread_join(rctx->worker_tids[i], NULL);
                }
            }
        }
#endif

        if (rctx->promiscuous_fd >= 0) {
            close(rctx->promiscuous_fd);
            rctx->promiscuous_fd = -1;
        }
        reflector_stop_listening(rctx);

        reflector_get_stats(rctx, &rctx->global_stats);

        /* Cleanup platform contexts */
        for (int i = 0; i < rctx->num_workers; i++) {
            if (rctx->workers[i].pctx && platform_ops && platform_ops->cleanup) {
                platform_ops->cleanup(&rctx->workers[i]);
            }
            if (rctx->workers[i].stats_mutex_initialized) {
                pthread_mutex_destroy(&rctx->workers[i].stats_mutex);
            }
        }

#ifdef __APPLE__
        /* Release GCD resources */
        if (rctx->worker_queues) {
            for (int i = 0; i < rctx->num_workers; i++) {
                if (rctx->worker_queues[i]) {
                    dispatch_release(rctx->worker_queues[i]);
                }
            }
            free(rctx->worker_queues);
            rctx->worker_queues = NULL;
        }
        if (rctx->worker_group) {
            dispatch_release(rctx->worker_group);
            rctx->worker_group = NULL;
        }
#else
        free(rctx->worker_tids);
        rctx->worker_tids = NULL;
#endif

#if HAVE_AF_XDP
        stem_xdp_reflect_close(rctx->xdp_reflect);
        rctx->xdp_reflect = NULL;
#endif

        free(rctx->workers);
        free(rctx->platform_contexts);
        rctx->workers           = NULL;
        rctx->platform_contexts = NULL;
    }

    reflector_log(LOG_INFO, "Reflector stopped");
}

/* Cleanup reflector */
void reflector_cleanup(reflector_ctx_t *rctx)
{
    if (rctx->running) {
        reflector_stop(rctx);
    }
}

void reflector_get_packet_path(const reflector_ctx_t *rctx, stem_packet_path_t *path)
{
    *path                  = rctx->packet_path;
    path->realtime_workers = 0;
    if (!rctx->workers) {
        return;
    }
    for (int i = 0; i < rctx->num_workers; i++) {
        if (atomic_load(&rctx->workers[i].realtime_rc) == 0) {
            path->realtime_workers++;
        }
    }
}

/* Atomic load helper for 64-bit values (thread-safe stats reading) */
#define ATOMIC_LOAD64(x) __atomic_load_n(&(x), __ATOMIC_RELAXED)

/* Caller holds the worker's stats_mutex. */
static uint64_t take_kernel_drops(const worker_ctx_t *worker)
{
    if (!worker->pctx || !platform_ops || !platform_ops->take_kernel_drops) {
        return 0;
    }
    return platform_ops->take_kernel_drops(worker);
}

bool reflector_frame_elsewhere(const reflector_ctx_t *rctx, uint8_t mac[6])
{
#ifdef __linux__
    return rctx->elsewhere_fd >= 0 && recv(rctx->elsewhere_fd, mac, 6, MSG_DONTWAIT) == 6;
#else
    (void)rctx;
    (void)mac;
    return false;
#endif
}

void reflector_stop_listening(reflector_ctx_t *rctx)
{
    if (rctx->elsewhere_fd >= 0) {
        close(rctx->elsewhere_fd);
        rctx->elsewhere_fd = -1;
    }
}

/* Get aggregated statistics (thread-safe) */
void reflector_get_stats(const reflector_ctx_t *rctx, reflector_stats_t *stats)
{
    if (!rctx->workers) {
        *stats = rctx->global_stats;
        return;
    }
    memset(stats, 0, sizeof(*stats));

    for (int i = 0; i < rctx->num_workers; i++) {
        worker_ctx_t *worker = &rctx->workers[i];
        if (!worker->stats_mutex_initialized) {
            continue;
        }
        const reflector_stats_t *ws = &worker->stats;
        pthread_mutex_lock(&worker->stats_mutex);
        worker->stats.packets_dropped += take_kernel_drops(worker);

        /* Basic packet counters - use atomic loads for thread safety */
        stats->packets_received += ATOMIC_LOAD64(ws->packets_received);
        stats->packets_reflected += ATOMIC_LOAD64(ws->packets_reflected);
        stats->packets_dropped += ATOMIC_LOAD64(ws->packets_dropped);
        stats->bytes_received += ATOMIC_LOAD64(ws->bytes_received);
        stats->bytes_reflected += ATOMIC_LOAD64(ws->bytes_reflected);

        /* Per-signature counters */
        stats->sig_probeot_count += ATOMIC_LOAD64(ws->sig_probeot_count);
        stats->sig_dataot_count += ATOMIC_LOAD64(ws->sig_dataot_count);
        stats->sig_latency_count += ATOMIC_LOAD64(ws->sig_latency_count);
        stats->sig_rfc2544_count += ATOMIC_LOAD64(ws->sig_rfc2544_count);
        stats->sig_y1564_count += ATOMIC_LOAD64(ws->sig_y1564_count);
        stats->sig_msn_count += ATOMIC_LOAD64(ws->sig_msn_count);
        stats->sig_unknown_count += ATOMIC_LOAD64(ws->sig_unknown_count);
        stats->broadcast_answers += ATOMIC_LOAD64(ws->broadcast_answers);
        stats->broadcast_bytes += ATOMIC_LOAD64(ws->broadcast_bytes);

        /* Error counters */
        stats->err_invalid_mac += ATOMIC_LOAD64(ws->err_invalid_mac);
        stats->err_invalid_ethertype += ATOMIC_LOAD64(ws->err_invalid_ethertype);
        stats->err_invalid_protocol += ATOMIC_LOAD64(ws->err_invalid_protocol);
        stats->err_invalid_signature += ATOMIC_LOAD64(ws->err_invalid_signature);
        stats->err_too_short += ATOMIC_LOAD64(ws->err_too_short);
        stats->err_tx_failed += ATOMIC_LOAD64(ws->err_tx_failed);
        stats->err_nomem += ATOMIC_LOAD64(ws->err_nomem);

        /* Legacy error counters */
        stats->rx_invalid += ATOMIC_LOAD64(ws->rx_invalid);
        stats->rx_nomem += ATOMIC_LOAD64(ws->rx_nomem);
        stats->tx_errors += ATOMIC_LOAD64(ws->tx_errors);

        /* Aggregate latency statistics */
        uint64_t lat_count = ATOMIC_LOAD64(ws->latency.count);
        if (lat_count > 0) {
            stats->latency.count += lat_count;
            stats->latency.total_ns += ATOMIC_LOAD64(ws->latency.total_ns);

            uint64_t lat_min = ATOMIC_LOAD64(ws->latency.min_ns);
            uint64_t lat_max = ATOMIC_LOAD64(ws->latency.max_ns);

            /* Update min/max across all workers */
            if (stats->latency.count == lat_count) {
                /* First worker with latency data */
                stats->latency.min_ns = lat_min;
                stats->latency.max_ns = lat_max;
            } else {
                if (lat_min < stats->latency.min_ns) {
                    stats->latency.min_ns = lat_min;
                }
                if (lat_max > stats->latency.max_ns) {
                    stats->latency.max_ns = lat_max;
                }
            }
        }
        pthread_mutex_unlock(&worker->stats_mutex);
    }

#if HAVE_AF_XDP
    struct stem_xdp_reflect_stats k;
    if (rctx->xdp_reflect && stem_xdp_reflect_read_stats(rctx->xdp_reflect, &k) == 0) {
        stats->packets_received += k.received;
        stats->packets_reflected += k.reflected;
        stats->packets_dropped += k.dropped;
        stats->bytes_received += k.bytes_received;
        stats->bytes_reflected += k.bytes_reflected;
        stats->sig_probeot_count += k.sig[SIG_TYPE_PROBEOT];
        stats->sig_dataot_count += k.sig[SIG_TYPE_DATAOT];
        stats->sig_latency_count += k.sig[SIG_TYPE_LATENCY];
        stats->sig_rfc2544_count += k.sig[SIG_TYPE_RFC2544];
        stats->sig_y1564_count += k.sig[SIG_TYPE_Y1564];
        stats->sig_msn_count += k.sig[SIG_TYPE_MSN];
        stats->sig_unknown_count += k.sig[SIG_TYPE_UNKNOWN];
        stats->broadcast_answers += k.sig[SIG_TYPE_BROADCAST];
        stats->broadcast_bytes += k.bytes_broadcast;
    }
#endif

    /* Calculate average latency */
    if (stats->latency.count > 0) {
        stats->latency.avg_ns = (double)stats->latency.total_ns / (double)stats->latency.count;
    }
}

/* Reset statistics */
void reflector_reset_stats(reflector_ctx_t *rctx)
{
    if (!rctx) {
        return;
    }
    if (rctx->workers) {
        for (int i = 0; i < rctx->num_workers; i++) {
            if (!rctx->workers[i].stats_mutex_initialized) {
                continue;
            }
            pthread_mutex_lock(&rctx->workers[i].stats_mutex);
            (void)take_kernel_drops(&rctx->workers[i]);
            memset(&rctx->workers[i].stats, 0, sizeof(reflector_stats_t));
            pthread_mutex_unlock(&rctx->workers[i].stats_mutex);
        }
    }
#if HAVE_AF_XDP
    if (rctx->xdp_reflect) {
        (void)stem_xdp_reflect_reset_stats(rctx->xdp_reflect);
    }
#endif
    memset(&rctx->global_stats, 0, sizeof(reflector_stats_t));
}

/* Set configuration */
int reflector_set_config(reflector_ctx_t *rctx, const reflector_config_t *config)
{
    if (!rctx || !config) {
        return -1;
    }

    /* Cannot change config while running */
    if (rctx->running) {
        reflector_log(LOG_ERROR, "Cannot change configuration while running");
        return -1;
    }

    memcpy(&rctx->config, config, sizeof(reflector_config_t));

    /* Cap num_workers to reasonable maximum */
    if (rctx->config.num_workers > MAX_WORKERS) {
        reflector_log(LOG_WARN, "Capping num_workers from %d to %d", rctx->config.num_workers,
                      MAX_WORKERS);
        rctx->config.num_workers = MAX_WORKERS;
    }
    if (rctx->config.num_workers < 1) {
        rctx->config.num_workers = 1;
    }

    return 0;
}

int reflector_update_filter(reflector_ctx_t *rctx, uint16_t port, sig_filter_t signature_filter)
{
    if (!rctx) {
        return -EINVAL;
    }
    if (rctx->running) {
        return -EBUSY;
    }
    rctx->config.ito_port   = port;
    rctx->config.sig_filter = signature_filter;
    return 0;
}

int reflector_set_broadcast_session(reflector_ctx_t *rctx, const uint8_t *peer,
                                    const uint8_t key[BROADCAST_KEY_LEN], uint64_t for_ns)
{
    if (!rctx) {
        return -EINVAL;
    }
    /* Off before anything changes, so no frame meets half of the new session. */
    reflector_config_t *c = &rctx->config;
    if (peer != NULL && ((peer[0] & 0x01) != 0 || memcmp(peer, c->mac, sizeof(c->mac)) == 0)) {
        return -EINVAL; /* An answer goes to one other interface */
    }
    __atomic_store_n(&c->broadcast_session, false, __ATOMIC_RELEASE);
    int err = 0;
#ifdef __linux__
    err = rctx->xdp_reflect ? stem_xdp_reflect_set_config(rctx->xdp_reflect, c) : 0;
#endif
    if (err != 0 || peer == NULL) {
        return err;
    }
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now) != 0) {
        return -errno;
    }
    c->broadcast_key      = stem_broadcast_key(key);
    c->broadcast_until_ns = (uint64_t)now.tv_sec * 1000000000ULL + (uint64_t)now.tv_nsec + for_ns;
    memcpy(c->broadcast_peer, peer, sizeof(c->broadcast_peer));
    __atomic_store_n(&c->broadcast_session, true, __ATOMIC_RELEASE);
#ifdef __linux__
    err = rctx->xdp_reflect ? stem_xdp_reflect_set_config(rctx->xdp_reflect, c) : 0;
    if (err != 0) {
        __atomic_store_n(&c->broadcast_session, false, __ATOMIC_RELEASE);
    }
#endif
    return err;
}

/* Get configuration */
void reflector_get_config(const reflector_ctx_t *rctx, reflector_config_t *config)
{
    if (!rctx || !config) {
        return;
    }

    memcpy(config, &rctx->config, sizeof(reflector_config_t));
}

const platform_ops_t *get_platform_ops(void)
{
    return platform_ops;
}
