/*
 * test_xsk_lib.c - libxdp is looked up when an AF_XDP socket is opened, so a
 * host without it runs Stem on AF_PACKET, and one that gets it needs no restart
 */

#include <dlfcn.h>

#include "stem_xsk_lib.h"
#include "test_framework.h"

static bool g_installed;

void *__real_dlopen(const char *name, int flags);
void *__wrap_dlopen(const char *name, int flags);

void *__wrap_dlopen(const char *name, int flags)
{
    return __real_dlopen(g_installed ? name : "libstemnosuch.so.1", flags);
}

TEST(found_once_installed)
{
    ASSERT_TRUE(stem_xsk_lib() == NULL);
    g_installed               = true;
    const stem_xsk_lib_t *lib = stem_xsk_lib();
    ASSERT_TRUE(lib != NULL);
    ASSERT_TRUE(lib->umem_create && lib->umem_delete && lib->socket_create &&
                lib->socket_create_shared && lib->socket_delete && lib->socket_fd);
    g_installed = false;
    ASSERT_TRUE(stem_xsk_lib() == lib);
}

int main(void)
{
    TEST_SUITE("libxdp loaded at use");
    RUN_TEST(found_once_installed);
    TEST_SUMMARY();
    return TEST_EXIT_STATUS();
}
