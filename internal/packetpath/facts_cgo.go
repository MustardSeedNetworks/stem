//go:build cgo && linux

package packetpath

/*
#cgo CFLAGS: -I${SRCDIR}/../../include
#include "stem_packet_path.h"
*/
import "C"

import (
	"syscall"
	"unsafe"
)

// FactsFromC reads a stem_packet_path_t a dataplane filled. Each cgo package
// has its own C types, so it is passed as a pointer.
func FactsFromC(p unsafe.Pointer) Facts {
	c := (*C.stem_packet_path_t)(p)
	f := Facts{
		ZeroCopy:        bool(c.zero_copy),
		InKernelReflect: bool(c.in_kernel_reflect),
		Queues:          int(c.queues),
		RealtimeWorkers: int(c.realtime_workers),
		FailedStage:     Stage(c.xdp_failure.stage),
		FailedErrno:     syscall.Errno(c.xdp_failure.err),
	}
	switch c.path {
	case C.STEM_PATH_XDP:
		f.Path = PathXDP
	case C.STEM_PATH_AF_PACKET:
		f.Path = PathAFPacket
	default:
		f.Path = PathNone
	}
	switch c.xdp_attach {
	case C.STEM_XDP_ATTACH_NATIVE:
		f.Attach = AttachNative
	case C.STEM_XDP_ATTACH_GENERIC:
		f.Attach = AttachGeneric
	}
	return f
}
