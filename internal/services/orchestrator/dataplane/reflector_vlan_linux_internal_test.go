//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// receivedTag is the VLAN tag of the next frame from the reflector: "none" for an
// untagged one, "" when none comes. The kernel takes the tag out of the frame and says
// it beside it, as a struct tpacket_auxdata.
func receivedTag(t *testing.T, fd int) string {
	t.Helper()
	return tagFrom(t, fd, mac(t, reflectorMAC))
}

// tagAtTheFarEnd is receivedTag for the frames of the test master.
func tagAtTheFarEnd(t *testing.T, fd int) string {
	t.Helper()
	return tagFrom(t, fd, mac(t, masterMAC))
}

func tagFrom(t *testing.T, fd int, sender net.HardwareAddr) string {
	t.Helper()
	frame, control := make([]byte, 2048), make([]byte, 256)
	for {
		n, controlLen, came := nextFrame(t, fd, frame, control)
		if !came {
			return ""
		}
		if n < 14 || string(frame[6:12]) != string(sender) {
			continue
		}
		messages, err := unix.ParseSocketControlMessage(control[:controlLen])
		if err != nil || len(messages) != 1 {
			t.Fatalf("%d control messages: %v", len(messages), err)
		}
		aux := messages[0].Data
		const tagIsValid = 0x10 // TP_STATUS_VLAN_VALID
		if binary.NativeEndian.Uint32(aux)&tagIsValid == 0 {
			return "none"
		}
		tag := binary.BigEndian.AppendUint16(nil, binary.NativeEndian.Uint16(aux[18:]))
		return hex.EncodeToString(binary.BigEndian.AppendUint16(tag, binary.NativeEndian.Uint16(aux[16:])))
	}
}

func mac(t *testing.T, address string) net.HardwareAddr {
	t.Helper()
	parsed, err := net.ParseMAC(address)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// probe is an RFC 2544 frame to the reflector with tag after its addresses.
func probe(t *testing.T, tag string) []byte {
	t.Helper()
	between, err := hex.DecodeString(tag)
	if err != nil {
		t.Fatal(err)
	}
	frame := append(append(mac(t, reflectorMAC), mac(t, masterMAC)...), between...)
	frame = append(frame, 0x08, 0x00, 0x45, 0, 0, 128, 0, 1, 0x40, 0, 64, unix.IPPROTO_UDP, 0, 0)
	frame = append(append(frame, net.ParseIP(masterIP).To4()...), net.ParseIP(reflectorIP).To4()...)
	frame = binary.BigEndian.AppendUint16(frame, reflectorPort)
	frame = binary.BigEndian.AppendUint16(frame, reflectorPort)
	return append(append(frame, 0, 108, 0, 0), "RFC254"+strings.Repeat(" ", 94)...)
}

// openPacketSocket is a socket on the named interface that is told the VLAN tag of each frame it
// receives, and the address to send to.
func openPacketSocket(t *testing.T, name string) (int, *unix.SockaddrLinklayer) {
	t.Helper()
	iface, err := net.InterfaceByName(name)
	if err != nil {
		t.Fatal(err)
	}
	const everyProtocol = 0x0300 // htons(ETH_P_ALL)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, everyProtocol)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	wait := unix.NsecToTimeval((2 * time.Second).Nanoseconds())
	address := &unix.SockaddrLinklayer{Protocol: everyProtocol, Ifindex: iface.Index}
	if err = errors.Join(
		unix.Bind(fd, address),
		unix.SetsockoptInt(fd, unix.SOL_PACKET, unix.PACKET_AUXDATA, 1),
		unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &wait),
	); err != nil {
		t.Fatal(err)
	}
	return fd, address
}

// nextFrame reads what socket fd receives next into frame, and what the kernel says beside it
// into control. It reports false when nothing came within the socket's wait. A signal, which
// Go's scheduler sends its own threads, ends a call early and says nothing about the frames.
func nextFrame(t *testing.T, fd int, frame, control []byte) (int, int, bool) {
	t.Helper()
	for {
		length, controlLength, _, _, err := unix.Recvmsg(fd, frame, control, 0)
		switch {
		case err == nil:
			return length, controlLength, true
		case errors.Is(err, unix.EAGAIN):
			return 0, 0, false
		case !errors.Is(err, unix.EINTR):
			t.Fatalf("receive a frame: %v", err)
		}
	}
}

// A receive that a signal interrupted looked like an answer that never came.
func TestASignalDoesNotEndTheWaitForAFrame(t *testing.T) {
	ends, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = errors.Join(unix.Close(ends[0]), unix.Close(ends[1])) })
	wait := unix.NsecToTimeval((2 * time.Second).Nanoseconds())
	if err = unix.SetsockoptTimeval(ends[0], unix.SOL_SOCKET, unix.SO_RCVTIMEO, &wait); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	receiver, sent := unix.Gettid(), make(chan error, 1)
	go func() {
		for range 20 {
			time.Sleep(5 * time.Millisecond)
			_ = unix.Tgkill(unix.Getpid(), receiver, unix.SIGURG)
		}
		_, sendErr := unix.Write(ends[1], []byte("frame"))
		sent <- sendErr
	}()
	frame := make([]byte, 16)
	length, _, came := nextFrame(t, ends[0], frame, nil)
	if err = <-sent; err != nil || !came || string(frame[:length]) != "frame" {
		t.Errorf("received %q, came %v, sent with error %v", frame[:length], came, err)
	}
}

// answeredTag sends a probe with tag on the named interface and returns the tag of the
// answer that socket answers receives.
func answeredTag(t *testing.T, name, tag string, answers int) string {
	t.Helper()
	fd, address := openPacketSocket(t, name)
	if err := unix.Sendto(fd, probe(t, tag), 0, address); err != nil {
		t.Fatal(err)
	}
	return receivedTag(t, answers)
}

// An answer without its tag leaves the VLAN, and the test master never sees it: every
// path must send the tag back, and send none where none came (D-STEM-176).
func TestReflectorKeepsTheVLANTag(t *testing.T) {
	requireRoot(t)
	// A VLAN interface leaves the tag beside the frame, as a bridge does with the
	// frames that it hands to a container.
	const vlan, serviceVLAN = vethMaster + ".100", vethMaster + ".200"
	cases := []struct{ iface, tag, want string }{
		{vethMaster, "8100a064", "8100a064"}, // priority 5 in VLAN 100
		{vethMaster, "81000ffe", "81000ffe"}, // priority 0 in VLAN 4094
		{vethMaster, "88a8a064", "88a8a064"}, // 802.1ad
		{vethMaster, "", "none"},
		{vlan, "", "81000064"},
		{serviceVLAN, "", "88a800c8"},
	}
	for name, xdp := range map[string]bool{"AF_PACKET": false, "XDP": true} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			ip(t, "link", "add", "link", vethMaster, "name", vlan, "type", "vlan", "id", "100")
			ip(t, "link", "set", vlan, "up")
			ip(
				t,
				"link",
				"add",
				"link",
				vethMaster,
				"name",
				serviceVLAN,
				"type",
				"vlan",
				"proto",
				"802.1ad",
				"id",
				"200",
			)
			ip(t, "link", "set", serviceVLAN, "up")
			startReflector(t, xdp)
			if attached := xdpAttached(t, vethReflector); attached != xdp {
				t.Fatalf("XDP program attached: %v, want %v", attached, xdp)
			}
			answers, _ := openPacketSocket(t, vethMaster)
			for _, tc := range cases {
				if got := answeredTag(t, tc.iface, tc.tag, answers); got != tc.want {
					t.Errorf("tag %q sent on %s: the answer has %q, want %q", tc.tag, tc.iface, got, tc.want)
				}
			}
		})
	}
}
