//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	twoWayPort     = 3843
	twoWayLineRate = 100_000_000
)

func twoWayKey() [16]byte { return [16]byte([]byte("the session key.")) }

func openTestFarEnd(t *testing.T) *FarEnd {
	t.Helper()
	far, err := OpenFarEnd(&FarEndConfig{
		Interface: vethReflector, Local: netip.MustParseAddr(reflectorIP), Master: netip.MustParseAddr(masterIP),
		Key: twoWayKey(), Port: twoWayPort, LineRateBps: twoWayLineRate,
	})
	if err != nil {
		t.Fatalf("open the far end: %v", err)
	}
	return far
}

func twoWayMaster(t *testing.T) *Context {
	t.Helper()
	master := newLinkMaster(t)
	cfg := PeerConfig(vethMaster, reflectorIP, twoWayPort)
	cfg.LineRate = twoWayLineRate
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

// arrivedBytes is what vethMaster's own counter says came from the far end.
func arrivedBytes(t *testing.T) uint64 {
	t.Helper()
	text, err := os.ReadFile("/sys/class/net/" + vethMaster + "/statistics/rx_bytes")
	if err != nil {
		t.Fatal(err)
	}
	count, err := strconv.ParseUint(strings.TrimSpace(string(text)), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestEachEndOfATwoWayTrialCountsTheOthersFrames(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far, master := openTestFarEnd(t), twoWayMaster(t)
	defer far.Close()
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
}

func TestAFarEndSendsNothingToNobody(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far := openTestFarEnd(t)
	defer far.Close()
	began, before := time.Now(), arrivedBytes(t)
	_, err := far.Run(t.Context(), twoWayTrial(1, 10))
	if took := time.Since(began); !errors.Is(err, ErrNothingArrived) || took > 1500*time.Millisecond {
		t.Errorf("got %v after %v, want that nothing arrived within the warm-up", err, took)
	}
	if after := arrivedBytes(t); after != before {
		t.Errorf("SECURITY: the far end sent %d bytes without a frame of the test master's", after-before)
	}
}

func TestAFarEndNeedsItsPort(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	other, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", ":"+strconv.Itoa(twoWayPort))
	if err != nil {
		t.Fatal(err)
	}
	cfg := FarEndConfig{
		Interface: vethReflector, Local: netip.MustParseAddr(reflectorIP), Master: netip.MustParseAddr(masterIP),
		Port: twoWayPort, LineRateBps: twoWayLineRate,
	}
	if far, openErr := OpenFarEnd(&cfg); !errors.Is(openErr, ErrPortTaken) {
		t.Errorf("got %v, %v, want %v", far, openErr, ErrPortTaken)
	}
	if err = other.Close(); err != nil {
		t.Fatal(err)
	}
	openTestFarEnd(t).Close()
	openTestFarEnd(t).Close() // The first gave the port back.
}

// waitUntilItSends returns once the far end's frames arrive at the test master's port.
func waitUntilItSends(t *testing.T) {
	t.Helper()
	before := arrivedBytes(t)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if arrivedBytes(t) > before+100_000 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the far end never sent")
}

func TestTheEndOfItsContextStopsAFarEnd(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far, master := openTestFarEnd(t), twoWayMaster(t)
	defer far.Close()
	ctx, end := context.WithCancel(t.Context())
	defer end()
	done := runFarEnd(ctx, far, twoWayTrial(3, 10))
	go func() { _, _ = master.RunTwoWayTrial(twoWayKey(), twoWayTrial(3, 2)) }()
	defer master.Cancel()
	waitUntilItSends(t)
	end()
	began := time.Now()
	if result := <-done; !errors.Is(result.err, ErrCancelled) || time.Since(began) > 500*time.Millisecond {
		t.Errorf("got %v after %v, want %v at once", result.err, time.Since(began), ErrCancelled)
	}
}

// One that goes on after its session is the case that CutOff is for: this one's context
// never ends.
func TestCutOffStopsAFarEndThatDoesNotStopItself(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	far, master := openTestFarEnd(t), twoWayMaster(t)
	defer far.Close()
	trial := twoWayTrial(4, 10)
	trial.Measured = 5 * time.Second
	done := runFarEnd(context.WithoutCancel(t.Context()), far, trial)
	upwards := *trial
	upwards.RatePct = 2
	go func() { _, _ = master.RunTwoWayTrial(twoWayKey(), &upwards) }()
	defer master.Cancel()
	waitUntilItSends(t)
	if err := far.CutOff(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // What the card still holds
	before := arrivedBytes(t)
	time.Sleep(time.Second)
	if after := arrivedBytes(t); after != before {
		t.Errorf("SECURITY: %d bytes were sent after the cut", after-before)
	}
	select {
	case result := <-done:
		t.Fatalf("the far end had ended by itself (%v), so this shows nothing", result.err)
	default:
	}
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	// Its socket is gone, and with it the count of what that dropped.
	if result.outcome.Dropped != nil {
		t.Errorf("%d frames dropped by a socket that cannot be asked, want not known", *result.outcome.Dropped)
	}
}
