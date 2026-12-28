// SPDX-License-Identifier: BUSL-1.1

//go:build linux && cgo

package dataplane

import (
	"context"
	"encoding/binary"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// tosOffset is where an untagged IPv4 frame has its DSCP and congestion bits.
const tosOffset = 15

func dscpOfAStream(t *testing.T, master *Context, dscp modtypes.DSCP) []modtypes.DSCPCount {
	t.Helper()
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	cfg.LineRate, cfg.DSCP = 10_000_000, dscp
	if err := master.Configure(&cfg); err != nil {
		t.Fatal(err)
	}
	result, err := master.RunCustomStreamTest(&TrafficGenConfig{FrameSize: 512, RatePct: 10, DurationSec: 1})
	if err != nil {
		t.Fatal(err)
	}
	seen, compared := master.MarksSeen().DSCP, uint64(0)
	for _, count := range seen {
		compared += count.Frames
	}
	if result.PacketsRecv == 0 || result.PacketsRecv != result.PacketsSent ||
		dscp.Chosen && compared != result.PacketsRecv {
		t.Errorf("sent %d, received %d, compared %d: a changed value is no loss",
			result.PacketsSent, result.PacketsRecv, compared)
	}
	return seen
}

// The capture at the far end has the value that was set, and Stem's reflector returns it.
func TestAStreamGoesOutAndComesBackWithItsDSCPValue(t *testing.T) {
	requireRoot(t)
	for path, afxdp := range map[string]bool{"XDP": true, "AF_PACKET": false} {
		t.Run(path, func(t *testing.T) {
			master, _ := newReflectedLink(t, 1, afxdp)
			for _, dscp := range []modtypes.DSCP{{}, {Chosen: true}, {Chosen: true, Value: 46}} {
				capture, _ := openPacketSocket(t, vethReflector)
				seen := dscpOfAStream(t, master, dscp)
				kept := len(seen) == 1 && seen[0].Value == dscp.Value
				if kept != dscp.Chosen || !dscp.Chosen && seen != nil {
					t.Errorf("%+v came back as %+v", dscp, seen)
				}
				// XDP takes the frames before a capture sees them.
				if got := capturedTOS(t, capture); !afxdp && !slices.Equal(got, []byte{dscp.Value << 2}) {
					t.Errorf("%+v: the frames on the wire have TOS % x", dscp, got)
				}
			}
		})
	}
}

// capturedTOS has each TOS byte of the test frames in the capture once. The datagram that
// makes the system look for the reflector is shorter than they are.
func capturedTOS(t *testing.T, capture int) []byte {
	t.Helper()
	const toPort, shortest = 36, 500
	var all []byte
	for frame := make([]byte, largestReceived); ; {
		length, _, came := nextFrame(t, capture, frame, nil)
		if !came {
			return all
		}
		if length > shortest && binary.BigEndian.Uint16(frame[12:]) == unix.ETH_P_IP &&
			binary.BigEndian.Uint16(frame[toPort:]) == reflectorPort && !slices.Contains(all, frame[tosOffset]) {
			all = append(all, frame[tosOffset])
		}
	}
}

// A router that rewrites the value is reported with every value it made of it.
func TestARewrittenDSCPValueIsNamedAndNotCountedAsLoss(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	master := newLinkMaster(t)
	fd, port := openPacketSocket(t, vethReflector)
	ctx, stop := context.WithCancel(t.Context())
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerRemarked(ctx, fd, port)
	}()
	defer func() {
		stop()
		<-answered
	}()

	result := (&modtypes.Result{Verdict: modtypes.VerdictPass}).WithMarks(
		&modtypes.TestConfig{DSCP: modtypes.DSCP{Chosen: true, Value: 46, KeptByFarEnd: true}},
		modtypes.MarksSeen{DSCP: dscpOfAStream(t, master, modtypes.DSCP{Chosen: true, Value: 46})},
	)
	values := make([]uint8, 0, len(result.DSCP.CameBack))
	for _, count := range result.DSCP.CameBack {
		values = append(values, count.Value)
	}
	if result.Verdict != modtypes.VerdictFail || result.DSCP.Changed != result.DSCP.Compared ||
		!slices.Equal(values, []uint8{0, 8}) {
		t.Errorf("%s: %s; %+v", result.Verdict, result.Reason, result.DSCP)
	}
}

// answerRemarked is a far end behind a router that sets DSCP 0 on two frames of three, and
// 8 on the third, until ctx ends.
func answerRemarked(ctx context.Context, fd int, port *unix.SockaddrLinklayer) {
	const macs, ports = 12, 34
	frame := make([]byte, largestReceived)
	for number := 0; ctx.Err() == nil; {
		length, from, err := unix.Recvfrom(fd, frame, 0)
		sender, known := from.(*unix.SockaddrLinklayer)
		if err != nil || !known || sender.Pkttype == unix.PACKET_OUTGOING || length < ports+4 ||
			binary.BigEndian.Uint16(frame[macs:]) != unix.ETH_P_IP ||
			binary.BigEndian.Uint16(frame[ports+2:]) != reflectorPort {
			continue
		}
		frame[tosOffset] = 0
		if number%3 == 0 {
			frame[tosOffset] = 8 << 2
		}
		number++
		answer := slices.Concat(frame[6:macs], frame[:6], frame[macs:ports],
			frame[ports+2:ports+4], frame[ports:ports+2], frame[ports+4:length])
		_ = unix.Sendto(fd, answer, 0, port) // One that is not sent shows as loss.
	}
}
