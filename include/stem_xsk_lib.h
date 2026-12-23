/*
 * libxdp, loaded when an AF_XDP socket is first opened. The program does not
 * link it: `dnf remove stem` takes it along as an unused dependency even when
 * Stem refuses to go, and the program would not start without it, not even to
 * finish the update it refused for. The rings' own functions are inline in
 * <xdp/xsk.h> and need no library.
 */
#ifndef STEM_XSK_LIB_H
#define STEM_XSK_LIB_H

#include <xdp/xsk.h>

typedef struct {
    __typeof__(&xsk_umem__create)          umem_create;
    __typeof__(&xsk_umem__delete)          umem_delete;
    __typeof__(&xsk_socket__create)        socket_create;
    __typeof__(&xsk_socket__create_shared) socket_create_shared;
    __typeof__(&xsk_socket__delete)        socket_delete;
    __typeof__(&xsk_socket__fd)            socket_fd;
} stem_xsk_lib_t;

/* NULL when libxdp is not installed or lacks one of these. */
const stem_xsk_lib_t *stem_xsk_lib(void);

#endif
