#include <stdio.h>
#include <string.h>

#include <dlfcn.h>
#include <pthread.h>

#include "stem_xsk_lib.h"

static stem_xsk_lib_t  g_lib;
static bool            g_ready;
static pthread_mutex_t g_mutex = PTHREAD_MUTEX_INITIALIZER;

static bool find(void *handle, const char *name, void *fn, size_t size)
{
    const void *sym = dlsym(handle, name);
    if (sym) {
        /* ISO C has no conversion from an object to a function pointer. */
        memcpy(fn, &sym, size);
    }
    return sym != NULL;
}

/* Never closed: the sockets it opened outlive any one run. */
static bool load(void)
{
    void *handle = dlopen("libxdp.so.1", RTLD_NOW | RTLD_LOCAL);
    if (!handle) {
        fprintf(stderr, "[xdp] cannot load libxdp.so.1\n");
        return false;
    }
#define FIND(field, name) find(handle, #name, &g_lib.field, sizeof(g_lib.field))
    bool ok = FIND(umem_create, xsk_umem__create) && FIND(umem_delete, xsk_umem__delete) &&
              FIND(socket_create, xsk_socket__create) &&
              FIND(socket_create_shared, xsk_socket__create_shared) &&
              FIND(socket_delete, xsk_socket__delete) && FIND(socket_fd, xsk_socket__fd);
#undef FIND
    if (!ok) {
        fprintf(stderr, "[xdp] libxdp.so.1 lacks an AF_XDP socket function\n");
        dlclose(handle);
    }
    return ok;
}

/* A failure is not kept, so a run after the package is installed finds it. */
const stem_xsk_lib_t *stem_xsk_lib(void)
{
    pthread_mutex_lock(&g_mutex);
    if (!g_ready) {
        g_ready = load();
    }
    bool ready = g_ready;
    pthread_mutex_unlock(&g_mutex);
    return ready ? &g_lib : NULL;
}
