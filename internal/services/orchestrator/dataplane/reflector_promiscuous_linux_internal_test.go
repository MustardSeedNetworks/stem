//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
)

const (
	holdReflector    = "STEM_TEST_HOLD_REFLECTOR"
	reflectorHolding = "the reflector runs"
)

func promiscuous(t *testing.T, port string) bool {
	t.Helper()
	text, err := os.ReadFile("/sys/class/net/" + port + "/flags")
	if err != nil {
		t.Fatal(err)
	}
	flags, err := strconv.ParseUint(strings.TrimSpace(string(text)), 0, 32)
	if err != nil {
		t.Fatal(err)
	}
	return flags&unix.IFF_PROMISC != 0
}

// A promiscuous port sees what other hosts are sent. The reflector must neither answer
// that in their place nor count it, or its result blames the path for frames it ignored.
func TestReflectorLeavesOtherHostsFramesAlone(t *testing.T) {
	requireRoot(t)
	for name, xdp := range map[string]bool{"AF_PACKET": false, "XDP": true} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			reflector := startReflector(t, xdp)
			if attached := xdpAttached(t, vethReflector); attached != xdp {
				t.Fatalf("XDP program attached: %v, want %v", attached, xdp)
			}
			answers, address := openPacketSocket(t, vethMaster)
			const others = 50
			for i := range others {
				frame := probe(t, []string{"", "8100a064"}[i%2])
				frame[5] ^= 0xff
				if err := unix.Sendto(answers, frame, 0, address); err != nil {
					t.Fatal(err)
				}
			}
			// The first answer is to the one frame that is the reflector's.
			if got := answeredTag(t, vethMaster, "81000ffe", answers); got != "81000ffe" {
				t.Errorf("the first answer has tag %q, so it is not to the reflector's own frame", got)
			}
			// Read while it runs: the counts must not wait for more traffic or the stop.
			time.Sleep(time.Second)
			if st := reflector.GetStats(); st.PacketsReceived >= others || st.PacketsReflected != 1 {
				t.Errorf("received %d and reflected %d of 1 frame to the reflector and %d to others",
					st.PacketsReceived, st.PacketsReflected, others)
			}
		})
	}
}

// refusePromiscuousMode has the kernel refuse it to this thread, which ends with the test.
func refusePromiscuousMode(t *testing.T) {
	t.Helper()
	runtime.LockOSThread()
	const number, level, name = 0, 24, 32 // offsets in struct seccomp_data
	rule := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: number},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jf: 5, K: unix.SYS_SETSOCKOPT},
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: level},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jf: 3, K: unix.SOL_PACKET},
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: name},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jf: 1, K: unix.PACKET_ADD_MEMBERSHIP},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ALLOW},
	}
	program := unix.SockFprog{Len: uint16(len(rule)), Filter: &rule[0]}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&program)), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReflectorSaysThatPromiscuousModeWasRefused(t *testing.T) {
	requireRoot(t)
	for name, xdp := range map[string]bool{"AF_PACKET": false, "XDP": true} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			refusePromiscuousMode(t)
			reflector := startReflector(t, xdp)
			path, _ := reflector.PacketPath()
			if (path.Path == packetpath.PathXDP) != xdp || !path.NotPromiscuous || promiscuous(t, vethReflector) {
				t.Errorf("%+v, port promiscuous %v; want the refusal named", path, promiscuous(t, vethReflector))
			}
			answers, _ := openPacketSocket(t, vethMaster)
			if got := answeredTag(t, vethMaster, "", answers); got != "none" {
				t.Errorf("answer %q, want one without a tag", got)
			}
		})
	}
}

// A reflector that is silent because the frames are for somebody else says whom, until it
// has something of its own to answer.
func TestReflectorNamesTheAddressThatTheFramesAreFor(t *testing.T) {
	requireRoot(t)
	for name, xdp := range map[string]bool{"AF_PACKET": false, "XDP": true} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			reflector := startReflector(t, xdp)
			answers, address := openPacketSocket(t, vethMaster)
			named := func(when, want string) {
				t.Helper()
				time.Sleep(1500 * time.Millisecond) // the reflector looks once a second
				if path, _ := reflector.PacketPath(); path.OtherAddress != want || path.NotPromiscuous {
					t.Errorf("%s: %+v, want the address %q", when, path, want)
				}
			}
			named("before any frame", "")
			listening := packetSockets(t)
			frame := probe(t, "8100a064")
			frame[5] ^= 0xff
			if err := unix.Sendto(answers, frame, 0, address); err != nil {
				t.Fatal(err)
			}
			named("a frame to another host", mac(t, reflectorMAC[:15]+"fd").String())
			if got := packetSockets(t); got != listening-1 {
				t.Errorf("%d packet sockets after the address is known, %d before", got, listening)
			}
			if got := answeredTag(t, vethMaster, "", answers); got != "none" {
				t.Errorf("the reflector's own frame: answer %q", got)
			}
			named("a frame to the reflector", "")
		})
	}
}

// The reflector's extra socket sees every frame, so it goes once an answer was sent.
func TestReflectorStopsListeningOnceItAnswers(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	reflector := startReflector(t, false)
	listening := packetSockets(t)
	answers, _ := openPacketSocket(t, vethMaster)
	if got := answeredTag(t, vethMaster, "", answers); got != "none" {
		t.Fatalf("answer %q", got)
	}
	time.Sleep(1500 * time.Millisecond) // the reflector looks once a second
	if got := packetSockets(t); got != listening-1 {
		t.Errorf("%d packet sockets after an answer, %d before", got, listening)
	}
	if path, _ := reflector.PacketPath(); path.OtherAddress != "" {
		t.Errorf("names the address %s", path.OtherAddress)
	}
}

// packetSockets counts the packet sockets that hear the reflector's port.
func packetSockets(t *testing.T) int {
	t.Helper()
	port, err := net.InterfaceByName(vethReflector)
	if err != nil {
		t.Fatal(err)
	}
	table, err := os.ReadFile("/proc/net/packet")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for line := range strings.Lines(string(table)) {
		// sk RefCnt Type Proto Iface R Rmem User Inode
		const index, running = 4, 5
		f := strings.Fields(line)
		if len(f) > running && f[index] == strconv.Itoa(port.Index) && f[running] == "1" {
			found++
		}
	}
	return found
}

// Without it a card that filters VLANs drops the frames of those without an interface
// here. It must not outlive the reflector, whichever way that ends.
func TestThePortIsPromiscuousOnlyWhileTheReflectorRuns(t *testing.T) {
	requireRoot(t)
	for name, xdp := range map[string]bool{"AF_PACKET": false, "XDP": true} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			wantPromiscuous(t, vethReflector, "before", false)
			reflector := startReflector(t, xdp)
			wantPromiscuous(t, vethReflector, "while it runs", true)
			reflector.Stop()
			wantPromiscuous(t, vethReflector, "after the stop", false)

			process := reflectorProcess(t, xdp)
			wantPromiscuous(t, vethReflector, "while another process runs it", true)
			if err := process.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = process.Wait()
			wantPromiscuous(t, vethReflector, "after that process was killed", false)
		})
	}
}

func wantPromiscuous(t *testing.T, port, when string, want bool) {
	t.Helper()
	if got := promiscuous(t, port); got != want {
		t.Errorf("%s the port is promiscuous: %v, want %v", when, got, want)
	}
}

// reflectorProcess is a process of its own that runs the reflector.
func reflectorProcess(t *testing.T, xdp bool) *exec.Cmd {
	t.Helper()
	process := exec.Command(os.Args[0], "-test.run", "^TestHoldReflector$", "-test.v")
	process.Env = append(os.Environ(), holdReflector+"="+strconv.FormatBool(xdp))
	out, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = process.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if strings.Contains(lines.Text(), reflectorHolding) {
			return process
		}
	}
	t.Fatalf("the process ended before its reflector ran: %v", process.Wait())
	return nil
}

// TestHoldReflector is the process that the test above kills.
func TestHoldReflector(t *testing.T) {
	xdp, err := strconv.ParseBool(os.Getenv(holdReflector))
	if err != nil {
		return
	}
	startReflector(t, xdp)
	t.Log(reflectorHolding)
	time.Sleep(time.Minute)
}
