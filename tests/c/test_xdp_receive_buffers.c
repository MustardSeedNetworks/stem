/*
 * test_xdp_receive_buffers.c - the card can receive as soon as AF_XDP is open
 * (D-STEM-205), and one program serves the tests of a run (D-STEM-208)
 *
 * A zero-copy driver looks for receive buffers when the socket is bound, finds
 * none, and sleeps until it is woken. The test master woke it only once it
 * received, after its search for the device's address: the answer to that found
 * no buffer, and the device was called silent. The driver here is a fake that
 * takes its buffers from the fill ring as a real one does.
 *
 * The kernel is a fake as well, as far as the program goes: whether ours is on the port,
 * whether somebody else's is, and for how long the queue is busy.
 */

#include <errno.h>
#include <stdarg.h>

#include <linux/capability.h>
#include <linux/sockios.h>
#include <sys/syscall.h>

#include <bpf/bpf.h>
#include <fcntl.h>
#include <net/if.h>
#include <poll.h>
#include <unistd.h>

#include "rfc2544.h"
#include "rfc2544_internal.h"
#include "stem_xsk_lib.h"
#include "test_framework.h"

enum {
    RING_SIZE = 4096,
    SOCKET_FD = 1000000 /* no descriptor of this process */
};

static struct {
    uint32_t producer;
    uint32_t consumer;
    uint32_t flags;
    uint64_t addresses[RING_SIZE];
} fill;
static uint32_t buffers_at_the_card;
static uint32_t wakeups;

static uint32_t attachments;
static bool     ours_is_attached;
static int      link_fd = -1;
static bool     another_is_attached;
static uint32_t binds;
static uint32_t busy_binds; /* how many more of them find the queue busy */

static void driver_takes_buffers(void)
{
    buffers_at_the_card += fill.producer - fill.consumer;
    fill.consumer = fill.producer;
    fill.flags    = buffers_at_the_card == 0 ? XDP_RING_NEED_WAKEUP : 0;
}

static int fake_umem_create(struct xsk_umem **umem, void *area, __u64 size,
                            struct xsk_ring_prod *fill_ring, struct xsk_ring_cons *comp,
                            const struct xsk_umem_config *config)
{
    (void)area;
    (void)size;
    (void)comp;
    if (config->fill_size > RING_SIZE) {
        return -EINVAL;
    }
    *umem      = (struct xsk_umem *)&fill;
    *fill_ring = (struct xsk_ring_prod){.cached_cons = config->fill_size,
                                        .mask        = config->fill_size - 1,
                                        .size        = config->fill_size,
                                        .producer    = &fill.producer,
                                        .consumer    = &fill.consumer,
                                        .ring        = fill.addresses,
                                        .flags       = &fill.flags};
    return 0;
}

static int fake_socket_create(struct xsk_socket **xsk, const char *ifname, __u32 queue,
                              struct xsk_umem *umem, struct xsk_ring_cons *rx,
                              struct xsk_ring_prod *tx, const struct xsk_socket_config *config)
{
    (void)ifname;
    (void)queue;
    (void)umem;
    (void)rx;
    (void)tx;
    (void)config;
    binds++;
    if (busy_binds > 0) {
        busy_binds--;
        return -EBUSY;
    }
    *xsk = (struct xsk_socket *)&fill;
    driver_takes_buffers();
    return 0;
}

static void fake_socket_delete(struct xsk_socket *xsk)
{
    (void)xsk;
}

static int fake_umem_delete(struct xsk_umem *umem)
{
    (void)umem;
    return 0;
}

static int fake_socket_fd(const struct xsk_socket *xsk)
{
    (void)xsk;
    return SOCKET_FD;
}

const stem_xsk_lib_t *stem_xsk_lib(void)
{
    static const stem_xsk_lib_t lib = {.umem_create   = fake_umem_create,
                                       .umem_delete   = fake_umem_delete,
                                       .socket_create = fake_socket_create,
                                       .socket_delete = fake_socket_delete,
                                       .socket_fd     = fake_socket_fd};
    return &lib;
}

int __wrap_bpf_map_create(enum bpf_map_type type, const char *name, __u32 key_size,
                          __u32 value_size, __u32 entries, const struct bpf_map_create_opts *opts)
{
    (void)type;
    (void)name;
    (void)key_size;
    (void)value_size;
    (void)entries;
    (void)opts;
    return open("/dev/null", O_RDONLY);
}

int __wrap_bpf_prog_load(enum bpf_prog_type type, const char *name, const char *license,
                         const struct bpf_insn *insns, size_t count,
                         struct bpf_prog_load_opts *opts)
{
    (void)type;
    (void)name;
    (void)license;
    (void)insns;
    (void)count;
    (void)opts;
    return open("/dev/null", O_RDONLY);
}

int __wrap_bpf_link_create(int prog_fd, int target_fd, enum bpf_attach_type type,
                           const struct bpf_link_create_opts *opts)
{
    (void)prog_fd;
    (void)target_fd;
    (void)type;
    (void)opts;
    if (another_is_attached) {
        return -EBUSY;
    }
    attachments++;
    ours_is_attached = true;
    link_fd          = open("/dev/null", O_RDONLY);
    return link_fd;
}

/* A link whose program was taken off names no interface. */
int __wrap_bpf_obj_get_info_by_fd(int fd, void *info, __u32 *len)
{
    (void)fd;
    (void)len;
    *(struct bpf_link_info *)info = (struct bpf_link_info){
        .type        = BPF_LINK_TYPE_XDP,
        .xdp.ifindex = ours_is_attached ? if_nametoindex("lo") : 0,
    };
    return 0;
}

int __wrap_bpf_map_update_elem(int fd, const void *key, const void *value, __u64 flags)
{
    (void)fd;
    (void)key;
    (void)value;
    (void)flags;
    return 0;
}

int __real_poll(struct pollfd *fds, nfds_t count, int timeout);

int __wrap_poll(struct pollfd *fds, nfds_t count, int timeout)
{
    if (count != 1 || fds[0].fd != SOCKET_FD) {
        return __real_poll(fds, count, timeout);
    }
    wakeups++;
    driver_takes_buffers();
    return 0;
}

int __real_ioctl(int fd, unsigned long request, void *arg);

/* The MTU of lo is larger than AF_XDP holds. */
int __wrap_ioctl(int fd, unsigned long request, void *arg)
{
    if (request == SIOCGIFMTU) {
        ((struct ifreq *)arg)->ifr_mtu = 1500;
        return 0;
    }
    return __real_ioctl(fd, request, arg);
}

/* Only the look at the capabilities is made this way. It finds them all. */
long __wrap_syscall(long number, ...)
{
    if (number != SYS_capget) {
        errno = ENOSYS;
        return -1;
    }
    va_list args;
    va_start(args, number);
    (void)va_arg(args, void *);
    struct __user_cap_data_struct *data = va_arg(args, struct __user_cap_data_struct *);
    va_end(args);
    for (int i = 0; i < _LINUX_CAPABILITY_U32S_3; i++) {
        data[i].effective = UINT32_MAX;
    }
    return 0;
}

static int configure_test(rfc2544_ctx_t *ctx, uint16_t source_port, bool force_packet)
{
    rfc2544_config_t config;
    rfc2544_default_config(&config);
    snprintf(config.interface, sizeof(config.interface), "lo");
    config.line_rate    = 1000000000;
    config.force_packet = force_packet;

    const uint8_t mac[6] = {0};
    const uint8_t ip[4]  = {127, 0, 0, 1};
    int           ret    = rfc2544_configure(ctx, &config);
    if (ret == 0) {
        ret = rfc2544_set_peer(ctx, mac, ip, ip, source_port, 3842);
    }
    return ret == 0 ? rfc2544_prepare_platform(ctx) : ret;
}

/* One test on lo from this source port, with the run's program. Returns what opening its
 * packet path did. */
static int open_test(rfc2544_kept_program_t *kept, uint16_t source_port, stem_packet_path_t *path)
{
    memset(path, 0, sizeof(*path));
    rfc2544_ctx_t *ctx = NULL;
    int            ret = rfc2544_init(&ctx, "lo");
    if (ret != 0) {
        return ret;
    }
    rfc2544_keep_program(ctx, kept);
    ret = configure_test(ctx, source_port, false);
    rfc2544_get_packet_path(ctx, path);
    rfc2544_cleanup(ctx);
    return ret;
}

static void fresh_port(void)
{
    attachments = binds = busy_binds = wakeups = 0;
    ours_is_attached = another_is_attached = false;
}

TEST(the_card_has_buffers_before_the_test_receives)
{
    fresh_port();
    stem_packet_path_t path;
    ASSERT_EQ(0, open_test(NULL, 49152, &path));
    ASSERT_EQ(STEM_PATH_XDP, path.path);
    ASSERT_EQ(1, wakeups);
    ASSERT_TRUE(buffers_at_the_card > 0);
}

TEST(one_program_serves_the_tests_of_a_run)
{
    fresh_port();
    rfc2544_kept_program_t *kept = rfc2544_kept_program_new();
    stem_packet_path_t      path;
    for (int i = 0; i < 3; i++) {
        ASSERT_EQ(0, open_test(kept, 49152, &path));
        ASSERT_EQ(STEM_PATH_XDP, path.path);
        ASSERT_EQ(STEM_XDP_ATTACH_NATIVE, path.xdp_attach);
    }
    ASSERT_EQ(1, attachments);
    ASSERT_EQ(0, open_test(kept, 49153, &path)); /* it takes the answers to another port */
    ASSERT_EQ(2, attachments);
    rfc2544_kept_program_release(kept);
}

TEST(a_program_that_was_taken_off_is_attached_again)
{
    fresh_port();
    rfc2544_kept_program_t *kept = rfc2544_kept_program_new();
    stem_packet_path_t      path;
    ASSERT_EQ(0, open_test(kept, 49152, &path));
    ours_is_attached = false;
    ASSERT_EQ(0, open_test(kept, 49152, &path));
    ASSERT_EQ(STEM_PATH_XDP, path.path);
    ASSERT_EQ(2, attachments);

    ours_is_attached    = false;
    another_is_attached = true;
    binds               = 0;
    (void)open_test(kept, 49152, &path);
    ASSERT_EQ(STEM_XDP_STAGE_ATTACH, path.xdp_failure.stage);
    ASSERT_EQ(EBUSY, path.xdp_failure.err);
    ASSERT_EQ(0, binds);
    rfc2544_kept_program_release(kept);
}

TEST(only_a_queue_of_our_own_is_waited_for)
{
    fresh_port();
    rfc2544_kept_program_t *kept = rfc2544_kept_program_new();
    stem_packet_path_t      path;
    busy_binds = 1; /* no test of the run has used it yet */
    (void)open_test(kept, 49152, &path);
    ASSERT_EQ(1, binds);
    ASSERT_EQ(STEM_XDP_STAGE_BIND, path.xdp_failure.stage);

    ASSERT_EQ(0, open_test(kept, 49152, &path));
    ASSERT_EQ(STEM_PATH_XDP, path.path);
    binds      = 0;
    busy_binds = 3;
    ASSERT_EQ(0, open_test(kept, 49152, &path));
    ASSERT_EQ(STEM_PATH_XDP, path.path);
    ASSERT_EQ(4, binds);

    binds      = 0;
    busy_binds = UINT32_MAX; /* it never becomes free */
    (void)open_test(kept, 49152, &path);
    ASSERT_TRUE(binds > 1);
    ASSERT_EQ(STEM_XDP_STAGE_BIND, path.xdp_failure.stage);
    ASSERT_EQ(EBUSY, path.xdp_failure.err);
    rfc2544_kept_program_release(kept);
}

static bool is_attached(void)
{
    return fcntl(link_fd, F_GETFD) != -1;
}

/* The run ends, or comes to its TCP test, while a test that was given up is still open. */
TEST(the_program_outlives_its_owner_for_a_test_that_is_open)
{
    fresh_port();
    rfc2544_kept_program_t *kept = rfc2544_kept_program_new();
    rfc2544_ctx_t          *ctx  = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    rfc2544_keep_program(ctx, kept);
    ASSERT_EQ(0, configure_test(ctx, 49152, false));
    rfc2544_kept_program_release(kept);
    ASSERT_TRUE(is_attached());
    rfc2544_cleanup(ctx);
    ASSERT_TRUE(!is_attached());
}

/* It goes on to its next frame size, and there is no program for it any more. */
TEST(a_test_goes_on_after_its_run_has_ended)
{
    fresh_port();
    rfc2544_kept_program_t *kept = rfc2544_kept_program_new();
    rfc2544_ctx_t          *ctx  = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    rfc2544_keep_program(ctx, kept);
    ASSERT_EQ(0, configure_test(ctx, 49152, false));
    rfc2544_kept_program_release(kept);
    rfc2544_keep_program(ctx, NULL);
    ASSERT_EQ(0, configure_test(ctx, 49152, false));
    ASSERT_TRUE(is_attached());
    ASSERT_EQ(1, attachments);
    rfc2544_cleanup(ctx);
    ASSERT_TRUE(!is_attached());
}

/* The card does not stop taking VLAN tags out, so the test gives XDP up for itself and the
 * run. */
TEST(a_test_that_gives_up_xdp_has_the_program_taken_off)
{
    fresh_port();
    rfc2544_kept_program_t *kept = rfc2544_kept_program_new();
    rfc2544_ctx_t          *ctx  = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    rfc2544_keep_program(ctx, kept);
    ASSERT_EQ(0, configure_test(ctx, 49152, false));
    (void)configure_test(ctx, 49152, true);
    ASSERT_TRUE(is_attached());
    rfc2544_keep_program(ctx, NULL);
    rfc2544_kept_program_release(kept);
    ASSERT_TRUE(!is_attached());
    rfc2544_cleanup(ctx);
}

/* Somebody with root takes the program off while the test runs. */
TEST(a_program_that_is_taken_off_during_the_test_is_noticed)
{
    fresh_port();
    rfc2544_ctx_t *ctx = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    ASSERT_TRUE(!rfc2544_program_removed(ctx));
    ASSERT_EQ(0, configure_test(ctx, 49152, false));
    ASSERT_TRUE(!rfc2544_program_removed(ctx));
    ours_is_attached = false;
    ASSERT_TRUE(rfc2544_program_removed(ctx));
    (void)configure_test(ctx, 49152, true);
    ASSERT_TRUE(!rfc2544_program_removed(ctx)); /* AF_PACKET has none */
    rfc2544_cleanup(ctx);
}

int main(void)
{
    TEST_SUITE("The start of a test on AF_XDP (D-STEM-205, D-STEM-208)");
    RUN_TEST(the_card_has_buffers_before_the_test_receives);
    RUN_TEST(one_program_serves_the_tests_of_a_run);
    RUN_TEST(a_program_that_was_taken_off_is_attached_again);
    RUN_TEST(only_a_queue_of_our_own_is_waited_for);
    RUN_TEST(the_program_outlives_its_owner_for_a_test_that_is_open);
    RUN_TEST(a_test_goes_on_after_its_run_has_ended);
    RUN_TEST(a_test_that_gives_up_xdp_has_the_program_taken_off);
    RUN_TEST(a_program_that_is_taken_off_during_the_test_is_noticed);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
