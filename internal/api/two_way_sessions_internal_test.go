// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"math"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

func TestATwoWayLoadHasToFitTheLink(t *testing.T) {
	gigabit := linkspeed.Speed{Mbps: 1000}
	halfDuplex := linkspeed.Speed{Mbps: 500, Limit: linkspeed.HalfDuplex}
	const full = 1000.0 * 1518 / 1538 // what 1 Gbps carries of frames of 1518 bytes
	for name, tc := range map[string]struct {
		speed    linkspeed.Speed
		up, down float64
		want     refsession.Reason
		limit    float64
	}{
		"both ways full":         {gigabit, full, full, "", 0},
		"too much down":          {gigabit, 1, full + 0.01, refsession.ReasonLink, full},
		"too much up":            {gigabit, full + 0.01, 1, refsession.ReasonLink, full},
		"tagged by the system":   {linkspeed.Speed{Mbps: 1000, TagBytes: 4}, 1, full, refsession.ReasonLink, 1000.0 * 1518 / 1542},
		"half duplex, one way":   {halfDuplex, 1, full - 1, "", 0},
		"half duplex, too much":  {halfDuplex, full / 2, full/2 + 0.01, refsession.ReasonLinkShared, full},
		"half duplex, both full": {halfDuplex, full, full, refsession.ReasonLinkShared, full},
		"unknown":                {linkspeed.Speed{}, 1, 1, refsession.ReasonLinkUnknown, 0},
	} {
		refused := twoWayLoad{frameSize: 1518, up: tc.up, down: tc.down}.fits(tc.speed)
		if refused == nil {
			refused = &refsession.RefusedError{}
		}
		if refused.Reason != tc.want || math.Abs(refused.Limit-tc.limit) > 1e-6 {
			t.Errorf("%s: refused for %q above %g, want %q above %g",
				name, refused.Reason, refused.Limit, tc.want, tc.limit)
		}
	}
}

// standInFarEnd is a far end without a network.
type standInFarEnd struct {
	run         func(ctx context.Context, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error)
	closes      func() error
	released    chan struct{}
	sent, heard atomic.Uint64
}

func (f *standInFarEnd) Run(ctx context.Context, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
	return f.run(ctx, trial)
}

func (f *standInFarEnd) Progress() (uint64, uint64) { return f.sent.Load(), f.heard.Load() }

func (f *standInFarEnd) Released() <-chan struct{} { return f.released }

func (f *standInFarEnd) Close() error {
	if f.closes == nil {
		return nil
	}
	return f.closes()
}

// twoWayReflector is a reflector with a stand-in for its far end.
type twoWayReflector struct {
	*twoWaySessions

	far *standInFarEnd
	// opened is what the far end was opened with, and openErr why it cannot be.
	opened  chan dataplane.FarEndConfig
	openErr error
	speed   atomic.Pointer[linkspeed.Speed]
	halted  atomic.Bool
}

func newTwoWayReflector(far *standInFarEnd) *twoWayReflector {
	r := &twoWayReflector{far: far, opened: make(chan dataplane.FarEndConfig, 4)}
	r.speed.Store(&linkspeed.Speed{Mbps: 1000})
	r.twoWaySessions = &twoWaySessions{
		open: func(cfg *dataplane.FarEndConfig) (farEnd, error) {
			if r.openErr != nil {
				return nil, r.openErr
			}
			r.opened <- *cfg
			return r.far, nil
		},
		link:          func(*refsession.Session) (string, linkspeed.Speed) { return "eth1", *r.speed.Load() },
		reflectorPort: func() uint16 { return sessionPort },
	}
	return r
}

// serve makes it a paired reflector, and returns what opens a session of a test with it.
func (r *twoWayReflector) serve(t *testing.T) func(refsession.Request) (*refsession.Client, error) {
	t.Helper()
	f := &broadcastReflector{}
	code := pairedAs(t, &pairedSessions{
		reflector: func() broadcaster { return f },
		linkMbps:  func(*refsession.Session) float64 { return r.speed.Load().Mbps },
		twoWay:    r.twoWaySessions,
		halt:      func() { r.halted.Store(true) },
		every:     time.Millisecond,
	}, 1000, func(context.Context, *refsession.Session, net.Conn) {}, r.run)
	return func(request refsession.Request) (*refsession.Client, error) {
		return refsession.Open(t.Context(), code, request)
	}
}

func (r *twoWayReflector) open(t *testing.T) *refsession.Client {
	t.Helper()
	client, err := r.serve(t)(twoWayOf(900))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func twoWayOf(mbps float64) refsession.Request {
	return refsession.Request{
		Test: refsession.TestTwoWay, Duration: time.Minute, RateMbps: mbps,
		TwoWay: &refsession.TwoWay{UpMbps: mbps, FrameSize: 1518, Seconds: 1},
	}
}

func countedTrial(t *testing.T, client *refsession.Client, trial refsession.Trial) (refsession.TrialCounts, error) {
	t.Helper()
	if err := client.StartTrial(t.Context(), trial); err != nil {
		return refsession.TrialCounts{}, err
	}
	return client.TrialCounts(t.Context(), trial.Number)
}

func TestAReflectorRunsItsHalfOfATrial(t *testing.T) {
	dropped := uint64(3)
	far := &standInFarEnd{}
	trials := make(chan dataplane.TwoWayTrial, 1)
	far.run = func(_ context.Context, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
		trials <- *trial
		far.sent.Store(5_000_000)
		far.heard.Store(700)
		return &dataplane.TwoWayOutcome{
			Sent: 9, NotSent: 1, Uneven: 2, Seconds: 1, Received: 7, Duplicates: 4, Foreign: 5,
			Dropped: &dropped, Heard: true, Overlapped: true,
		}, nil
	}
	r := newTwoWayReflector(far)
	client := r.open(t)
	counts, err := countedTrial(t, client, refsession.Trial{Number: 1, UpMbps: 100, DownMbps: 759, Seconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	want := refsession.TrialCounts{
		Number: 1, Sent: 9, NotSent: 1, Uneven: 2, Seconds: 1, Received: 7, Duplicates: 4, Foreign: 5, Overlapped: true,
	}
	if counts.Dropped == nil || *counts.Dropped != dropped {
		t.Errorf("dropped %v, want %d", counts.Dropped, dropped)
	}
	if counts.Dropped = nil; counts != want {
		t.Errorf("counts %+v, want %+v", counts, want)
	}
	home := netip.MustParseAddr("127.0.0.1")
	if got := <-r.opened; got != (dataplane.FarEndConfig{
		Interface: "eth1", Local: home, Master: home, Key: client.Key(), Port: 3843, LineRateBps: 1_000_000_000,
	}) {
		t.Errorf("SECURITY: the far end was opened with %+v", got)
	}
	// 759 Mbps of frames of 1518 bytes are 769 Mbps with the preamble and the gap.
	if got := <-trials; math.Abs(got.RatePct-76.9) > 1e-9 || !got.TagFits || got.FrameSize != 1518 ||
		got.Number != 1 || got.Warmup != refsession.TwoWayWarmup || got.Measured != time.Second {
		t.Errorf("the far end ran %+v", got)
	}
}

func TestATrialAtTheFullRateHasNoRoomForATag(t *testing.T) {
	fits := make(chan bool, 1)
	r := newTwoWayReflector(&standInFarEnd{
		run: func(_ context.Context, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
			fits <- trial.TagFits
			return nil, dataplane.ErrTagDoesNotFit
		},
	})
	const full = 1000.0 * 1518 / 1538
	client, err := r.serve(t)(twoWayOf(full))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	_, err = countedTrial(t, client, refsession.Trial{Number: 1, UpMbps: full, DownMbps: full, Seconds: 1})
	if failed, ok := errors.AsType[*refsession.TrialError](err); !ok || failed.Failure != refsession.TrialLink {
		t.Errorf("a tag on a full link: %v, want %s", err, refsession.TrialLink)
	}
	if <-fits {
		t.Error("the far end was told that a tag fits")
	}
}

func TestATestMasterIsToldWhyTheFarEndDidNotRun(t *testing.T) {
	for err, want := range map[error]refsession.TrialFailure{
		dataplane.ErrPortTaken: refsession.TrialNoPort, dataplane.ErrNothingArrived: refsession.TrialNothingArrived,
		dataplane.ErrTwoTags: refsession.TrialTwoTags, errors.New("no memory"): refsession.TrialFailed,
	} {
		r := newTwoWayReflector(nil)
		r.openErr = err
		_, got := countedTrial(t, r.open(t), refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 1})
		if failed, ok := errors.AsType[*refsession.TrialError](got); !ok || failed.Failure != want {
			t.Errorf("%v: the test master was told %v, want %s", err, got, want)
		}
	}
}

// The reflector would answer the frames that the trial counts.
func TestATrialNeedsAnotherPortThanTheReflector(t *testing.T) {
	r := newTwoWayReflector(nil)
	r.reflectorPort = func() uint16 { return refsession.TwoWayPort }
	_, err := countedTrial(t, r.open(t), refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 1})
	if failed, ok := errors.AsType[*refsession.TrialError](err); !ok || failed.Failure != refsession.TrialNoPort {
		t.Errorf("a reflector on port %d: %v", refsession.TwoWayPort, err)
	}
}

func TestATwoWaySessionIsRefusedAboveTheLink(t *testing.T) {
	open := newTwoWayReflector(nil).serve(t)
	client, err := open(twoWayOf(990))
	if err == nil {
		_ = client.Close()
	}
	if refused, ok := errors.AsType[*refsession.RefusedError](err); !ok || refused.Reason != refsession.ReasonLink {
		t.Errorf("990 Mbps of frames over 1000 Mbps: %v, want it refused", err)
	}
}

// untilTold runs until its context is over.
func untilTold(ctx context.Context, _ *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
	<-ctx.Done()
	return nil, dataplane.ErrCancelled
}

// The trial has ended, whatever is left of it: nothing is stopped and its counts hold.
func TestATrialThatCannotBeTidiedUpStillCounts(t *testing.T) {
	r := newTwoWayReflector(&standInFarEnd{
		run: func(context.Context, *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
			return &dataplane.TwoWayOutcome{Sent: 9, Seconds: 1, Received: 7}, nil
		},
		closes: func() error { return errors.New("the port is still held") },
	})
	counts, err := countedTrial(t, r.open(t), refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 1})
	if err != nil || counts.Sent != 9 || counts.Received != 7 {
		t.Errorf("counts %+v, %v", counts, err)
	}
	if r.halted.Load() || r.ready(refsession.TestTwoWay) != nil {
		t.Error("the reflector was stopped, or refuses the next session, after a trial that had ended")
	}
}

// The same after the end of the session, when the trial heeds it.
func TestATrialThatEndsWithItsSessionStopsNothing(t *testing.T) {
	closed := make(chan struct{})
	r := newTwoWayReflector(&standInFarEnd{
		run: func(context.Context, *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
			<-closed
			time.Sleep(100 * time.Millisecond) // The word of Close comes first.
			return nil, dataplane.ErrCancelled
		},
		closes: sync.OnceValue(func() error {
			defer close(closed)
			return errors.New("the port is still held")
		}),
	})
	open := r.serve(t)
	client, err := open(twoWayOf(900))
	if err != nil {
		t.Fatal(err)
	}
	if err = client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 1},
	); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	if !opensNow(t, open, twoWayOf(900)) || r.halted.Load() {
		t.Error("the reflector was stopped, or refuses the next session, after a trial that had ended")
	}
}

// A driver that does not answer must not hold up the count, nor the end of the session.
func TestALinkThatDoesNotAnswerEndsTheTrial(t *testing.T) {
	far := &standInFarEnd{run: untilTold}
	r := newTwoWayReflector(far)
	hang := make(chan struct{})
	defer close(hang)
	var hangs atomic.Bool
	r.link = func(*refsession.Session) (string, linkspeed.Speed) {
		if hangs.Load() {
			<-hang
		}
		return "eth1", linkspeed.Speed{Mbps: 1000}
	}
	client := r.open(t)
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 900, Seconds: 1},
	); err != nil {
		t.Fatal(err)
	}
	hangs.Store(true)
	time.Sleep(twoWayLinkEvery + 200*time.Millisecond)
	far.sent.Store(1 << 40) // Far above the rate: whoever counts it ends the session.
	select {
	case <-client.Done():
	case <-time.After(time.Second):
	}
	if client.Why() != refsession.ReasonExceeded {
		t.Errorf("the session ended for %q, want %q: the count waits for the driver",
			client.Why(), refsession.ReasonExceeded)
	}

	hangs.Store(false)
	far.sent.Store(0)
	if client = r.open(
		t,
	); client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 1},
	) != nil {
		t.Fatal("no second trial")
	}
	hangs.Store(true)
	select {
	case <-client.Done():
	case <-time.After(5 * time.Second):
	}
	if client.Why() != refsession.ReasonLinkUnknown {
		t.Errorf("the session ended for %q, want %q", client.Why(), refsession.ReasonLinkUnknown)
	}
}

func TestATrialEndsWhenItsLinkBecomesTooSlow(t *testing.T) {
	for name, tc := range map[string]struct {
		speed linkspeed.Speed
		want  refsession.Reason
	}{
		"slower":  {linkspeed.Speed{Mbps: 100}, refsession.ReasonLink},
		"unknown": {linkspeed.Speed{}, refsession.ReasonLinkUnknown},
	} {
		r := newTwoWayReflector(&standInFarEnd{run: untilTold})
		client := r.open(t)
		if err := client.StartTrial(
			t.Context(),
			refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 900, Seconds: 1},
		); err != nil {
			t.Fatal(err)
		}
		r.speed.Store(&tc.speed)
		select {
		case <-client.Done():
		case <-time.After(2 * time.Second):
		}
		if client.Why() != tc.want {
			t.Errorf("%s: the session ended for %q, want %q", name, client.Why(), tc.want)
		}
	}
}

// opensNow is whether a session opens. Only one that is still ending may refuse it.
func opensNow(
	t *testing.T, open func(refsession.Request) (*refsession.Client, error), request refsession.Request,
) bool {
	t.Helper()
	client, err := open(request)
	if err == nil {
		_ = client.Close()
		return true
	}
	if refused, ok := errors.AsType[*refsession.RefusedError](err); !ok || refused.Reason != refsession.ReasonEnding {
		t.Errorf("%s: %v, want %s", request.Test, err, refsession.ReasonEnding)
	}
	return false
}

// A trial that ignores its end is left behind: the session is cleared away, the reflector is
// stopped, and no test runs that the trial could still disturb.
func TestATrialThatDoesNotEndIsLeftBehind(t *testing.T) {
	broadcast := refsession.Request{
		Test: refsession.TestBroadcast, Duration: time.Minute, RateMbps: 8, MAC: net.HardwareAddr{2, 0, 0, 0, 0, 1},
	}
	for name, tc := range map[string]struct {
		err       error
		broadcast bool
	}{
		"cut off":        {dataplane.ErrStillRuns, true},
		"may still send": {errors.Join(dataplane.ErrStillRuns, dataplane.ErrStillSends), false},
	} {
		t.Run(name, func(t *testing.T) {
			returns, released := make(chan struct{}), make(chan struct{})
			r := newTwoWayReflector(&standInFarEnd{
				run: func(context.Context, *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
					<-returns
					return nil, dataplane.ErrCancelled
				},
				closes:   func() error { return tc.err },
				released: released,
			})
			open := r.serve(t)
			opens := func(request refsession.Request) bool { return opensNow(t, open, request) }
			client, err := open(twoWayOf(900))
			if err != nil {
				t.Fatal(err)
			}
			if err = client.StartTrial(
				t.Context(),
				refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 1},
			); err != nil {
				t.Fatal(err)
			}
			_ = client.Close()
			eventually(t, "the reflector was not stopped", r.halted.Load)
			if opens(twoWayOf(900)) {
				t.Error("SECURITY: another two-way test ran beside the one that did not end")
			}
			if opens(broadcast) != tc.broadcast {
				t.Errorf("a one-way test may run: %t, want %t", !tc.broadcast, tc.broadcast)
			}
			close(returns)
			time.Sleep(50 * time.Millisecond)
			if opens(twoWayOf(900)) {
				t.Error("another two-way test ran before the port was free")
			}
			close(released)
			eventually(t, "the trial's end was not noticed", func() bool {
				return r.ready(refsession.TestTwoWay) == nil
			})
			if !opens(twoWayOf(900)) || !opens(broadcast) {
				t.Error("no test runs after the trial has ended")
			}
		})
	}
}
