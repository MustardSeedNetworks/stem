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
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	twoWayPort     = 3843
	twoWayLineRate = 100_000_000
)

func twoWayKey() [16]byte { return [16]byte([]byte("the session key.")) }

func testFarEndConfig() *FarEndConfig {
	return &FarEndConfig{
		Interface: vethReflector, Local: netip.MustParseAddr(reflectorIP), Master: netip.MustParseAddr(masterIP),
		Key: twoWayKey(), Port: twoWayPort, LineRateBps: twoWayLineRate,
	}
}

func openTestFarEnd(t *testing.T) *FarEnd {
	t.Helper()
	far, err := OpenFarEnd(testFarEndConfig())
	if err != nil {
		t.Fatalf("open the far end: %v", err)
	}
	// A test that ends before it closes the far end must not keep the port from the next one.
	t.Cleanup(func() { _ = far.Close() })
	return far
}

func closeFarEnd(t *testing.T, far *FarEnd) {
	t.Helper()
	if err := far.Close(); err != nil {
		t.Errorf("close the far end: %v", err)
	}
}

func twoWayMaster(t *testing.T) *Context {
	t.Helper()
	master := newLinkMaster(t)
	cfg := PeerConfig(vethMaster, reflectorIP, twoWayPort)
	cfg.LineRate, cfg.PacketSocket = twoWayLineRate, true // XDP takes the frames before a capture.
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}
	return master
}

func twoWayTrial(number uint32, ratePct float64) *TwoWayTrial {
	return &TwoWayTrial{
		Number: number, FrameSize: 512, RatePct: ratePct, Warmup: time.Second, Measured: 2 * time.Second,
	}
}

type twoWayResult struct {
	outcome *TwoWayOutcome
	err     error
}

func runFarEnd(ctx context.Context, far *FarEnd, trial *TwoWayTrial) <-chan twoWayResult {
	done := make(chan twoWayResult, 1)
	go func() {
		outcome, err := far.Run(ctx, trial)
		done <- twoWayResult{outcome, err}
	}()
	return done
}

// arrived takes out of wire what came since the last look, and counts the far end's frames.
// Other frames are none of the test's: a system sends some on every port.
func arrived(t *testing.T, wire int) int {
	t.Helper()
	const fromPort, untilPorts = 34, 38
	source, frame, count := mac(t, reflectorMAC), make([]byte, 2048), 0
	for {
		n, _, err := unix.Recvfrom(wire, frame, unix.MSG_DONTWAIT)
		if errors.Is(err, unix.EAGAIN) {
			return count
		}
		if err != nil {
			t.Fatal(err)
		}
		if n >= untilPorts && bytes.Equal(frame[6:12], source) &&
			binary.BigEndian.Uint16(frame[fromPort:]) == twoWayPort {
			count++
		}
	}
}

// staysAsLate is that every part of a trial has frames, and none much later than the first.
func staysAsLate(t *testing.T, name string, parts []DelayPart) {
	t.Helper()
	for i, part := range parts {
		if beside := part.MeanMs - parts[0].MeanMs; part.Frames == 0 || math.Abs(beside) > 100 {
			t.Errorf("%s: part %d has %d frames, %v ms later than the first", name, i, part.Frames, beside)
		}
	}
}

func TestEachEndOfATwoWayTrialCountsTheOthersFrames(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far, master := openTestFarEnd(t), twoWayMaster(t)
	defer closeFarEnd(t, far)
	done := runFarEnd(t.Context(), far, twoWayTrial(7, 10))
	up, err := master.RunTwoWayTrial(twoWayKey(), twoWayTrial(7, 2))
	down := <-done
	if err != nil || down.err != nil {
		t.Fatalf("the test master: %v, the far end: %v", err, down.err)
	}
	for name, way := range map[string]struct{ from, to *TwoWayOutcome }{
		"up": {up, down.outcome}, "down": {down.outcome, up},
	} {
		if way.to.Dropped == nil {
			t.Fatalf("%s: a packet socket has no count of what it dropped", name)
		}
		if way.from.Sent == 0 || way.to.Received > way.from.Sent ||
			way.to.Received+*way.to.Dropped < way.from.Sent {
			t.Errorf("%s: sent %d, received %d, dropped %d by this computer",
				name, way.from.Sent, way.to.Received, *way.to.Dropped)
		}
		staysAsLate(t, name, way.to.Delays)
		if !way.to.Heard || !way.to.Overlapped || way.to.Foreign != 0 || way.to.Duplicates != 0 {
			t.Errorf("%s: %+v", name, *way.to)
		}
	}
	// 10 % and 2 % of the same link
	ratio := float64(down.outcome.Sent+down.outcome.NotSent) / float64(up.Sent+up.NotSent)
	if ratio < 4.9 || ratio > 5.1 {
		t.Errorf("the far end was due %.2f times the test master's frames, want 5", ratio)
	}
	if sent, heard := far.Progress(); sent <= down.outcome.Sent*512 || heard <= down.outcome.Received {
		t.Errorf("%d bytes and %d frames in all parts, want more than in the measured one", sent, heard)
	}
	sent, heard := far.Progress()
	closeFarEnd(t, far)
	if sentNow, heardNow := far.Progress(); sentNow != sent || heardNow != heard {
		t.Errorf(
			"after Close it sent %d bytes and heard %d frames, before it %d and %d",
			sentNow,
			heardNow,
			sent,
			heard,
		)
	}
}

// The far end begins with the first frame it gets, so the session has to give a trial that much
// longer than its parts take.
func TestATrialThatBeginsLateEndsInItsTime(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far, master := openTestFarEnd(t), twoWayMaster(t)
	defer closeFarEnd(t, far)
	trial := twoWayTrial(1, 2)
	trial.Warmup = refsession.TwoWayWarmup
	const late = refsession.TwoWayWarmup - 300*time.Millisecond
	allowed := refsession.TwoWay{Seconds: int(trial.Measured.Seconds())}.TrialTakes()
	ctx, cancel := context.WithTimeout(t.Context(), allowed)
	defer cancel()
	began := time.Now()
	done := runFarEnd(ctx, far, trial)
	time.Sleep(late)
	if _, err := master.RunTwoWayTrial(twoWayKey(), trial); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err != nil || result.outcome.Received == 0 {
		t.Fatalf("a trial that began %v late: %+v, %v", late, result.outcome, result.err)
	}
	if took := time.Since(began); took < late+trial.Warmup+trial.Measured || took > allowed {
		t.Errorf("a trial that began %v late took %v, want its parts and at most %v", late, took, allowed)
	}
}

func TestAFarEndSendsNothingToNobody(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far := openTestFarEnd(t)
	defer closeFarEnd(t, far)
	wire, _ := openPacketSocket(t, vethMaster)
	began := time.Now()
	_, err := far.Run(t.Context(), twoWayTrial(1, 10))
	if took := time.Since(began); !errors.Is(err, ErrNothingArrived) || took > 1500*time.Millisecond {
		t.Errorf("got %v after %v, want that nothing arrived within the warm-up", err, took)
	}
	if count := arrived(t, wire); count > 0 {
		t.Errorf("SECURITY: the far end sent %d frames without one of the test master's", count)
	}
}

func TestAFarEndNeedsItsPort(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	other, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", ":"+strconv.Itoa(twoWayPort))
	if err != nil {
		t.Fatal(err)
	}
	if far, openErr := OpenFarEnd(testFarEndConfig()); !errors.Is(openErr, ErrPortTaken) {
		t.Errorf("got %v, %v, want %v", far, openErr, ErrPortTaken)
	}
	if err = other.Close(); err != nil {
		t.Fatal(err)
	}
	closeFarEnd(t, openTestFarEnd(t))
	closeFarEnd(t, openTestFarEnd(t)) // The first gave the port back.
}

// waitUntilItSends returns once the far end's frames arrive at the test master's port.
func waitUntilItSends(t *testing.T, wire int) {
	t.Helper()
	count := 0
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if count += arrived(t, wire); count > 200 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the far end never sent")
}

// sendsNothingNow fails if a frame of the far end arrives within a second.
func sendsNothingNow(t *testing.T, wire int) {
	t.Helper()
	time.Sleep(100 * time.Millisecond) // What the card still holds
	arrived(t, wire)
	time.Sleep(time.Second)
	if count := arrived(t, wire); count > 0 {
		t.Errorf("SECURITY: %d frames were sent after the end", count)
	}
}

func TestTheEndOfItsContextStopsAFarEnd(t *testing.T) {
	far, done, wire, end := startSending(t, openTestFarEnd)
	defer closeFarEnd(t, far)
	end()
	began := time.Now()
	if result := <-done; !errors.Is(result.err, ErrCancelled) || time.Since(began) > 500*time.Millisecond {
		t.Errorf("got %v after %v, want %v at once", result.err, time.Since(began), ErrCancelled)
	}
	sendsNothingNow(t, wire)
}

// startSending is a far end in the middle of a trial of eight seconds, what arrives at the
// test master's port, and what ends the trial's context.
func startSending(t *testing.T, open func(*testing.T) *FarEnd) (*FarEnd, <-chan twoWayResult, int, func()) {
	t.Helper()
	requireRoot(t)
	addVethPair(t, 1)
	far, master := open(t), twoWayMaster(t)
	wire, _ := openPacketSocket(t, vethMaster)
	trial := twoWayTrial(4, 10)
	trial.Measured = 4 * time.Second
	ctx, end := context.WithCancel(context.WithoutCancel(t.Context()))
	done := runFarEnd(ctx, far, trial)
	upwards := *trial
	upwards.RatePct = 2
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_, _ = master.RunTwoWayTrial(twoWayKey(), &upwards)
	}()
	t.Cleanup(func() {
		end()
		master.Cancel()
		<-stopped
	})
	waitUntilItSends(t, wire)
	return far, done, wire, end
}

// stillRuns fails if the far end came to an end of its own, which would show nothing.
func stillRuns(t *testing.T, done <-chan twoWayResult) {
	t.Helper()
	select {
	case result := <-done:
		t.Fatalf("the far end had ended by itself: %v", result.err)
	default:
	}
}

func TestCutOffStopsAFarEndThatDoesNotStopItself(t *testing.T) {
	far, done, wire, _ := startSending(t, openTestFarEnd)
	defer closeFarEnd(t, far)
	if err := far.CutOff(); err != nil {
		t.Fatal(err)
	}
	sendsNothingNow(t, wire)
	stillRuns(t, done)
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	// Its socket is gone, and with it the count of what that dropped.
	if result.outcome.Dropped != nil {
		t.Errorf("%d frames dropped by a socket that cannot be asked, want not known", *result.outcome.Dropped)
	}
}

// Close is what a teardown calls first. It must neither wait for a trial that does not end nor
// keep others from cutting it off.
func TestCloseStopsAFarEndThatDoesNotStopItself(t *testing.T) {
	// It ends when its time is over, whatever it is told.
	far, done, wire, _ := startSending(t, func(t *testing.T) *FarEnd {
		far := openTestFarEnd(t)
		far.cancel, far.stopsWithin = func() {}, 500*time.Millisecond
		return far
	})
	closed := make(chan error, 2)
	began := time.Now()
	for range cap(closed) {
		go func() { closed <- far.Close() }()
	}
	time.Sleep(100 * time.Millisecond)
	if sent, _ := far.Progress(); sent == 0 || time.Since(began) > 400*time.Millisecond {
		t.Errorf("%d bytes sent, known after %v: Close holds up the others", sent, time.Since(began))
	}
	for range cap(closed) {
		if err := <-closed; !errors.Is(err, ErrStillRuns) || time.Since(began) > time.Second {
			t.Errorf("Close = %v after %v, want %v after half a second", err, time.Since(began), ErrStillRuns)
		}
	}
	sendsNothingNow(t, wire)
	stillRuns(t, done)
	if _, err := OpenFarEnd(testFarEndConfig()); !errors.Is(err, ErrPortTaken) {
		t.Errorf("another far end opened beside it: %v, want %v", err, ErrPortTaken)
	}
	<-done
	// All that it held is let go now, and the next one gets the same descriptors.
	next, err := OpenFarEnd(testFarEndConfig())
	for deadline := time.Now().Add(2 * time.Second); err != nil && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		next, err = OpenFarEnd(testFarEndConfig())
	}
	if err != nil {
		t.Fatalf("after its end: %v", err)
	}
	defer closeFarEnd(t, next)
	if err = far.CutOff(); err != nil {
		t.Errorf("CutOff after the end: %v", err)
	}
	far.ctx.Cancel()
	ran := runFarEnd(t.Context(), next, twoWayTrial(1, 10))
	if _, err = twoWayMaster(t).RunTwoWayTrial(twoWayKey(), twoWayTrial(1, 2)); err != nil {
		t.Fatal(err)
	}
	if result := <-ran; result.err != nil || result.outcome.Sent == 0 || result.outcome.Received == 0 {
		t.Errorf("a late CutOff or Cancel reached the next far end: %+v, %v", result.outcome, result.err)
	}
}

func TestAFarEndRunsOneTrial(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far := openTestFarEnd(t)
	if _, err := far.Run(t.Context(), twoWayTrial(1, 10)); !errors.Is(err, ErrNothingArrived) {
		t.Fatal(err)
	}
	if _, err := far.Run(t.Context(), twoWayTrial(2, 10)); !errors.Is(err, ErrCancelled) {
		t.Errorf("a second trial: %v, want %v", err, ErrCancelled)
	}
	closeFarEnd(t, far)
	if _, err := far.Run(t.Context(), twoWayTrial(3, 10)); !errors.Is(err, ErrCancelled) {
		t.Errorf("a trial after Close: %v, want %v", err, ErrCancelled)
	}
}

// The far end's frames go back with the tag that the test master's came with, and a tag takes
// room on the link.
func TestAFarEndAnswersATagOnlyWhenItFits(t *testing.T) {
	requireRoot(t)
	master := newSilentVLANLink(t)
	cfg := onVLAN(t, modtypes.VLAN{ID: 100, Source: vlanSource})
	cfg.LineRate, cfg.PeerPort = twoWayLineRate, twoWayPort
	if err := master.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	for _, fits := range []bool{false, true} {
		config := testFarEndConfig()
		config.Local, config.Master = netip.MustParseAddr(vlanReflectorIP), netip.MustParseAddr(vlanSource)
		far, err := OpenFarEnd(config)
		if err != nil {
			t.Fatal(err)
		}
		trial := twoWayTrial(1, 10)
		trial.TagFits = fits
		done := runFarEnd(t.Context(), far, trial)
		seen, err := master.RunTwoWayTrial(twoWayKey(), trial)
		result := <-done
		closeFarEnd(t, far)
		if err != nil {
			t.Fatal(err)
		}
		if !fits && (!errors.Is(result.err, ErrTagDoesNotFit) || seen.Received != 0) {
			t.Errorf("a tag that does not fit: %v, and %d frames came back", result.err, seen.Received)
		}
		if fits && (result.err != nil || seen.Received == 0) {
			t.Errorf("a tag that fits: %v, and %d frames came back", result.err, seen.Received)
		}
	}
}
