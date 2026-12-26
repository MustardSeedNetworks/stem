// Package packetpath turns what a dataplane reached on the ADR-0014 ladder
// into the status an operator sees: the path, the XDP attach mode, and when
// XDP was not reached, a reason from a closed set and one sentence.
//
// The C dataplanes report facts (include/stem_packet_path.h): the XDP step
// that failed and its errno. One errno means different things at different
// steps, so the reason is decided here, where it can be tested as a table.
package packetpath

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// Path is the packet path a dataplane runs on.
type Path string

// Paths, as reported in the status.
const (
	PathXDP      Path = "xdp"
	PathAFPacket Path = "af_packet"
	PathNone     Path = "none"
)

// Attach is the mode the XDP program attached in.
type Attach string

// Attach modes, in the order the ladder tries them.
const (
	AttachNative  Attach = "native"
	AttachGeneric Attach = "generic"
)

// Reason is why XDP is not the packet path.
type Reason string

// The closed set of fallback reasons (ADR-0014 §4).
const (
	ReasonUnprivilegedContainer Reason = "unprivileged_container"
	ReasonMissingCapability     Reason = "missing_capability"
	ReasonKernelTooOld          Reason = "kernel_too_old"
	ReasonDriverRejected        Reason = "driver_rejected"
	ReasonInterfaceBusy         Reason = "interface_busy"
	ReasonMemlockLimit          Reason = "memlock_limit"
	ReasonNotBuilt              Reason = "not_built"
	ReasonJumboMTU              Reason = "jumbo_mtu"
	ReasonLibraryMissing        Reason = "library_missing"
	ReasonVLANStripping         Reason = "vlan_stripping"
	ReasonVLANFile              Reason = "vlan_file_unreadable"
	ReasonSetupFailed           Reason = "setup_failed"
)

// Stage is the XDP step that failed; the values mirror stem_xdp_stage_t.
type Stage int

// XDP steps, as include/stem_packet_path.h numbers them.
const (
	StageNone Stage = iota
	StageNotBuilt
	StageKernel
	StageCaps
	StageUMEM
	StageLoad
	StageAttach
	StageBind
	StageMTU
	StageLibrary
)

// Facts is what a dataplane recorded when it started.
type Facts struct {
	Path            Path
	Attach          Attach // empty unless Path is PathXDP
	ZeroCopy        bool
	InKernelReflect bool // the XDP program answers the frames itself (XDP_TX)
	Queues          int
	RealtimeWorkers int
	FailedStage     Stage
	FailedErrno     syscall.Errno
}

// PacketPath is the packetPath object of the reflector statistics and of a test
// run record.
type PacketPath struct {
	Path            Path    `json:"path"            jsonschema:"enum=xdp,enum=af_packet,enum=none"`
	XDPAttach       *Attach `json:"xdpAttach"       jsonschema:"nullable,enum=native,enum=generic"`
	ZeroCopy        bool    `json:"zeroCopy"`
	InKernelReflect bool    `json:"inKernelReflect"`
	Queues          int     `json:"queues"`
	Realtime        bool    `json:"realtime"`
	FallbackReason  *Reason `json:"fallbackReason"  jsonschema:"nullable,enum=unprivileged_container,enum=missing_capability,enum=kernel_too_old,enum=driver_rejected,enum=interface_busy,enum=memlock_limit,enum=not_built,enum=jumbo_mtu,enum=library_missing,enum=vlan_stripping,enum=vlan_file_unreadable,enum=setup_failed"`
	Detail          string  `json:"detail"`
	// NotPromiscuous says that the system refused the reflector promiscuous mode: the card
	// may drop the frames of a VLAN that has no interface on this computer.
	NotPromiscuous bool `json:"notPromiscuous,omitempty"`
	// OtherAddress is where the frames for the reflector's port go while it has received
	// none for its own address.
	OtherAddress string `json:"otherAddress,omitempty"`
}

// NotBuilt is the status of an edition with no packet path compiled in.
func NotBuilt() PacketPath {
	return withReason(PacketPath{Path: PathNone}, ReasonNotBuilt, 0)
}

// FromFacts builds the status from a dataplane's facts. initialUserNS says
// whether the process runs in the initial user namespace: an EPERM there is a
// missing capability, and elsewhere a container no capability can fix.
func FromFacts(f Facts, initialUserNS bool) PacketPath {
	s := PacketPath{
		Path:            f.Path,
		ZeroCopy:        f.Path == PathXDP && f.ZeroCopy,
		InKernelReflect: f.Path == PathXDP && f.InKernelReflect,
		Queues:          f.Queues,
		Realtime:        f.Queues > 0 && f.RealtimeWorkers >= f.Queues,
	}
	if f.Path == PathXDP {
		attach := f.Attach
		s.XDPAttach = &attach
		s.Detail = xdpDetail(attach, s.ZeroCopy, f.Queues)
		if s.InKernelReflect {
			// The kernel answers in the poll that received the frame, ahead
			// of every task, so no reply waits for a worker to be scheduled.
			s.Realtime = true
			s.Detail = inKernelDetail(attach, f.Queues)
		}
		return s
	}
	if f.FailedStage == StageNone {
		return s
	}
	return withReason(s, reasonFor(f.FailedStage, f.FailedErrno, initialUserNS), f.FailedErrno)
}

// CardStripsTags is the status of a dataplane that gave XDP up, because the card takes
// VLAN tags out of received frames and could not be stopped, for the reason why.
func CardStripsTags(s PacketPath, why Reason) PacketPath { return withReason(s, why, 0) }

func reasonFor(stage Stage, errno syscall.Errno, initialUserNS bool) Reason {
	denied := errno == syscall.EPERM || errno == syscall.EACCES
	switch {
	case stage == StageNotBuilt:
		return ReasonNotBuilt
	case stage == StageKernel:
		return ReasonKernelTooOld
	// The kernel refuses BPF outside the initial user namespace whatever
	// else is fixed, so a container's memory-lock or capability failure is
	// not the reason to show: it would send the operator after the wrong
	// limit.
	case !initialUserNS:
		return ReasonUnprivilegedContainer
	case stage == StageMTU:
		return ReasonJumboMTU
	case stage == StageLibrary:
		return ReasonLibraryMissing
	case stage == StageCaps, denied && (stage == StageLoad || stage == StageAttach):
		return ReasonMissingCapability
	case stage == StageUMEM && (errno == syscall.ENOBUFS || errno == syscall.ENOMEM || denied):
		return ReasonMemlockLimit
	case stage == StageAttach, stage == StageBind:
		return reasonAtDriver(errno)
	default:
		return ReasonSetupFailed
	}
}

// reasonAtDriver is the reason for a failure where the kernel asks the driver. Only
// "not supported" is surely the driver's own answer: "invalid argument" is also the
// kernel's for a wrong setup or an interface that is gone.
func reasonAtDriver(errno syscall.Errno) Reason {
	if errno == syscall.EBUSY || errno == syscall.EEXIST {
		return ReasonInterfaceBusy
	}
	if errno == syscall.EOPNOTSUPP {
		return ReasonDriverRejected
	}
	return ReasonSetupFailed
}

func withReason(s PacketPath, r Reason, errno syscall.Errno) PacketPath {
	s.FallbackReason = &r
	s.Detail = reasonDetail(r, errno)
	return s
}

func reasonDetail(r Reason, errno syscall.Errno) string {
	switch r {
	case ReasonUnprivilegedContainer:
		return "Stem runs in an unprivileged container, which cannot use XDP. Run it in a VM or on the host for full speed."
	case ReasonMissingCapability:
		return "The service is missing CAP_BPF. Reinstall Stem to restore it."
	case ReasonKernelTooOld:
		return "This kernel is older than 5.9 and has no XDP sockets Stem can use."
	case ReasonInterfaceBusy:
		return "Another program already uses XDP on this interface."
	case ReasonMemlockLimit:
		return "The memory-lock limit is too low for the receive buffers."
	case ReasonNotBuilt:
		return "This edition has no XDP packet path."
	case ReasonJumboMTU:
		return "The interface MTU is larger than an XDP frame holds, so Stem uses AF_PACKET to keep jumbo frames."
	case ReasonLibraryMissing:
		return "The library libxdp is not installed, so Stem uses the slower AF_PACKET. Install the libxdp package (libxdp1 on Debian and Ubuntu)."
	case ReasonVLANStripping:
		return "Stem cannot make sure that the interface leaves VLAN tags in received frames, so it uses AF_PACKET to keep the tags."
	case ReasonVLANFile:
		return "Stem cannot use the file in which it notes the network cards that it changed (vlan-stripping.json), so it changes none and uses AF_PACKET to keep the VLAN tags. The deployment guide says what to do."
	case ReasonDriverRejected:
		return fmt.Sprintf("The network driver refused XDP (%s).", errno.Error())
	case ReasonSetupFailed:
		return fmt.Sprintf("XDP could not be set up (%s), so Stem uses the slower AF_PACKET.", errno.Error())
	}
	return ""
}

func xdpDetail(attach Attach, zeroCopy bool, queues int) string {
	mode := "copy"
	if zeroCopy {
		mode = "zero-copy"
	}
	return fmt.Sprintf("XDP, %s attach, %s, %s.", attach, mode, receiveQueues(queues))
}

func inKernelDetail(attach Attach, queues int) string {
	return fmt.Sprintf("XDP, %s attach, answered in the kernel, %s.", attach, receiveQueues(queues))
}

func receiveQueues(n int) string {
	if n == 1 {
		return "1 receive queue"
	}
	return fmt.Sprintf("%d receive queues", n)
}

// InitialUserNamespace reports whether this process runs in the initial user
// namespace, whose uid_map is the identity over the whole range. An
// unreadable map is taken as the initial namespace: the capability is then
// the cause an operator can act on.
func InitialUserNamespace() bool {
	data, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return true
	}
	return isIdentityUIDMap(string(data))
}

func isIdentityUIDMap(uidMap string) bool {
	fields := strings.Fields(uidMap)
	return len(fields) == 3 && fields[0] == "0" && fields[1] == "0" && fields[2] == "4294967295"
}
