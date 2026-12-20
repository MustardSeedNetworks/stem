/*
 * Privileges an AF_XDP socket needs, checked before anything is loaded.
 *
 * Stem loads its own XDP program (stem_xsk_prog.h): creating the XSKMAP and
 * loading the program need CAP_BPF and CAP_NET_ADMIN, the socket needs
 * CAP_NET_RAW. CAP_SYS_ADMIN stands in for the first two, as in the kernel.
 * Without the check the first refusal is a bare EPERM from the map create,
 * which names nothing (stem#1747).
 */

#ifndef STEM_XDP_CAPS_H
#define STEM_XDP_CAPS_H

#include <errno.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>

#include <linux/bpf.h>
#include <linux/capability.h>
#include <linux/if_ether.h>
#include <sys/resource.h>
#include <sys/syscall.h>
#include <sys/utsname.h>

#include <unistd.h>

#include "stem_packet_path.h"

#define STEM_XDP_CAPS_NEEDED "AF_XDP needs CAP_BPF, CAP_NET_ADMIN and CAP_NET_RAW"

static inline bool stem_cap_effective(const struct __user_cap_data_struct *data, unsigned cap)
{
    return (data[cap / 32].effective & (UINT32_C(1) << (cap % 32))) != 0;
}

/* 0 when this thread may open an AF_XDP socket, -EPERM when a capability is
 * missing, or the negated capget() errno. */
static inline int stem_xdp_caps_check(void)
{
    struct __user_cap_header_struct hdr = {.version = _LINUX_CAPABILITY_VERSION_3, .pid = 0};
    struct __user_cap_data_struct   data[_LINUX_CAPABILITY_U32S_3] = {0};

    if (syscall(SYS_capget, &hdr, data) != 0) {
        return -errno;
    }
    bool sys_admin = stem_cap_effective(data, CAP_SYS_ADMIN);
    bool bpf       = sys_admin || stem_cap_effective(data, CAP_BPF);
    bool net_admin = sys_admin || stem_cap_effective(data, CAP_NET_ADMIN);
    return bpf && net_admin && stem_cap_effective(data, CAP_NET_RAW) ? 0 : -EPERM;
}

/* Whether a kernel release string ("6.8.0-51-generic") is at least 5.9, the
 * first with BPF-link XDP attach. An unparsable release is given the benefit
 * of the doubt: the attach itself then reports what is wrong. */
static inline bool stem_kernel_release_has_xdp_link(const char *release)
{
    int major = 0;
    int minor = 0;
    if (sscanf(release, "%d.%d", &major, &minor) != 2) {
        return true;
    }
    return major > 5 || (major == 5 && minor >= 9);
}

/* Whether the UMEM a dataplane is about to register fits RLIMIT_MEMLOCK.
 * CAP_IPC_LOCK lifts the limit, as in the kernel's xdp_umem_account_pages. */
static inline bool stem_memlock_fits(const struct rlimit *lim, bool ipc_lock, uint64_t umem_bytes)
{
    return ipc_lock || lim->rlim_cur == RLIM_INFINITY || (uint64_t)lim->rlim_cur >= umem_bytes;
}

#define STEM_XDP_VLAN_HLEN 4

/* Whether a packet at `mtu` fits one UMEM frame of `frame_size` bytes. The
 * kernel caps a UMEM frame at one page and reserves XDP_PACKET_HEADROOM in it,
 * so a larger packet is dropped before it reaches the socket and cannot be
 * copied into a frame to send. The MAC header allows two VLAN tags. */
static inline bool stem_xdp_mtu_fits(uint32_t frame_size, int mtu)
{
    return ETH_HLEN + 2 * STEM_XDP_VLAN_HLEN + (uint32_t)mtu <= frame_size - XDP_PACKET_HEADROOM;
}

/* Everything that can be known about XDP before anything is loaded: the
 * kernel, the capabilities, and whether `umem_bytes` of UMEM fits the
 * memory-lock limit. 0, or the negated errno with the failed step in `fail`. */
static inline int stem_xdp_precheck(uint64_t umem_bytes, stem_xdp_failure_t *fail)
{
    struct utsname uts;
    if (uname(&uts) == 0 && !stem_kernel_release_has_xdp_link(uts.release)) {
        *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_KERNEL, .err = ENOSYS};
        return -ENOSYS;
    }

    int caps = stem_xdp_caps_check();
    if (caps < 0) {
        *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_CAPS, .err = -caps};
        return caps;
    }

    struct __user_cap_header_struct hdr = {.version = _LINUX_CAPABILITY_VERSION_3, .pid = 0};
    struct __user_cap_data_struct   data[_LINUX_CAPABILITY_U32S_3] = {0};
    bool ipc_lock = syscall(SYS_capget, &hdr, data) == 0 && stem_cap_effective(data, CAP_IPC_LOCK);
    struct rlimit lim;
    if (getrlimit(RLIMIT_MEMLOCK, &lim) == 0 && !stem_memlock_fits(&lim, ipc_lock, umem_bytes)) {
        *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_UMEM, .err = ENOBUFS};
        return -ENOBUFS;
    }

    *fail = (stem_xdp_failure_t){.stage = STEM_XDP_STAGE_NONE, .err = 0};
    return 0;
}

#endif /* STEM_XDP_CAPS_H */
