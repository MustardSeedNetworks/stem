package packetpath

import (
	"encoding/json"
	"fmt"
	"syscall"
	"testing"
)

func TestFromFactsMapsEachFailedStepToItsReason(t *testing.T) {
	tests := []struct {
		name          string
		stage         Stage
		errno         syscall.Errno
		initialUserNS bool
		want          Reason
	}{
		{"not built", StageNotBuilt, syscall.EOPNOTSUPP, true, ReasonNotBuilt},
		{"old kernel", StageKernel, syscall.ENOSYS, true, ReasonKernelTooOld},
		{"capability missing on the host", StageCaps, syscall.EPERM, true, ReasonMissingCapability},
		{"capability check in a container", StageCaps, syscall.EPERM, false, ReasonUnprivilegedContainer},
		{"map create refused on the host", StageLoad, syscall.EPERM, true, ReasonMissingCapability},
		{"map create refused in a container", StageLoad, syscall.EPERM, false, ReasonUnprivilegedContainer},
		{"program load EACCES in a container", StageLoad, syscall.EACCES, false, ReasonUnprivilegedContainer},
		{"program load rejected otherwise", StageLoad, syscall.EINVAL, true, ReasonSetupFailed},
		{"memlock precheck", StageUMEM, syscall.ENOBUFS, true, ReasonMemlockLimit},
		{"UMEM out of memory", StageUMEM, syscall.ENOMEM, true, ReasonMemlockLimit},
		// pvm02's stem-reflector: the memory-lock precheck fails first, but
		// raising the limit would only reach the BPF load the kernel refuses.
		{"memlock short in a container", StageUMEM, syscall.ENOBUFS, false, ReasonUnprivilegedContainer},
		{"busy interface in a container", StageAttach, syscall.EBUSY, false, ReasonUnprivilegedContainer},
		{"kernel too old in a container", StageKernel, syscall.ENOSYS, false, ReasonKernelTooOld},
		{"UMEM other error", StageUMEM, syscall.EINVAL, true, ReasonSetupFailed},
		{"attach held by another program", StageAttach, syscall.EBUSY, true, ReasonInterfaceBusy},
		{"attach EEXIST", StageAttach, syscall.EEXIST, true, ReasonInterfaceBusy},
		{"attach not supported by the driver", StageAttach, syscall.EOPNOTSUPP, true, ReasonDriverRejected},
		{"attach denied in a container", StageAttach, syscall.EPERM, false, ReasonUnprivilegedContainer},
		{"bind busy", StageBind, syscall.EBUSY, true, ReasonInterfaceBusy},
		{"bind with an invalid argument", StageBind, syscall.EINVAL, true, ReasonSetupFailed},
		{"bind not supported by the driver", StageBind, syscall.EOPNOTSUPP, true, ReasonDriverRejected},
		// What the driver never saw is not its refusal (D-STEM-205).
		{"bind with a closed descriptor", StageBind, syscall.EBADF, true, ReasonSetupFailed},
		{"bind out of memory", StageBind, syscall.ENOMEM, true, ReasonSetupFailed},
		{"attach out of memory", StageAttach, syscall.ENOMEM, true, ReasonSetupFailed},
		{"jumbo MTU on the host", StageMTU, syscall.EMSGSIZE, true, ReasonJumboMTU},
		{"libxdp not installed", StageLibrary, syscall.ENOENT, true, ReasonLibraryMissing},
		// A container cannot use XDP at any MTU, so that is the reason to show.
		{"jumbo MTU in a container", StageMTU, syscall.EMSGSIZE, false, ReasonUnprivilegedContainer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FromFacts(Facts{Path: PathAFPacket, Queues: 1, FailedStage: tt.stage, FailedErrno: tt.errno},
				tt.initialUserNS)
			if got.FallbackReason == nil || *got.FallbackReason != tt.want {
				t.Fatalf("reason = %v, want %s", got.FallbackReason, tt.want)
			}
			if got.Detail == "" {
				t.Error("a fallback must carry its sentence")
			}
			if got.Path != PathAFPacket || got.XDPAttach != nil || got.ZeroCopy {
				t.Errorf("fallback status = %+v, want AF_PACKET with no XDP fields", got)
			}
		})
	}
}

func TestEveryReasonHasASentence(t *testing.T) {
	reasons := []Reason{
		ReasonUnprivilegedContainer, ReasonMissingCapability, ReasonKernelTooOld,
		ReasonDriverRejected, ReasonInterfaceBusy, ReasonMemlockLimit, ReasonNotBuilt,
		ReasonJumboMTU, ReasonLibraryMissing, ReasonVLANStripping, ReasonVLANFile, ReasonSetupFailed,
	}
	for _, r := range reasons {
		if reasonDetail(r, syscall.EINVAL) == "" {
			t.Errorf("%s has no detail", r)
		}
	}
}

func TestAFailedSetupNamesTheError(t *testing.T) {
	tests := map[syscall.Errno]string{
		syscall.EOPNOTSUPP: "The network driver refused XDP (%s).",
		syscall.EBADF:      "XDP could not be set up (%s), so Stem uses the slower AF_PACKET.",
	}
	for errno, sentence := range tests {
		want := fmt.Sprintf(sentence, errno.Error())
		got := FromFacts(Facts{Path: PathAFPacket, FailedStage: StageBind, FailedErrno: errno}, true)
		if got.Detail != want {
			t.Errorf("detail = %q, want %q", got.Detail, want)
		}
	}
}

func TestXDPStatusCarriesAttachAndNoReason(t *testing.T) {
	tests := []struct {
		name     string
		facts    Facts
		realtime bool
		detail   string
	}{
		{
			"native zero-copy, every worker real-time",
			Facts{Path: PathXDP, Attach: AttachNative, ZeroCopy: true, Queues: 4, RealtimeWorkers: 4},
			true, "XDP, native attach, zero-copy, 4 receive queues.",
		},
		{
			"generic copy, one worker refused real-time",
			Facts{Path: PathXDP, Attach: AttachGeneric, Queues: 2, RealtimeWorkers: 1},
			false, "XDP, generic attach, copy, 2 receive queues.",
		},
		{
			"one queue",
			Facts{Path: PathXDP, Attach: AttachNative, Queues: 1, RealtimeWorkers: 1},
			true, "XDP, native attach, copy, 1 receive queue.",
		},
		{
			"answered in the kernel: no worker, nothing waits for one",
			Facts{Path: PathXDP, Attach: AttachNative, InKernelReflect: true, Queues: 4},
			true, "XDP, native attach, answered in the kernel, 4 receive queues.",
		},
		{
			"answered in the kernel on a veth, which attaches generic",
			Facts{Path: PathXDP, Attach: AttachGeneric, InKernelReflect: true, Queues: 1},
			true, "XDP, generic attach, answered in the kernel, 1 receive queue.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FromFacts(tt.facts, true)
			if got.FallbackReason != nil {
				t.Errorf("reason = %s, want none", *got.FallbackReason)
			}
			if got.XDPAttach == nil || *got.XDPAttach != tt.facts.Attach {
				t.Errorf("attach = %v, want %s", got.XDPAttach, tt.facts.Attach)
			}
			if got.Realtime != tt.realtime {
				t.Errorf("realtime = %v, want %v", got.Realtime, tt.realtime)
			}
			if got.Detail != tt.detail {
				t.Errorf("detail = %q, want %q", got.Detail, tt.detail)
			}
		})
	}
}

func TestStatusJSONContract(t *testing.T) {
	tests := []struct {
		name   string
		status PacketPath
		want   string
	}{
		{
			"xdp",
			FromFacts(Facts{Path: PathXDP, Attach: AttachNative, ZeroCopy: true, Queues: 4, RealtimeWorkers: 4}, true),
			`{"path":"xdp","xdpAttach":"native","zeroCopy":true,"inKernelReflect":false,"queues":4,` +
				`"realtime":true,"fallbackReason":null,"detail":"XDP, native attach, zero-copy, 4 receive queues."}`,
		},
		{
			"in kernel",
			FromFacts(Facts{Path: PathXDP, Attach: AttachNative, InKernelReflect: true, Queues: 2}, true),
			`{"path":"xdp","xdpAttach":"native","zeroCopy":false,"inKernelReflect":true,"queues":2,` +
				`"realtime":true,"fallbackReason":null,"detail":"XDP, native attach, answered in the kernel, 2 receive queues."}`,
		},
		{
			"a fallback never reports in-kernel reflection",
			FromFacts(Facts{Path: PathAFPacket, InKernelReflect: true, Queues: 1, RealtimeWorkers: 1}, true),
			`{"path":"af_packet","xdpAttach":null,"zeroCopy":false,"inKernelReflect":false,"queues":1,` +
				`"realtime":true,"fallbackReason":null,"detail":""}`,
		},
		{
			"not built",
			NotBuilt(),
			`{"path":"none","xdpAttach":null,"zeroCopy":false,"inKernelReflect":false,"queues":0,` +
				`"realtime":false,"fallbackReason":"not_built","detail":"This edition has no XDP packet path."}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.status)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("json =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestIsIdentityUIDMap(t *testing.T) {
	tests := []struct {
		uidMap string
		want   bool
	}{
		{"         0          0 4294967295\n", true},
		{"         0     100000      65536\n", false},
		{"         0          0      65536\n", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isIdentityUIDMap(tt.uidMap); got != tt.want {
			t.Errorf("isIdentityUIDMap(%q) = %v, want %v", tt.uidMap, got, tt.want)
		}
	}
}
