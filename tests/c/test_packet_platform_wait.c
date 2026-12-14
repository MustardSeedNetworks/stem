/*
 * test_packet_platform_wait.c - the AF_PACKET idle wait and a pending socket error.
 *
 * When the reflector's interface went down the kernel left ENETDOWN pending on
 * the AF_PACKET socket. The ring path never calls recv(), so nothing read it:
 * poll() returned POLLERR at once on every call and the worker spun a whole
 * core while the link was down, and after it came back until a transmit
 * happened to clear the error (D-STEM-96, measured at ~295 of 300 ticks per
 * 3 s on stem-reflector-s2).
 *
 * AF_PACKET needs CAP_NET_RAW, which the CI runner does not have, so a UDP
 * socket stands in: a send to a closed loopback port leaves ECONNREFUSED
 * pending the same way, and poll() treats every pending socket error alike.
 *
 * Copyright (c) 2026 Mustard Seed Networks. All rights reserved.
 */

#include <errno.h>
#include <string.h>
#include <time.h>

#include <arpa/inet.h>
#include <netinet/in.h>
#include <sys/socket.h>

#include <poll.h>
#include <unistd.h>

#include "reflector.h"
#include "test_framework.h"

int packet_platform_wait(int fd, const char *ifname);

/* A UDP socket with ECONNREFUSED pending, or -1. */
static int socket_with_pending_error(void)
{
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) {
        return -1;
    }

    /* Bind then close a socket to learn a loopback port nobody listens on. */
    struct sockaddr_in addr  = {.sin_family = AF_INET, .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
    socklen_t          len   = sizeof(addr);
    int                probe = socket(AF_INET, SOCK_DGRAM, 0);
    if (probe < 0 || bind(probe, (struct sockaddr *)&addr, len) < 0 ||
        getsockname(probe, (struct sockaddr *)&addr, &len) < 0) {
        close(fd);
        if (probe >= 0) {
            close(probe);
        }
        return -1;
    }
    close(probe);

    if (connect(fd, (struct sockaddr *)&addr, len) < 0 || send(fd, "x", 1, 0) != 1) {
        close(fd);
        return -1;
    }

    /* The ICMP port-unreachable comes back asynchronously. */
    struct pollfd pfd = {.fd = fd, .events = POLLIN};
    if (poll(&pfd, 1, 1000) != 1 || (pfd.revents & POLLERR) == 0) {
        close(fd);
        return -1;
    }
    return fd;
}

static long elapsed_ms(const struct timespec *from)
{
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return (now.tv_sec - from->tv_sec) * 1000 + (now.tv_nsec - from->tv_nsec) / 1000000;
}

TEST(pending_error_is_cleared_and_reported)
{
    int fd = socket_with_pending_error();
    ASSERT_GE(fd, 0);

    ASSERT_EQ(ECONNREFUSED, packet_platform_wait(fd, "lo"));

    int       err = -1;
    socklen_t len = sizeof(err);
    ASSERT_EQ(0, getsockopt(fd, SOL_SOCKET, SO_ERROR, &err, &len));
    ASSERT_EQ(0, err);
    close(fd);
}

TEST(wait_after_an_error_blocks_instead_of_spinning)
{
    int fd = socket_with_pending_error();
    ASSERT_GE(fd, 0);

    (void)packet_platform_wait(fd, "lo");

    /* With the error left pending this returned at once, on every call. */
    struct timespec start;
    clock_gettime(CLOCK_MONOTONIC, &start);
    ASSERT_EQ(0, packet_platform_wait(fd, "lo"));
    ASSERT_GE(elapsed_ms(&start), 80);
    close(fd);
}

TEST(quiet_socket_waits_and_reports_nothing)
{
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    ASSERT_GE(fd, 0);

    struct timespec start;
    clock_gettime(CLOCK_MONOTONIC, &start);
    ASSERT_EQ(0, packet_platform_wait(fd, "lo"));
    ASSERT_GE(elapsed_ms(&start), 80);
    close(fd);
}

int main(void)
{
    TEST_SUITE("AF_PACKET idle wait (D-STEM-96)");
    RUN_TEST(pending_error_is_cleared_and_reported);
    RUN_TEST(wait_after_an_error_blocks_instead_of_spinning);
    RUN_TEST(quiet_socket_waits_and_reports_nothing);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
