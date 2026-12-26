//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net"
	"net/netip"
	"reflect"
	"runtime"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/reflector/config"
	reflectordp "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// The reflector's end of the link has an interface on VLAN 100, which answers there.
const (
	vlanReflector   = vethReflector + ".100"
	vlanReflectorIP = "10.251.33.2"
	vlanSource      = "10.251.33.9"
)

// newVLANLink links a test master to a reflector that listens on the named interface.
func newVLANLink(t *testing.T, listens string) *Context {
	t.Helper()
	master := newSilentVLANLink(t)
	reflector, err := reflectordp.New(&config.Config{
		Interface: listens, SignatureFilter: "all", Filtering: config.FilterConfig{Port: reflectorPort},
		Reflection: config.ReflectConfig{Mode: "all"}, ForceAFPacket: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reflector.Close)
	if err = reflector.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reflector.Stop)
	return master
}

// newSilentVLANLink has a far end that answers ARP on VLAN 100 and nothing else.
func newSilentVLANLink(t *testing.T) *Context {
	t.Helper()
	addVethPair(t, 1)
	ip(t, "link", "add", "link", vethReflector, "name", vlanReflector, "type", "vlan", "id", "100")
	ip(t, "addr", "add", vlanReflectorIP+"/24", "dev", vlanReflector)
	ip(t, "link", "set", vlanReflector, "up")
	master, err := NewContext(vethMaster)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(master.Close)
	return master
}

// testCard is a card whose link returns from a restart until a time, if any.
type testCard struct {
	keep    func(ctx context.Context) (func(), error)
	returns time.Time
}

func (c testCard) Keep(ctx context.Context, _ string) (func(), error) { return c.keep(ctx) }

func (c testCard) Restart(_ string, change func()) { change() }

func (c testCard) WaitForLink(context.Context, string, func()) error { return nil }

func (c testCard) Program(string, func() modtypes.KeptProgram) modtypes.KeptProgram { return nil }

func (c testCard) DropProgram(string) {}

func (c testCard) LinkReturns(string) time.Duration { return max(time.Until(c.returns), 0) }

func onVLAN(t *testing.T, vlan modtypes.VLAN) *Config {
	cfg := PeerConfig(vethMaster, vlanReflectorIP, reflectorPort)
	cfg.LineRate, cfg.VLAN = 10_000_000, vlan
	if vlan.Card == nil {
		cfg.VLAN.Card = vlantags.New(t.TempDir(), securedir.Options{})
	}
	return &cfg
}

func tagsOfAStream(t *testing.T, master *Context, frameSize uint32) modtypes.TagsSeen {
	t.Helper()
	result, err := master.RunCustomStreamTest(&TrafficGenConfig{FrameSize: frameSize, RatePct: 10, DurationSec: 1})
	if err != nil {
		t.Fatal(err)
	}
	seen := master.MarksSeen().Tags
	if result.PacketsRecv == 0 || result.PacketsRecv != result.PacketsSent || seen.Compared != result.PacketsRecv {
		t.Errorf("sent %d, received %d, compared the tags of %d: a changed tag is no loss",
			result.PacketsSent, result.PacketsRecv, seen.Compared)
	}
	return seen
}

// The capture at the far end has the tag that was set, and it comes back (D-STEM-176).
func TestAStreamGoesOutAndComesBackOnItsVLAN(t *testing.T) {
	requireRoot(t)
	for _, frameSize := range []uint32{74, 1522} {
		master := newVLANLink(t, vethReflector)
		capture, _ := openPacketSocket(t, vethReflector)
		if err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100, Priority: 5, Source: vlanSource})); err != nil {
			t.Fatal(err)
		}
		if seen := tagsOfAStream(t, master, frameSize); seen.Changed != 0 {
			t.Errorf("%d bytes: %d of %d tags changed", frameSize, seen.Changed, seen.Compared)
		}
		if got := tagAtTheFarEnd(t, capture); got != "8100a064" {
			t.Errorf("%d bytes: the far end received tag %q, want 8100a064", frameSize, got)
		}
		ip(t, "link", "del", vethMaster)
	}
}

// A VLAN interface sends with priority 0 whatever it received: a path that loses the
// priority, and the run that must not pass.
func TestALostPriorityIsReportedAndNotCountedAsLoss(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vlanReflector)
	if err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100, Priority: 5, Source: vlanSource})); err != nil {
		t.Fatal(err)
	}
	seen := tagsOfAStream(t, master, 512)
	if seen.Changed != seen.Compared || seen.ChangedTo == nil || *seen.ChangedTo != (modtypes.Tag{ID: 100}) {
		t.Errorf("%d of %d tags changed, to %+v; want all, to VLAN 100 with priority 0",
			seen.Changed, seen.Compared, seen.ChangedTo)
	}
}

func arpAnswer(question arpMessage, own, tags []byte) []byte {
	return slices.Concat(question.senderMAC[:], own, tags, []byte{0x08, 0x06}, arpHead(arpReply),
		own, question.targetIP[:], question.senderMAC[:], question.senderIP[:], make([]byte, shortestSent/4))
}

// answerOverPath is a far end whose every answer, ARP included, comes back with the given
// tags in place of the sender's, until ctx ends. The hosts there are MACs by address.
func answerOverPath(
	ctx context.Context, fd int, port *unix.SockaddrLinklayer, hosts map[string]net.HardwareAddr, tags []byte,
) {
	const (
		macs, header = 12, 14
		ports        = header + 20
	)
	frame := make([]byte, largestReceived)
	for ctx.Err() == nil {
		length, from, err := unix.Recvfrom(fd, frame, 0)
		if err != nil {
			continue
		}
		sender, known := from.(*unix.SockaddrLinklayer)
		if !known || sender.Pkttype == unix.PACKET_OUTGOING {
			continue
		}
		if question, valid := parseARP(frame[:length]); valid && question.operation == arpRequest {
			if host := hosts[netip.AddrFrom4(question.targetIP).String()]; host != nil {
				_ = unix.Sendto(fd, arpAnswer(question, host, tags), 0, port)
			}
			continue
		}
		if length < ports+4 ||
			binary.BigEndian.Uint16(frame[macs:]) != unix.ETH_P_IP ||
			binary.BigEndian.Uint16(frame[ports+2:]) != reflectorPort {
			continue
		}
		answer := slices.Concat(frame[6:macs], frame[:6], tags,
			frame[macs:ports], frame[ports+2:ports+4], frame[ports:ports+2], frame[ports+4:length])
		_ = unix.Sendto(fd, answer, 0, port) // One that is not sent shows as loss.
	}
}

// Frames whose tag a path changed came back, so they are no loss. The path changes ARP the
// same way, and the test has to start all the same.
func TestAPathThatChangesTheTagIsReportedAndNotCountedAsLoss(t *testing.T) {
	requireRoot(t)
	sent := modtypes.Tag{ID: 100, Priority: 5}
	for name, tc := range map[string]struct {
		tags         []byte
		outer, inner *modtypes.Tag
	}{
		"tag removed": {nil, nil, nil},
		"tag added": {
			[]byte{0x88, 0xa8, 0, 5, 0x81, 0, 0xa0, 100}, &modtypes.Tag{ID: 5, Service: true}, &sent,
		},
		"other VLAN": {[]byte{0x81, 0, 0xa0, 200}, &modtypes.Tag{ID: 200, Priority: 5}, nil},
	} {
		for path, refuses := range map[string]error{"XDP": nil, "AF_PACKET": errors.New("not supported")} {
			t.Run(name+"/"+path, func(t *testing.T) {
				master := newSilentVLANLink(t)
				ip(t, "link", "del", vlanReflector)
				ip(t, "link", "set", vethReflector, "mtu", "1600")
				fd, port := openPacketSocket(t, vethReflector)
				hosts := map[string]net.HardwareAddr{vlanReflectorIP: mac(t, reflectorMAC)}
				ctx, stop := context.WithCancel(t.Context())
				answered := make(chan struct{})
				go func() {
					defer close(answered)
					answerOverPath(ctx, fd, port, hosts, tc.tags)
				}()
				defer func() {
					stop()
					<-answered
				}()
				vlan := modtypes.VLAN{ID: 100, Priority: 5, Source: vlanSource}
				vlan.Card = testCard{keep: func(context.Context) (func(), error) { return func() {}, refuses }}
				if err := master.Configure(onVLAN(t, vlan)); err != nil {
					t.Fatal(err)
				}
				seen := tagsOfAStream(t, master, 512)
				if seen.Changed != seen.Compared || !reflect.DeepEqual(seen.ChangedTo, tc.outer) ||
					!reflect.DeepEqual(seen.Inner, tc.inner) {
					t.Errorf("%d of %d tags changed, to %+v and %+v; want all, to %+v and %+v",
						seen.Changed, seen.Compared, seen.ChangedTo, seen.Inner, tc.outer, tc.inner)
				}
				if used, _ := master.PacketPath(); (used.Path == packetpath.PathXDP) != (refuses == nil) {
					t.Errorf("path %+v", used)
				}
			})
		}
	}
}

// The user of the address answers over the same path, so its tags are changed too.
func TestAnAddressInUseIsNoticedOnAPathThatChangesTags(t *testing.T) {
	requireRoot(t)
	const user = "02:57:45:4d:00:77"
	for name, tags := range map[string][]byte{
		"tag removed": nil,
		"tag added":   {0x88, 0xa8, 0, 5, 0x81, 0, 0, 100},
		"other VLAN":  {0x81, 0, 0, 200},
	} {
		t.Run(name, func(t *testing.T) {
			master := newSilentVLANLink(t)
			ip(t, "link", "del", vlanReflector)
			fd, port := openPacketSocket(t, vethReflector)
			hosts := map[string]net.HardwareAddr{
				vlanReflectorIP: mac(t, reflectorMAC), vlanSource: mac(t, user),
			}
			ctx, stop := context.WithCancel(t.Context())
			answered := make(chan struct{})
			go func() {
				defer close(answered)
				answerOverPath(ctx, fd, port, hosts, tags)
			}()
			defer func() {
				stop()
				<-answered
			}()
			err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100, Source: vlanSource}))
			if taken, ok := errors.AsType[*AddressTakenError](err); !ok || taken.User.String() != user {
				t.Errorf("error %v, want the address in use by %s", err, user)
			}
		})
	}
}

func TestAPortsVLANInterfaceFindsThePeer(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	const own = vethMaster + ".100"
	ip(t, "link", "add", "link", vethMaster, "name", own, "type", "vlan", "id", "100")
	ip(t, "addr", "add", "10.251.33.1/24", "dev", own)
	ip(t, "link", "set", own, "up")
	ip(t, "neigh", "replace", vlanReflectorIP, "lladdr", reflectorMAC, "dev", own, "nud", "permanent")
	if err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100, Priority: 5})); err != nil {
		t.Fatal(err)
	}
	if seen := tagsOfAStream(t, master, 512); seen.Changed != 0 {
		t.Errorf("%d of %d tags changed", seen.Changed, seen.Compared)
	}
}

func TestNobodyOnAnotherVLANIsFound(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 101, Source: vlanSource}))
	if !errors.Is(err, ErrNoNeighbor) {
		t.Errorf("error %v, want no neighbor", err)
	}
}

// To use another device's address would take that device's traffic away.
func TestAnotherDevicesAddressIsNotUsed(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	ip(t, "addr", "add", vlanSource+"/24", "dev", vlanReflector)
	capture, _ := openPacketSocket(t, vethReflector)
	err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100, Source: vlanSource}))
	if taken, ok := errors.AsType[*AddressTakenError](err); !ok || taken.User.String() != reflectorMAC {
		t.Errorf("error %v, want the address in use by %s", err, reflectorMAC)
	}
	frame := make([]byte, largestReceived)
	asked := 0
	for {
		length, readErr := unix.Read(capture, frame)
		if readErr != nil {
			break
		}
		message, valid := parseARP(frame[:length])
		if !valid || message.operation != arpRequest || message.targetIP != [4]byte{10, 251, 33, 9} {
			continue
		}
		asked++
		if message.senderIP != [4]byte{} {
			t.Errorf("the question names %v as this computer's address", message.senderIP)
		}
	}
	if asked == 0 {
		t.Error("nobody was asked for the address")
	}
}

// A switch asks after an address the same way as Stem does, which means no use of it. The
// answer holds for the tests of one run.
func TestAnAddressIsAskedForOnceInARun(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	wire, port := openPacketSocket(t, vethReflector)
	vlan := modtypes.VLAN{ID: 100, Source: vlanSource, FreeSources: map[string]bool{}}
	probe := arpQuestion(mac(t, "02:57:45:4d:00:77"), vlan, [4]byte{}, [4]byte{10, 251, 33, 9})
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			_ = unix.Sendto(wire, probe, 0, port)
			time.Sleep(20 * time.Millisecond)
		}
	}()
	capture, _ := openPacketSocket(t, vethReflector)
	for range 2 {
		if err := master.Configure(onVLAN(t, vlan)); err != nil {
			t.Error(err)
		}
	}
	stop()
	<-stopped
	own, asked := mac(t, masterMAC), 0
	for frame := make([]byte, largestReceived); ; {
		length, err := unix.Read(capture, frame)
		if err != nil {
			break
		}
		message, valid := parseARP(frame[:length])
		if valid && message.senderIP == [4]byte{} && bytes.Equal(message.senderMAC[:], own) {
			asked++
		}
	}
	if asked != arpQuestions {
		t.Errorf("asked %d times, want %d", asked, arpQuestions)
	}
}

// Nobody hears the question for the address while a switch holds the port. A user of the
// address that shows up when the port is open must be noticed all the same.
func TestTheAddressIsAskedForAgainAfterAWait(t *testing.T) {
	requireRoot(t)
	master := newSilentVLANLink(t)
	ip(t, "link", "del", vlanReflector)
	fd, port := openPacketSocket(t, vethReflector)
	peer, user := mac(t, reflectorMAC), mac(t, "02:57:45:4d:00:77")
	tags := []byte{0x81, 0, 0, 100}
	var open atomic.Bool
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		found := false
		for frame := make([]byte, largestReceived); ctx.Err() == nil; {
			length, _, err := unix.Recvfrom(fd, frame, 0)
			if err != nil || !open.Load() {
				continue
			}
			switch question, valid := parseARP(frame[:length]); {
			case !valid || question.operation != arpRequest:
			case question.senderIP != [4]byte{}:
				found = true
				_ = unix.Sendto(fd, arpAnswer(question, peer, tags), 0, port)
			case found:
				_ = unix.Sendto(fd, arpAnswer(question, user, tags), 0, port)
			}
		}
	}()
	defer func() {
		stop()
		<-stopped
	}()
	vlan := modtypes.VLAN{ID: 100, Source: vlanSource, FreeSources: map[string]bool{}}
	vlan.OnWait = func(bool) { open.Store(true) }
	vlan.Card = testCard{
		keep: func(context.Context) (func(), error) { return func() {}, nil }, returns: time.Now().Add(time.Minute),
	}
	err := master.Configure(onVLAN(t, vlan))
	if taken, ok := errors.AsType[*AddressTakenError](err); !ok || taken.User.String() != user.String() {
		t.Errorf("error %v, want the address in use by %s", err, user)
	}
}

// Its card may drop every answer, which must not read as loss on the path.
func TestAVLANWithoutAnInterfaceNeedsPromiscuousMode(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	refusePromiscuousMode(t)
	err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100, Source: vlanSource}))
	if !errors.Is(err, ErrNotPromiscuous) {
		t.Errorf("error %v, want promiscuous mode refused", err)
	}
}

// Another test master on the wire sends the same signatures and numbers, with times of its
// own clock. A promiscuous port receives them, and they must not hide a loss.
func TestAnotherMastersTaggedFramesAreNoAnswers(t *testing.T) {
	requireRoot(t)
	for name, refuses := range map[string]error{"XDP": nil, "AF_PACKET": errors.New("operation not supported")} {
		t.Run(name, func(t *testing.T) {
			master := newVLANLink(t, vethReflector)
			vlan := modtypes.VLAN{ID: 100, Source: vlanSource}
			vlan.Card = testCard{keep: func(context.Context) (func(), error) { return func() {}, refuses }}
			if err := master.Configure(onVLAN(t, vlan)); err != nil {
				t.Fatal(err)
			}
			wire, address := openPacketSocket(t, vethReflector)
			frame := anotherMastersFrame(t)
			done, stopped := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(stopped)
				for number := uint32(0); ; number++ {
					select {
					case <-done:
						return
					case <-time.After(100 * time.Microsecond):
						binary.BigEndian.PutUint32(frame[othersNumber:], number)
						_ = unix.Sendto(wire, frame, 0, address)
					}
				}
			}()
			tagsOfAStream(t, master, 512)
			close(done)
			<-stopped
		})
	}
}

// othersNumber is where anotherMastersFrame has its number, with the time behind it.
const othersNumber = 53

// anotherMastersFrame is one from another test master to another reflector, by a clock that
// is ahead.
func anotherMastersFrame(t *testing.T) []byte {
	t.Helper()
	frame := probe(t, "81000064")
	const addresses, toPort, signature = 30, 40, 46
	copy(frame, mac(t, "02:57:45:4d:00:77"))
	copy(frame[addresses:], net.IPv4(10, 251, 33, 77).To4())
	copy(frame[addresses+net.IPv4len:], net.IPv4(10, 251, 33, 78).To4())
	binary.BigEndian.PutUint16(frame[toPort:], defaultSourcePort)
	copy(frame[signature:], "CUSTOM ")
	binary.BigEndian.PutUint64(frame[othersNumber+4:], math.MaxUint32<<30)
	return frame
}

// A switch may hold a port that came up from the network while the link is there.
func TestThePeerIsAskedForUntilTheLinkIsBack(t *testing.T) {
	requireRoot(t)
	for name, tc := range map[string]struct {
		returns   time.Duration
		answers   bool
		cancelled bool
		want      error
		waits     []bool
	}{
		"back in time":            {returns: 20 * time.Second, answers: true, waits: []bool{true, false}},
		"too late":                {returns: 4 * time.Second, want: ErrNoNeighbor, waits: []bool{true, false}},
		"no restart":              {want: ErrNoNeighbor},
		"cancelled":               {returns: time.Minute, cancelled: true, want: ErrCancelled, waits: []bool{true, false}},
		"cancelled in the search": {cancelled: true, want: ErrCancelled},
	} {
		t.Run(name, func(t *testing.T) {
			master := newVLANLink(t, vethReflector)
			ip(t, "link", "set", vlanReflector, "down")
			var waits []bool
			vlan := modtypes.VLAN{ID: 100, Source: vlanSource}
			vlan.Card = testCard{
				keep:    func(context.Context) (func(), error) { return func() {}, nil },
				returns: time.Now().Add(tc.returns),
			}
			vlan.OnWait = func(waiting bool) {
				waits = append(waits, waiting)
				switch {
				case waiting && tc.answers:
					ip(t, "link", "set", vlanReflector, "up")
				case waiting && tc.cancelled:
					go master.Cancel()
				}
			}
			if tc.cancelled && tc.returns == 0 {
				// While the only search is on, and nothing else looks at the cancel after it.
				defer time.AfterFunc(arpAnswerWait/2, master.Cancel).Stop()
			}
			if err := master.Configure(onVLAN(t, vlan)); !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
			if !slices.Equal(waits, tc.waits) {
				t.Errorf("waiting %v, want %v", waits, tc.waits)
			}
			ip(t, "link", "del", vethMaster)
		})
	}
}

// Its frames have another tag than the test sends.
func TestAServiceVLANInterfaceIsNotUsed(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	const service = vethMaster + ".s"
	ip(t, "link", "add", "link", vethMaster, "name", service, "type", "vlan", "proto", "802.1ad", "id", "100")
	err := master.Configure(onVLAN(t, modtypes.VLAN{ID: 100}))
	if !errors.Is(err, netif.ErrServiceVLAN) {
		t.Errorf("error %v, want %v", err, netif.ErrServiceVLAN)
	}
	const own = vethMaster + ".100"
	ip(t, "link", "add", "link", vethMaster, "name", own, "type", "vlan", "id", "100")
	if name, findErr := netif.VLANInterface(vethMaster, 100); name != own || findErr != nil {
		t.Errorf("interface %q, error %v, want %q", name, findErr, own)
	}
	asAnyone(t, func() {
		if name, findErr := netif.VLANInterface(vethMaster, 100); name != own || findErr != nil {
			t.Errorf("as an account without rights: interface %q, error %v, want %q", name, findErr, own)
		}
	})
}

// asAnyone calls do as an account that is not root, as Stem's service is. Only do's own thread
// changes, and it ends with the goroutine that never unlocks it.
func asAnyone(t *testing.T, do func()) {
	t.Helper()
	done := make(chan syscall.Errno)
	go func() {
		runtime.LockOSThread()
		const nobody = 65534
		_, _, errno := syscall.RawSyscall(unix.SYS_SETRESUID, nobody, nobody, nobody)
		if errno == 0 {
			do()
		}
		done <- errno
	}()
	if errno := <-done; errno != 0 {
		t.Fatal(errno)
	}
}

func TestACancelEndsTheWaitForTheCard(t *testing.T) {
	requireRoot(t)
	master := newVLANLink(t, vethReflector)
	waits := make(chan struct{})
	vlan := modtypes.VLAN{ID: 100, Source: vlanSource}
	vlan.Card = testCard{keep: func(ctx context.Context) (func(), error) {
		close(waits)
		<-ctx.Done()
		return nil, context.Cause(ctx)
	}}
	go func() {
		<-waits
		master.Cancel()
	}()
	if err := master.Configure(onVLAN(t, vlan)); !errors.Is(err, ErrCancelled) {
		t.Errorf("error %v, want %v", err, ErrCancelled)
	}
}

// On XDP the card must leave the tags in the answers. One that does not costs XDP.
func TestATaggedTestKeepsTheTagsOnTheCard(t *testing.T) {
	requireRoot(t)
	for name, tc := range map[string]struct {
		refuses  error
		path     packetpath.Path
		released int
	}{
		"stops stripping": {nil, packetpath.PathXDP, 1},
		"refuses":         {errors.New("operation not supported"), packetpath.PathAFPacket, 0},
	} {
		t.Run(name, func(t *testing.T) {
			master := newVLANLink(t, vethReflector)
			released := 0
			vlan := modtypes.VLAN{ID: 100, Priority: 5, Source: vlanSource}
			vlan.Card = testCard{
				keep: func(context.Context) (func(), error) { return func() { released++ }, tc.refuses },
			}
			if err := master.Configure(onVLAN(t, vlan)); err != nil {
				t.Fatal(err)
			}
			if seen := tagsOfAStream(t, master, 512); seen.Changed != 0 {
				t.Errorf("%d of %d tags changed", seen.Changed, seen.Compared)
			}
			// A card may drop the answers of a VLAN without an interface here otherwise.
			wantPromiscuous(t, vethMaster, "during the test", true)
			path, _ := master.PacketPath()
			if path.Path != tc.path {
				t.Errorf("path %+v, want %s", path, tc.path)
			}
			if tc.refuses != nil &&
				(path.FallbackReason == nil || *path.FallbackReason != packetpath.ReasonVLANStripping) {
				t.Errorf("path %+v does not say why", path)
			}
			master.Close()
			wantPromiscuous(t, vethMaster, "after the test", false)
			if released != tc.released {
				t.Errorf("released %d times, want %d", released, tc.released)
			}
			ip(t, "link", "del", vethMaster)
		})
	}
}
