/*
 * test_xdp_receive_buffers.c - the card can receive as soon as AF_XDP is open
 * (D-STEM-205)
 *
 * A zero-copy driver looks for receive buffers when the socket is bound, finds
 * none, and sleeps until it is woken. The test master woke it only once it
 * received, after its search for the device's address: the answer to that found
 * no buffer, and the device was called silent. The driver here is a fake that
 * takes its buffers from the fill ring as a real one does.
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
    return open("/dev/null", O_RDONLY);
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

TEST(the_card_has_buffers_before_the_test_receives)
{
    rfc2544_ctx_t *ctx = NULL;
    ASSERT_EQ(0, rfc2544_init(&ctx, "lo"));
    rfc2544_config_t config;
    rfc2544_default_config(&config);
    snprintf(config.interface, sizeof(config.interface), "lo");
    config.line_rate = 1000000000ULL;

    const uint8_t mac[6] = {0};
    const uint8_t ip[4]  = {127, 0, 0, 1};
    int           ret    = rfc2544_configure(ctx, &config);
    if (ret == 0) {
        ret = rfc2544_set_peer(ctx, mac, ip, ip, 49152, 3842);
    }
    if (ret == 0) {
        ret = rfc2544_prepare_platform(ctx);
    }
    stem_packet_path_t path;
    rfc2544_get_packet_path(ctx, &path);
    rfc2544_cleanup(ctx);

    ASSERT_EQ(0, ret);
    ASSERT_EQ(STEM_PATH_XDP, path.path);
    ASSERT_EQ(1, wakeups);
    ASSERT_TRUE(buffers_at_the_card > 0);
}

int main(void)
{
    TEST_SUITE("Receive buffers on AF_XDP (D-STEM-205)");
    RUN_TEST(the_card_has_buffers_before_the_test_receives);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
