//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
)

// takeOffProgram detaches this process's XDP program from its port, as
// `bpftool link detach` does from outside.
func takeOffProgram(t *testing.T) {
	t.Helper()
	const descriptors = "/proc/self/fd"
	entries, err := os.ReadDir(descriptors)
	if err != nil {
		t.Error(err)
		return
	}
	for _, entry := range entries {
		target, _ := os.Readlink(filepath.Join(descriptors, entry.Name()))
		if target != "anon_inode:bpf_link" && target != "anon_inode:bpf-link" {
			continue
		}
		fd, convErr := strconv.ParseUint(entry.Name(), 10, 32)
		if convErr != nil {
			t.Error(convErr)
			return
		}
		link := uint32(fd)
		if _, _, errno := unix.Syscall(
			unix.SYS_BPF, unix.BPF_LINK_DETACH, uintptr(unsafe.Pointer(&link)), unsafe.Sizeof(link),
		); errno != 0 {
			t.Errorf("detach: %v", errno)
		}
		return
	}
	t.Error("this process has no XDP program attached")
}

// The replies go to the operating system once the program is gone, which read as the
// device's loss or silence (D-STEM-210).
func TestATestWhoseProgramIsTakenOffIsNotMeasured(t *testing.T) {
	requireRoot(t)
	probe := func(m *Context) error {
		_, err := m.RunProbeTest(&ProbeConfig{FrameSize: 128, Count: 20, IntervalMs: 50})
		return err
	}
	for name, run := range map[string]func(*Context) error{
		"probe": probe,
		"stream": func(m *Context) error {
			_, err := m.RunCustomStreamTest(&TrafficGenConfig{FrameSize: 512, RatePct: 1, DurationSec: 1})
			return err
		},
		"search": func(m *Context) error {
			_, err := m.RunThroughputTest()
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			master, _ := newReflectedLink(t, 1, false)
			cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
			cfg.FrameSize, cfg.InitialRatePct, cfg.MaxIterations = 512, 1, 1
			cfg.TrialDuration = time.Second
			configure := func(m *Context) {
				if err := m.Configure(&cfg); err != nil {
					t.Fatal(err)
				}
				m.SetFrameSize(512)
				if path, _ := m.PacketPath(); path.Path != packetpath.PathXDP {
					t.Fatalf("packet path %+v, want XDP", path)
				}
			}
			configure(master)
			taken := make(chan struct{})
			time.AfterFunc(300*time.Millisecond, func() {
				defer close(taken)
				takeOffProgram(t)
			})
			err := run(master)
			<-taken
			if !errors.Is(err, ErrProgramRemoved) {
				t.Errorf("error %v, want %v", err, ErrProgramRemoved)
			}
			master.Close()

			next := newLinkMaster(t)
			configure(next)
			if err = run(next); err != nil {
				t.Errorf("the next test: %v", err)
			}
			next.Close()
			ip(t, "link", "del", vethMaster)
		})
	}
}
