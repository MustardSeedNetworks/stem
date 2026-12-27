/*
 * test_xdp_caps.c - the AF_XDP capability check names what is missing (#1747)
 *
 * Stem loads its own XDP program, so CAP_BPF, CAP_NET_ADMIN and CAP_NET_RAW
 * are enough, and CAP_SYS_ADMIN stands in for the first two as in the kernel.
 * stem_xdp_caps_check() must accept exactly the sets the kernel accepts. Root
 * runs (`sudo make c-test`) exercise each set by lowering the effective
 * capabilities; an unprivileged run checks the refusal only.
 */

#include <stdint.h>

#include "../../include/stem_errno.h"
#include "../../include/stem_xdp_caps.h"
#include "test_framework.h"

typedef struct __user_cap_data_struct cap_data_t[_LINUX_CAPABILITY_U32S_3];

static struct __user_cap_header_struct cap_header(void)
{
    struct __user_cap_header_struct hdr = {.version = _LINUX_CAPABILITY_VERSION_3, .pid = 0};
    return hdr;
}

static int read_caps(cap_data_t data)
{
    struct __user_cap_header_struct hdr = cap_header();
    return (int)syscall(SYS_capget, &hdr, data);
}

static int write_caps(const cap_data_t data)
{
    struct __user_cap_header_struct hdr = cap_header();
    return (int)syscall(SYS_capset, &hdr, data);
}

/* Lower the effective set to `caps` (each must be permitted) and run the check. */
static int check_with(const cap_data_t permitted, const unsigned *caps, int ncaps)
{
    cap_data_t data;
    memcpy(data, permitted, sizeof(data));
    data[0].effective = 0;
    data[1].effective = 0;
    for (int i = 0; i < ncaps; i++) {
        data[caps[i] / 32].effective |= UINT32_C(1) << (caps[i] % 32);
    }
    if (write_caps(data) != 0) {
        return -1000 - errno;
    }
    int ret = stem_xdp_caps_check();
    (void)write_caps(permitted);
    return ret;
}

static cap_data_t original;

/* The set the packaged service runs with. */
TEST(accepts_bpf_without_sys_admin)
{
    const unsigned caps[] = {CAP_NET_RAW, CAP_NET_ADMIN, CAP_BPF};
    ASSERT_EQ(0, check_with(original, caps, 3));
}

TEST(accepts_sys_admin_for_bpf_and_net_admin)
{
    const unsigned caps[] = {CAP_NET_RAW, CAP_SYS_ADMIN};
    ASSERT_EQ(0, check_with(original, caps, 2));
}

TEST(refuses_missing_bpf)
{
    const unsigned caps[] = {CAP_NET_RAW, CAP_NET_ADMIN, CAP_PERFMON};
    ASSERT_EQ(-EPERM, check_with(original, caps, 3));
}

TEST(refuses_missing_net_admin)
{
    const unsigned caps[] = {CAP_NET_RAW, CAP_BPF};
    ASSERT_EQ(-EPERM, check_with(original, caps, 2));
}

TEST(refuses_missing_net_raw)
{
    const unsigned caps[] = {CAP_NET_ADMIN, CAP_BPF, CAP_SYS_ADMIN};
    ASSERT_EQ(-EPERM, check_with(original, caps, 3));
}

TEST(refuses_unprivileged)
{
    ASSERT_EQ(-EPERM, stem_xdp_caps_check());
}

/* Kernel 5.9 added BPF-link XDP attach, which the dataplane needs. An
 * unparsable release is let through: the attach itself then reports. */
TEST(kernel_release_gate)
{
    ASSERT_TRUE(!stem_kernel_release_has_xdp_link("5.4.0-150-generic"));
    ASSERT_TRUE(!stem_kernel_release_has_xdp_link("5.8.18"));
    ASSERT_TRUE(stem_kernel_release_has_xdp_link("5.9.0"));
    ASSERT_TRUE(stem_kernel_release_has_xdp_link("5.15.0-91-generic"));
    ASSERT_TRUE(stem_kernel_release_has_xdp_link("6.17.0-1-pve"));
    ASSERT_TRUE(!stem_kernel_release_has_xdp_link("4.19.0"));
    ASSERT_TRUE(stem_kernel_release_has_xdp_link("unknown"));
}

/* The UMEM is charged against RLIMIT_MEMLOCK unless CAP_IPC_LOCK lifts it. */
TEST(memlock_gate)
{
    const uint64_t umem      = UINT64_C(64) << 20;
    struct rlimit  low       = {.rlim_cur = 8 << 20, .rlim_max = 8 << 20};
    struct rlimit  exact     = {.rlim_cur = 64 << 20, .rlim_max = 64 << 20};
    struct rlimit  unlimited = {.rlim_cur = RLIM_INFINITY, .rlim_max = RLIM_INFINITY};
    ASSERT_TRUE(!stem_memlock_fits(&low, false, umem));
    ASSERT_TRUE(stem_memlock_fits(&low, true, umem));
    ASSERT_TRUE(stem_memlock_fits(&exact, false, umem));
    ASSERT_TRUE(stem_memlock_fits(&unlimited, false, umem));
}

/* A fallback is a warning in the log only when XDP was tried and refused. */
TEST(only_a_refusal_counts_as_tried)
{
    const stem_xdp_stage_t tried[]   = {STEM_XDP_STAGE_UMEM, STEM_XDP_STAGE_LOAD,
                                        STEM_XDP_STAGE_ATTACH, STEM_XDP_STAGE_BIND};
    const stem_xdp_stage_t untried[] = {STEM_XDP_STAGE_NONE,   STEM_XDP_STAGE_NOT_BUILT,
                                        STEM_XDP_STAGE_KERNEL, STEM_XDP_STAGE_CAPS,
                                        STEM_XDP_STAGE_MTU,    STEM_XDP_STAGE_LIBRARY};
    for (size_t i = 0; i < sizeof(tried) / sizeof(tried[0]); i++) {
        ASSERT_TRUE(stem_xdp_was_tried(tried[i]));
    }
    for (size_t i = 0; i < sizeof(untried) / sizeof(untried[0]); i++) {
        ASSERT_TRUE(!stem_xdp_was_tried(untried[i]));
    }
}

static int cause_of(stem_xdp_stage_t in_kernel, stem_xdp_stage_t af_xdp)
{
    return (int)stem_xdp_cause((stem_xdp_failure_t){.stage = in_kernel},
                               (stem_xdp_failure_t){.stage = af_xdp})
        .stage;
}

/* Installing libxdp would not help where the kernel refused the program itself. */
TEST(a_refused_program_is_the_cause_and_not_libxdp)
{
    ASSERT_EQ(STEM_XDP_STAGE_LOAD, cause_of(STEM_XDP_STAGE_LOAD, STEM_XDP_STAGE_LIBRARY));
    ASSERT_EQ(STEM_XDP_STAGE_LIBRARY, cause_of(STEM_XDP_STAGE_NONE, STEM_XDP_STAGE_LIBRARY));
    ASSERT_EQ(STEM_XDP_STAGE_BIND, cause_of(STEM_XDP_STAGE_LOAD, STEM_XDP_STAGE_BIND));
    ASSERT_EQ(STEM_XDP_STAGE_ATTACH, cause_of(STEM_XDP_STAGE_ATTACH, STEM_XDP_STAGE_NONE));
}

/* A UMEM frame is one page less XDP_PACKET_HEADROOM, and the packet in it
 * carries a MAC header with up to two VLAN tags: 4096 - 256 - 22 = 3818 is the
 * largest MTU that fits. A jumbo MTU takes AF_PACKET (D-STEM-106, D-STEM-108). */
TEST(mtu_gate)
{
    ASSERT_TRUE(stem_xdp_mtu_fits(4096, 1500));
    ASSERT_TRUE(stem_xdp_mtu_fits(4096, 3818));
    ASSERT_TRUE(!stem_xdp_mtu_fits(4096, 3819));
    ASSERT_TRUE(!stem_xdp_mtu_fits(4096, 9000));
    ASSERT_TRUE(!stem_xdp_mtu_fits(4096, 65536));
}

/* Without capabilities the precheck stops at the capability step, so the
 * Go side can tell a missing capability from a memory-lock limit. */
TEST(precheck_names_the_capability_step)
{
    stem_xdp_failure_t fail = {.stage = STEM_XDP_STAGE_NONE, .err = 0};
    ASSERT_EQ(-EPERM, stem_xdp_precheck(UINT64_C(16) << 20, &fail));
    ASSERT_EQ(STEM_XDP_STAGE_CAPS, fail.stage);
    ASSERT_EQ(EPERM, fail.err);
}

int main(void)
{
    TEST_SUITE("AF_XDP capability check");
    if (read_caps(original) != 0) {
        printf("capget: %s\n", stem_strerror(errno));
        return EXIT_FAILURE;
    }
    RUN_TEST(kernel_release_gate);
    RUN_TEST(memlock_gate);
    RUN_TEST(mtu_gate);
    RUN_TEST(only_a_refusal_counts_as_tried);
    RUN_TEST(a_refused_program_is_the_cause_and_not_libxdp);
    bool privileged = stem_cap_effective(original, CAP_SYS_ADMIN) &&
                      stem_cap_effective(original, CAP_BPF) &&
                      stem_cap_effective(original, CAP_PERFMON);
    if (privileged) {
        RUN_TEST(accepts_bpf_without_sys_admin);
        RUN_TEST(accepts_sys_admin_for_bpf_and_net_admin);
        RUN_TEST(refuses_missing_bpf);
        RUN_TEST(refuses_missing_net_admin);
        RUN_TEST(refuses_missing_net_raw);
    } else {
        printf("not root: checking the unprivileged refusal only\n");
        RUN_TEST(refuses_unprivileged);
        RUN_TEST(precheck_names_the_capability_step);
    }
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
