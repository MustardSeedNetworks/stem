//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A port in a bridge also receives what another test master and its reflector send each
// other. Those frames have the signature, numbers from 0 and times of another clock, and
// must not hide a loss.
func TestAnotherMastersFramesAreNoAnswers(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	cfg.LineRate = 10_000_000
	if err := master.Configure(&cfg); err != nil {
		t.Fatal(err)
	}
	port, err := net.InterfaceByName(vethReflector)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(wire)

	const number, clock = 49, 53
	frame := []byte{0x02, 0x57, 0x45, 0x4d, 0, 0x77, 0x02, 0x57, 0x45, 0x4d, 0, 0x78, 0x08, 0x00}
	frame = append(frame, 0x45, 0, 0, 128, 0, 1, 0x40, 0, 64, unix.IPPROTO_UDP, 0, 0)
	frame = append(append(frame, 192, 0, 2, 77), 192, 0, 2, 78)
	frame = binary.BigEndian.AppendUint16(frame, reflectorPort)
	frame = binary.BigEndian.AppendUint16(frame, defaultSourcePort)
	frame = append(append(frame, 0, 108, 0, 0), "CUSTOM "+strings.Repeat("\x00", 93)...)
	frame[clock] = 0x7f

	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for n := uint32(0); ; n++ {
			select {
			case <-done:
				return
			case <-time.After(100 * time.Microsecond):
				binary.BigEndian.PutUint32(frame[number:], n)
				_ = unix.Sendto(wire, frame, 0, &unix.SockaddrLinklayer{Ifindex: port.Index})
			}
		}
	}()
	result, err := master.RunCustomStreamTest(&TrafficGenConfig{FrameSize: 512, RatePct: 10, DurationSec: 1})
	close(done)
	<-stopped
	if err != nil {
		t.Fatal(err)
	}
	if result.PacketsSent == 0 || result.PacketsRecv != result.PacketsSent {
		t.Errorf("sent %d frames, counted %d answers", result.PacketsSent, result.PacketsRecv)
	}
}
