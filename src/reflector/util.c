/*
 * util.c - Utility functions for interface management and system queries
 *
 * Copyright (c) 2025 Kris Armstrong
 */

#include <errno.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>
#include <netinet/in.h>
#include <sys/ioctl.h>
#include <sys/socket.h>

#include <net/if.h>
#include <pthread.h>
#include <sched.h>
#include <unistd.h>

/* Safe string copy macro - uses strlcpy on macOS, manual null termination elsewhere */
#ifdef __APPLE__
#define SAFE_STRNCPY(dst, src, size) strlcpy(dst, src, size)
#else
#define SAFE_STRNCPY(dst, src, size)   \
    do {                               \
        strncpy(dst, src, (size) - 1); \
        (dst)[(size) - 1] = '\0';      \
    } while (0)
#endif

#ifdef __linux__
#include <linux/bpf.h>
#include <linux/ethtool.h>
#include <linux/if_ether.h>
#include <linux/sockios.h>

#define XDP_VLAN_HLEN 4
#endif

#ifdef __APPLE__
#include <ifaddrs.h>
#include <net/if_dl.h>
#endif

#include "reflector.h"
#include "stem_errno.h"

/* Current log level */
static log_level_t current_log_level = LOG_INFO;

/*
 * Set logging level
 */
void reflector_set_log_level(log_level_t level)
{
    current_log_level = level;
}

/*
 * Logging function
 */
void reflector_log(log_level_t level, const char *fmt, ...)
{
    if (level < current_log_level) {
        return;
    }

    const char *level_str[] = {
        [LOG_DEBUG] = "DEBUG", [LOG_INFO] = "INFO", [LOG_WARN] = "WARN", [LOG_ERROR] = "ERROR"};

    struct timespec ts;
    if (clock_gettime(CLOCK_REALTIME, &ts) < 0) {
        ts.tv_sec  = 0;
        ts.tv_nsec = 0;
    }

    fprintf(stderr, "[%ld.%06ld] [%s] ", ts.tv_sec, ts.tv_nsec / 1000, level_str[level]);

    va_list args;
    va_start(args, fmt);
    vfprintf(stderr, fmt, args);
    va_end(args);

    fprintf(stderr, "\n");
}

/*
 * Get interface index from name
 */
int get_interface_index(const char *ifname)
{
    unsigned int ifindex = if_nametoindex(ifname);
    if (ifindex == 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Interface %s not found: %s", ifname, stem_strerror(saved_errno));
        errno = saved_errno;
        return -1;
    }
    return (int)ifindex;
}

/*
 * Get MAC address of interface
 */
int get_interface_mac(const char *ifname, uint8_t mac[6])
{
#ifdef __linux__
    int          fd;
    int          ret;
    struct ifreq ifr;

    fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Failed to create socket: %s", stem_strerror(saved_errno));
        errno = saved_errno;
        return -1;
    }

    memset(&ifr, 0, sizeof(ifr));
    SAFE_STRNCPY(ifr.ifr_name, ifname, IFNAMSIZ);

    ret = ioctl(fd, SIOCGIFHWADDR, &ifr);
    if (ret < 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Failed to get MAC address for %s: %s", ifname,
                      stem_strerror(saved_errno));
        close(fd);
        errno = saved_errno;
        return -1;
    }

    memcpy(mac, ifr.ifr_hwaddr.sa_data, 6);
    close(fd);

#elif defined(__APPLE__)
    /* macOS uses getifaddrs() to get MAC address */
    struct ifaddrs *ifap, *ifaptr;

    if (getifaddrs(&ifap) != 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Failed to get interface list: %s", stem_strerror(saved_errno));
        errno = saved_errno;
        return -1;
    }

    for (ifaptr = ifap; ifaptr != NULL; ifaptr = ifaptr->ifa_next) {
        if (strcmp(ifaptr->ifa_name, ifname) == 0 && ifaptr->ifa_addr != NULL &&
            ifaptr->ifa_addr->sa_family == AF_LINK) {
            struct sockaddr_dl *sdl = (struct sockaddr_dl *)ifaptr->ifa_addr;
            memcpy(mac, LLADDR(sdl), 6);
            freeifaddrs(ifap);

            reflector_log(LOG_DEBUG, "Interface %s MAC: %02x:%02x:%02x:%02x:%02x:%02x", ifname,
                          mac[0], mac[1], mac[2], mac[3], mac[4], mac[5]);
            return 0;
        }
    }

    freeifaddrs(ifap);
    reflector_log(LOG_ERROR, "Failed to find MAC address for %s", ifname);
    return -1;
#endif

    reflector_log(LOG_DEBUG, "Interface %s MAC: %02x:%02x:%02x:%02x:%02x:%02x", ifname, mac[0],
                  mac[1], mac[2], mac[3], mac[4], mac[5]);

    return 0;
}

#ifdef __linux__
/*
 * The interface MTU, which sizes the receive buffers: a frame larger than its
 * buffer is truncated or dropped, never reflected (D-STEM-106).
 */
int get_interface_mtu(const char *ifname)
{
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return -errno;
    }
    struct ifreq ifr = {0};
    SAFE_STRNCPY(ifr.ifr_name, ifname, IFNAMSIZ);
    int rc = ioctl(fd, SIOCGIFMTU, &ifr) < 0 ? -errno : ifr.ifr_mtu;
    close(fd);
    return rc;
}
#endif

/*
 * Get number of RX queues for interface
 * Returns 1 if unable to determine (fallback)
 */
int get_num_rx_queues(const char *ifname)
{
#ifdef __linux__
    int                     fd;
    int                     ret;
    struct ifreq            ifr;
    struct ethtool_channels channels;

    fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        reflector_log(LOG_WARN, "Failed to create socket for queue query, assuming 1 queue");
        return 1;
    }

    memset(&ifr, 0, sizeof(ifr));
    strncpy(ifr.ifr_name, ifname, IFNAMSIZ - 1);

    memset(&channels, 0, sizeof(channels));
    channels.cmd = ETHTOOL_GCHANNELS;
    ifr.ifr_data = (char *)&channels;

    ret = ioctl(fd, SIOCETHTOOL, &ifr);
    close(fd);

    if (ret < 0) {
        int saved_errno = errno;
        reflector_log(LOG_WARN, "Failed to query channels for %s, assuming 1 queue: %s", ifname,
                      stem_strerror(saved_errno));
        errno = saved_errno;
        return 1;
    }

    /* Use combined channels if available, otherwise RX channels */
    int num_queues = channels.combined_count ? channels.combined_count : channels.rx_count;

    if (num_queues == 0) {
        num_queues = 1;
    }

    reflector_log(LOG_DEBUG, "Interface %s has %d RX queues", ifname, num_queues);
    return num_queues;
#else
    /* macOS doesn't expose queue information */
    (void)ifname;
    return 1;
#endif
}

#ifdef __linux__
/*
 * Whether the interface is a veth. A frame a veth sends with native XDP_TX is
 * dropped unless its peer runs NAPI (GRO on, or an XDP program of its own),
 * which nothing on this end can see or change; generic XDP_TX goes through
 * the peer's normal receive path and always arrives.
 */
bool interface_is_veth(const char *ifname)
{
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return false;
    }
    struct ethtool_drvinfo info = {.cmd = ETHTOOL_GDRVINFO};
    struct ifreq           ifr  = {.ifr_data = (char *)&info};
    SAFE_STRNCPY(ifr.ifr_name, ifname, IFNAMSIZ);
    bool veth = ioctl(fd, SIOCETHTOOL, &ifr) == 0 && strcmp(info.driver, "veth") == 0;
    close(fd);
    return veth;
}

/*
 * Whether the interface's largest frame fits one XDP frame, for both XDP
 * rungs. The kernel caps a UMEM frame at one page and reserves
 * XDP_PACKET_HEADROOM in it, so AF_XDP drops a larger packet before it reaches
 * the socket; the in-kernel program declares no multi-buffer support and sums
 * no longer a checksum span than one such frame holds. Jumbo frames take
 * AF_PACKET, whose ring is sized from the MTU (D-STEM-106). The MAC header
 * allows two VLAN tags.
 */
int xdp_check_mtu(const reflector_config_t *cfg, stem_xdp_failure_t *fail)
{
    uint32_t room = (uint32_t)cfg->frame_size - XDP_PACKET_HEADROOM;
    uint32_t need = ETH_HLEN + 2 * XDP_VLAN_HLEN + (uint32_t)cfg->mtu;
    if (need <= room) {
        return 0;
    }
    reflector_log(LOG_INFO, "MTU %d of %s exceeds the %u bytes an XDP frame holds", cfg->mtu,
                  cfg->ifname, room);
    *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_MTU, .err = EMSGSIZE};
    return -EMSGSIZE;
}
#endif

#ifdef __linux__
/*
 * Choose the CPU for one worker from the CPUs this thread may run on, or -1
 * to leave placement to the scheduler.
 *
 * A single worker is not pinned: pinning it to one CPU stops the scheduler
 * moving it off a busy one, and the old `queue_id % nproc` rule always asked
 * for CPU 0, the CPU most hosts load with interrupts and housekeeping. Several
 * workers each get a distinct allowed CPU, CPU 0 last.
 */
int pick_worker_cpu(const cpu_set_t *allowed, int worker_id, int num_workers)
{
    if (num_workers <= 1 || worker_id < 0) {
        return -1;
    }
    int cpus[CPU_SETSIZE];
    int count = 0;
    for (int cpu = 1; cpu < CPU_SETSIZE; cpu++) {
        if (CPU_ISSET(cpu, allowed)) {
            cpus[count++] = cpu;
        }
    }
    if (CPU_ISSET(0, allowed)) {
        cpus[count++] = 0;
    }
    if (count == 0) {
        return -1;
    }
    return cpus[worker_id % count];
}
#endif

int select_worker_cpu(int worker_id, int num_workers)
{
#ifdef __linux__
    cpu_set_t allowed;
    CPU_ZERO(&allowed);
    if (sched_getaffinity(0, sizeof(allowed), &allowed) != 0) {
        return -1;
    }
    return pick_worker_cpu(&allowed, worker_id, num_workers);
#else
    (void)worker_id;
    (void)num_workers;
    return -1;
#endif
}

/*
 * Run the calling worker at SCHED_FIFO. Returns 0 or the errno.
 *
 * The worker blocks while its ring is empty. At SCHED_OTHER a frame then
 * waits for its thread to win the CPU back from whatever else runs there,
 * which put millisecond spikes into the latency a tester measured through the
 * reflector; a blocked real-time thread runs the moment its frame arrives.
 * Spinning instead was measured worse under load (ADR-0014). Priority 10 is
 * above every normal task and below the kernel's own real-time threads, and
 * a thread that blocks stays far inside the kernel's real-time throttle. The
 * service grants it with LimitRTPRIO; a container also needs its host to
 * allow it, and without that the worker keeps running at normal priority.
 */
int worker_set_realtime(void)
{
#ifdef __linux__
    struct sched_param param = {.sched_priority = WORKER_RT_PRIORITY};
    return pthread_setschedparam(pthread_self(), SCHED_FIFO, &param);
#else
    return ENOTSUP;
#endif
}

/*
 * Get high-resolution timestamp in nanoseconds
 */
uint64_t get_timestamp_ns(void)
{
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts) < 0) {
        return 0; /* Fallback on error */
    }
    return (uint64_t)ts.tv_sec * 1000000000ULL + ts.tv_nsec;
}

/*
 * Set interface promiscuous mode
 */
int set_interface_promisc(const char *ifname, bool enable)
{
    int          fd;
    int          ret;
    struct ifreq ifr;

    fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Failed to create socket: %s", stem_strerror(saved_errno));
        errno = saved_errno;
        return -1;
    }

    memset(&ifr, 0, sizeof(ifr));
    SAFE_STRNCPY(ifr.ifr_name, ifname, IFNAMSIZ);

    /* Get current flags */
    ret = ioctl(fd, SIOCGIFFLAGS, &ifr);
    if (ret < 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Failed to get interface flags: %s", stem_strerror(saved_errno));
        close(fd);
        errno = saved_errno;
        return -1;
    }

    /* Modify promiscuous flag */
    if (enable) {
        ifr.ifr_flags |= IFF_PROMISC;
    } else {
        ifr.ifr_flags &= ~IFF_PROMISC;
    }

    /* Set new flags */
    ret = ioctl(fd, SIOCSIFFLAGS, &ifr);
    if (ret < 0) {
        int saved_errno = errno;
        reflector_log(LOG_ERROR, "Failed to set interface flags: %s", stem_strerror(saved_errno));
        close(fd);
        errno = saved_errno;
        return -1;
    }

    close(fd);
    reflector_log(LOG_DEBUG, "Interface %s promiscuous mode: %s", ifname,
                  enable ? "enabled" : "disabled");
    return 0;
}

/*
 * Check if interface is up
 */
bool is_interface_up(const char *ifname)
{
    int          fd;
    int          ret;
    struct ifreq ifr;

    fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return false;
    }

    memset(&ifr, 0, sizeof(ifr));
    SAFE_STRNCPY(ifr.ifr_name, ifname, IFNAMSIZ);

    ret = ioctl(fd, SIOCGIFFLAGS, &ifr);
    close(fd);

    if (ret < 0) {
        return false;
    }

    return (ifr.ifr_flags & IFF_UP) != 0;
}
