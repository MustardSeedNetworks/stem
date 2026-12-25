//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Two services share VLAN 100. The third is on VLAN 200, whose addresses are others.
const (
	voice, video, data = 1, 2, 3
	secondVLANSource   = "10.251.34.9"
)

func threeServices(t *testing.T) *Config {
	t.Helper()
	cfg := onVLAN(t, modtypes.VLAN{ID: 100, Priority: 5, Source: vlanSource})
	cfg.Services = []ServiceWay{
		{ServiceID: voice, VLANID: 100, Priority: 5, Source: vlanSource, DSCP: modtypes.DSCP{Chosen: true, Value: 46}},
		{ServiceID: video, VLANID: 200, Source: secondVLANSource, DSCP: modtypes.DSCP{Chosen: true, Value: 26}},
		{ServiceID: data, VLANID: 100, Priority: 1, Source: vlanSource},
	}
	return cfg
}

// runThreeServices sends them together and has their marks by service.
func runThreeServices(t *testing.T, master *Context) map[uint32]modtypes.MarksSeen {
	t.Helper()
	services := make([]*Y1564Service, 0, data)
	for i, size := range []uint32{128, 512, 1518} {
		services = append(services, &Y1564Service{
			ServiceID: uint32(i + 1), FrameSize: size, SLA: Y1564SLA{CIRMbps: float64(i + 1), FLRThresholdPct: 1},
		})
	}
	results, err := master.RunY1564PerfTest(services, 1)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[uint32]modtypes.MarksSeen{}
	for i, result := range results {
		id := services[i].ServiceID
		marks := master.ServiceMarksSeen(id)
		if result.ServiceID != id || result.FramesRx == 0 || result.FramesRx != result.FramesTx ||
			marks.Tags.Compared != result.FramesRx {
			t.Errorf("service %d: result of %d, sent %d, received %d, compared %d: a changed mark is no loss",
				id, result.ServiceID, result.FramesTx, result.FramesRx, marks.Tags.Compared)
		}
		seen[id] = marks
	}
	return seen
}

// markedFrame is a Y.1564 frame at the far end.
type markedFrame struct {
	service uint32
	tag     uint16
	tos     byte
	to      string
}

func (f markedFrame) String() string {
	return fmt.Sprintf("service %d: VLAN %d, priority %d, DSCP %d to %s",
		f.service, f.tag&vlanIDMask, f.tag>>priorityShift, f.tos>>2, f.to)
}

func parseMarkedFrame(frame []byte, tag uint16) (markedFrame, bool) {
	const signature, service = 42, 61
	if len(frame) < service+4 || string(frame[signature:signature+6]) != "Y.1564" ||
		net.HardwareAddr(frame[6:12]).String() != masterMAC {
		return markedFrame{}, false
	}
	return markedFrame{
		service: binary.BigEndian.Uint32(frame[service:]), tag: tag, tos: frame[tosOffset],
		to: net.HardwareAddr(frame[:6]).String(),
	}, true
}

// The capture has each service's frames with its own marks, and Stem's reflector returns
// them as they came (D-STEM-178).
func TestEachServiceGoesOutAndComesBackWithItsMarks(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	const second = vethReflector + ".200"
	ip(t, "link", "add", "link", vethReflector, "name", second, "type", "vlan", "id", "200")
	ip(t, "addr", "add", "10.251.34.2/24", "dev", second)
	ip(t, "link", "set", second, "up")
	if err := master.Configure(threeServices(t)); err != nil {
		t.Fatal(err)
	}
	capture, _ := openPacketSocket(t, vethReflector)
	for id, seen := range runThreeServices(t, master) {
		if seen.Tags.Changed != 0 || len(seen.DSCP) > 1 {
			t.Errorf("service %d: %d of %d tags changed, DSCP %+v",
				id, seen.Tags.Changed, seen.Tags.Compared, seen.DSCP)
		}
	}
	onTheWire := map[string]bool{}
	for frame, control := make([]byte, largestReceived), make([]byte, 256); ; {
		length, controlLength, _, _, err := unix.Recvmsg(capture, frame, control, 0)
		if err != nil {
			break
		}
		tag, _ := tagBeside(control[:controlLength])
		if marked, ours := parseMarkedFrame(frame[:length], tag); ours {
			onTheWire[marked.String()] = true
		}
	}
	want := []string{
		"service 1: VLAN 100, priority 5, DSCP 46 to " + reflectorMAC,
		"service 2: VLAN 200, priority 0, DSCP 26 to " + reflectorMAC,
		"service 3: VLAN 100, priority 1, DSCP 0 to " + reflectorMAC,
	}
	if got := slices.Sorted(maps.Keys(onTheWire)); !slices.Equal(got, want) {
		t.Errorf("on the wire:\n%q\nwant\n%q", got, want)
	}
}

// answerByVLAN is a far end with another hardware address on each VLAN, until ctx ends. What
// it returns on VLAN 200 has lost its tag and its DSCP value.
func answerByVLAN(ctx context.Context, fd int, port *unix.SockaddrLinklayer, hosts map[uint16]net.HardwareAddr) {
	const macs, ports = 12, 34
	frame, control := make([]byte, largestReceived), make([]byte, 256)
	for ctx.Err() == nil {
		length, controlLength, _, from, err := unix.Recvmsg(fd, frame, control, 0)
		sender, known := from.(*unix.SockaddrLinklayer)
		if err != nil || !known || sender.Pkttype == unix.PACKET_OUTGOING {
			continue
		}
		tag, _ := tagBeside(control[:controlLength])
		host := hosts[tag&vlanIDMask]
		tags := binary.BigEndian.AppendUint16([]byte{0x81, 0}, tag)
		if question, valid := parseARP(frame[:length]); valid && question.operation == arpRequest {
			if question.targetIP == [4]byte{10, 251, 33, 2} && host != nil {
				_ = unix.Sendto(fd, arpAnswer(question, host, tags), 0, port)
			}
			continue
		}
		marked, ours := parseMarkedFrame(frame[:length], tag)
		if !ours || marked.to != host.String() {
			continue
		}
		if tag&vlanIDMask == 200 {
			tags, frame[tosOffset] = nil, 0
		}
		answer := slices.Concat(frame[6:macs], frame[:6], tags,
			frame[macs:ports], frame[ports+2:ports+4], frame[ports:ports+2], frame[ports+4:length])
		_ = unix.Sendto(fd, answer, 0, port) // One that is not sent shows as loss.
	}
}

// Only the service that the path treats otherwise is reported, and its frames count.
func TestAChangedMarkIsReportedForItsServiceAlone(t *testing.T) {
	requireRoot(t)
	master := newSilentVLANLink(t)
	ip(t, "link", "del", vlanReflector)
	fd, port := openPacketSocket(t, vethReflector)
	ctx, stop := context.WithCancel(t.Context())
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerByVLAN(ctx, fd, port, map[uint16]net.HardwareAddr{
			100: mac(t, reflectorMAC), 200: mac(t, "02:57:45:4d:00:77"),
		})
	}()
	defer func() {
		stop()
		<-answered
	}()
	if err := master.Configure(threeServices(t)); err != nil {
		t.Fatal(err)
	}
	for id, seen := range runThreeServices(t, master) {
		want := modtypes.MarksSeen{Tags: modtypes.TagsSeen{Compared: seen.Tags.Compared}}
		switch id {
		case voice:
			want.DSCP = []modtypes.DSCPCount{{Value: 46, Frames: seen.Tags.Compared}}
		case video:
			want.Tags.Changed = seen.Tags.Compared
			want.DSCP = []modtypes.DSCPCount{{Value: 0, Frames: seen.Tags.Compared}}
		}
		if !reflect.DeepEqual(seen, want) {
			t.Errorf("service %d: %+v, want %+v", id, seen, want)
		}
	}
}

// The service is named, because the others may be reached.
func TestAServiceThatFindsNobodyIsNamed(t *testing.T) {
	requireRoot(t)
	err := newVLANLink(t, vethReflector).Configure(threeServices(t))
	if !errors.Is(err, ErrNoNeighbor) || !strings.Contains(err.Error(), "service 2: ") {
		t.Errorf("error %v, want no neighbor for service 2", err)
	}
}
