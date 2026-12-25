package packetpath_test

import (
	"syscall"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
)

func TestDiffer(t *testing.T) {
	t.Parallel()
	xdp := func(attach packetpath.Attach, zeroCopy bool, queues int) *packetpath.PacketPath {
		p := packetpath.FromFacts(packetpath.Facts{
			Path: packetpath.PathXDP, Attach: attach, ZeroCopy: zeroCopy, Queues: queues,
		}, true)
		return &p
	}
	fallback := func(err syscall.Errno) *packetpath.PacketPath {
		p := packetpath.FromFacts(packetpath.Facts{
			Path: packetpath.PathAFPacket, FailedStage: packetpath.StageBind, FailedErrno: err,
		}, true)
		return &p
	}
	native := xdp(packetpath.AttachNative, true, 1)
	tests := []struct {
		name  string
		paths []*packetpath.PacketPath
		want  bool
	}{
		{"no test", nil, false},
		{"no path is known", []*packetpath.PacketPath{nil, nil}, false},
		{"one test", []*packetpath.PacketPath{native}, false},
		{"the same", []*packetpath.PacketPath{native, xdp(packetpath.AttachNative, true, 1)}, false},
		{"other number of queues", []*packetpath.PacketPath{native, xdp(packetpath.AttachNative, true, 2)}, false},
		{"one is not known", []*packetpath.PacketPath{nil, native, nil, native}, false},
		{"XDP and AF_PACKET", []*packetpath.PacketPath{native, native, fallback(syscall.ENOMEM)}, true},
		{"after one that is not known", []*packetpath.PacketPath{nil, native, fallback(syscall.ENOMEM)}, true},
		{"native and generic", []*packetpath.PacketPath{native, xdp(packetpath.AttachGeneric, true, 1)}, true},
		{"zero-copy and copy", []*packetpath.PacketPath{native, xdp(packetpath.AttachNative, false, 1)}, true},
		{
			"AF_PACKET for two reasons",
			[]*packetpath.PacketPath{fallback(syscall.ENOMEM), fallback(syscall.EBUSY)},
			false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := packetpath.Differ(tt.paths); got != tt.want {
				t.Errorf("Differ = %v, want %v", got, tt.want)
			}
		})
	}
}
