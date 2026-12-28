// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"errors"
	"io"
	"math"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

func twoWayRequest() refsession.Request {
	return refsession.Request{
		Test: refsession.TestTwoWay, Duration: time.Minute, RateMbps: 100,
		TwoWay: &refsession.TwoWay{UpMbps: 20, FrameSize: 1518, Seconds: 5},
	}
}

func startFarEnd(t *testing.T, farEnd refsession.FarEnd) *reflector {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serveWith(t, ln, refsession.ServerConfig{Limits: generous(), FarEnd: farEnd})
}

// counting answers with figures that tell which trial and which rates they are of.
func counting(
	_ context.Context,
	_ *refsession.Session,
	trial refsession.Trial,
	listening func(),
) refsession.TrialCounts {
	listening()
	return countsOf(trial)
}

func countsOf(trial refsession.Trial) refsession.TrialCounts {
	return refsession.TrialCounts{
		Sent: uint64(trial.DownMbps), Seconds: float64(trial.Seconds), Received: uint64(trial.UpMbps), Overlapped: true,
	}
}

func TestATwoWayTestGoesThroughItsTrials(t *testing.T) {
	var peer netip.Addr
	r := startFarEnd(t, func(
		ctx context.Context, s *refsession.Session, trial refsession.Trial, listening func(),
	) refsession.TrialCounts {
		peer = s.Peer
		return counting(ctx, s, trial, listening)
	})
	request := twoWayRequest()
	client := open(t, r.code, request)
	request.TwoWay.Seconds = 9 // The session keeps to what was agreed.
	for _, trial := range []refsession.Trial{{1, 20, 100, 5}, {2, 10, 100, 1}, {5, 10, 50, 5}, {math.MaxUint32, 1, 1, 5}} {
		if err := client.StartTrial(t.Context(), trial); err != nil {
			t.Fatal(err)
		}
		got, err := client.TrialCounts(t.Context(), trial.Number)
		want := countsOf(trial)
		want.Number = trial.Number
		if err != nil || got != want {
			t.Errorf("trial %d: %+v, %v, want %+v", trial.Number, got, err, want)
		}
	}
	if peer != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("the far end was given %v to send to, want the session's own peer", peer)
	}
}

func TestTheReflectorEnforcesItsLimitsBothWays(t *testing.T) {
	r := startFarEnd(t, counting)
	for name, tc := range map[string]struct {
		change func(*refsession.Request)
		want   refsession.Reason
		limit  float64
	}{
		"up above the limit":   {func(q *refsession.Request) { q.TwoWay.UpMbps = 1001 }, refsession.ReasonRate, 1000},
		"down above the limit": {func(q *refsession.Request) { q.RateMbps = 1001 }, refsession.ReasonRate, 1000},
		"nothing up":           {func(q *refsession.Request) { q.TwoWay.UpMbps = 0 }, refsession.ReasonRateLow, 0.001},
		"next to nothing up":   {func(q *refsession.Request) { q.TwoWay.UpMbps = 5e-324 }, refsession.ReasonRateLow, 0.001},
		"next to nothing down": {func(q *refsession.Request) { q.RateMbps = 5e-324 }, refsession.ReasonRateLow, 0.001},
		"nothing down":         {func(q *refsession.Request) { q.RateMbps = 0 }, refsession.ReasonRateLow, 0.001},
		"no room for the mark": {func(q *refsession.Request) { q.TwoWay.FrameSize = 69 }, refsession.ReasonRequest, 0},
		"a frame too long":     {func(q *refsession.Request) { q.TwoWay.FrameSize = 9217 }, refsession.ReasonRequest, 0},
		"no time":              {func(q *refsession.Request) { q.TwoWay.Seconds = 0 }, refsession.ReasonRequest, 0},
		"a trial too long":     {func(q *refsession.Request) { q.TwoWay.Seconds = 55 }, refsession.ReasonRequest, 0},
		"a trial for ever":     {func(q *refsession.Request) { q.TwoWay.Seconds = math.MaxInt }, refsession.ReasonRequest, 0},
		"nothing asked":        {func(q *refsession.Request) { q.TwoWay = nil }, refsession.ReasonRequest, 0},
		"with streams":         {func(q *refsession.Request) { q.Streams = 1 }, refsession.ReasonRequest, 0},
		"with a MAC":           {func(q *refsession.Request) { q.MAC = net.HardwareAddr{2, 0, 0, 0, 0, 1} }, refsession.ReasonRequest, 0},
		"in a TCP test": {
			func(q *refsession.Request) { q.Test, q.Streams = refsession.TestTCP, 1 }, refsession.ReasonRequest, 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			request := twoWayRequest()
			tc.change(&request)
			_, err := refsession.Open(t.Context(), r.code, request)
			refusedFor(t, err, tc.want)
			var refused *refsession.RefusedError
			if errors.As(err, &refused) && refused.Limit != tc.limit {
				t.Errorf("limit = %g, want %g", refused.Limit, tc.limit)
			}
		})
	}
	if state, err := ask(t, r.code); err != nil || !state.SendsToo {
		t.Errorf("a check says %+v, %v, want that the reflector sends too", state, err)
	}
}

// The reflector sends on command only if it was built to, and says so before a test.
func TestAReflectorWithoutAFarEndRefusesTheTest(t *testing.T) {
	r := startReflector(t, generous())
	_, err := refsession.Open(t.Context(), r.code, twoWayRequest())
	if !errors.Is(err, refsession.ErrSendsNothing) || r.Current() != nil {
		t.Errorf("Open = %v, want that the reflector has to be updated, and no session", err)
	}
	_, err = refsession.TryForTest(t.Context(), r.code, twoWayRequest()) // One that did not ask first
	refusedFor(t, err, refsession.ReasonRequest)
	if state, checkErr := ask(t, r.code); checkErr != nil || state.SendsToo {
		t.Errorf("a check says %+v, %v, want that the reflector sends nothing", state, checkErr)
	}
}

// A session grants what it asked for and no more. Anything else ends it, and the far end
// sends nothing.
func TestATrialTheSessionDidNotAgreeToEndsIt(t *testing.T) {
	for name, tc := range map[string]struct {
		before, trial refsession.Trial
	}{
		"up too fast":          {trial: refsession.Trial{Number: 1, UpMbps: 20.1, DownMbps: 100, Seconds: 5}},
		"down too fast":        {trial: refsession.Trial{Number: 1, UpMbps: 20, DownMbps: 100.1, Seconds: 5}},
		"nothing up":           {trial: refsession.Trial{Number: 1, DownMbps: 100, Seconds: 5}},
		"less than nothing":    {trial: refsession.Trial{Number: 1, UpMbps: 20, DownMbps: -1, Seconds: 5}},
		"next to nothing up":   {trial: refsession.Trial{Number: 1, UpMbps: 5e-324, DownMbps: 100, Seconds: 5}},
		"next to nothing down": {trial: refsession.Trial{Number: 1, UpMbps: 20, DownMbps: 5e-324, Seconds: 5}},
		"after the last number": {
			refsession.Trial{Number: math.MaxUint32, UpMbps: 1, DownMbps: 1, Seconds: 5}, refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
		},
		"longer than agreed": {trial: refsession.Trial{Number: 1, UpMbps: 20, DownMbps: 100, Seconds: 6}},
		"of no time":         {trial: refsession.Trial{Number: 1, UpMbps: 20, DownMbps: 100}},
		"no number":          {trial: refsession.Trial{UpMbps: 20, DownMbps: 100, Seconds: 5}},
		"a number again":     {refsession.Trial{Number: 3, UpMbps: 1, DownMbps: 1, Seconds: 5}, refsession.Trial{Number: 3, UpMbps: 1, DownMbps: 1, Seconds: 5}},
		"an earlier number":  {refsession.Trial{Number: 3, UpMbps: 1, DownMbps: 1, Seconds: 5}, refsession.Trial{Number: 2, UpMbps: 1, DownMbps: 1, Seconds: 5}},
	} {
		t.Run(name, func(t *testing.T) {
			ran := make(chan refsession.Trial, 2)
			r := startFarEnd(t, func(
				ctx context.Context, s *refsession.Session, trial refsession.Trial, listening func(),
			) refsession.TrialCounts {
				ran <- trial
				return counting(ctx, s, trial, listening)
			})
			client := open(t, r.code, twoWayRequest())
			allowed := 0
			if tc.before.Number != 0 {
				allowed = 1
				if err := client.StartTrial(t.Context(), tc.before); err != nil {
					t.Fatal(err)
				}
				if _, err := client.TrialCounts(t.Context(), tc.before.Number); err != nil {
					t.Fatal(err)
				}
			}
			if err := client.StartTrial(t.Context(), tc.trial); err == nil {
				t.Error("SECURITY: the trial was started")
			}
			r.endedFor(t, refsession.ReasonRequest)
			if len(ran) != allowed {
				t.Errorf("SECURITY: the far end ran %d trials, want %d", len(ran), allowed)
			}
		})
	}
}

func TestATCPSessionStartsNoTrial(t *testing.T) {
	ran := false
	r := startFarEnd(t, func(
		context.Context, *refsession.Session, refsession.Trial, func(),
	) refsession.TrialCounts {
		ran = true
		return refsession.TrialCounts{}
	})
	client := open(t, r.code, tcpRequest())
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err == nil {
		t.Error("SECURITY: a TCP session started a trial")
	}
	r.endedFor(t, refsession.ReasonRequest)
	if ran {
		t.Error("SECURITY: the far end sent in a TCP session")
	}
}

// sending runs until its session is over, and says when it has begun and stopped.
func sending(begun, stopped chan<- struct{}) refsession.FarEnd {
	return func(ctx context.Context, _ *refsession.Session, _ refsession.Trial, listening func()) refsession.TrialCounts {
		listening()
		begun <- struct{}{}
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // A trial does not stop in no time.
		stopped <- struct{}{}
		return refsession.TrialCounts{}
	}
}

func TestASecondTrialCannotBeginInTheFirst(t *testing.T) {
	begun, stopped := make(chan struct{}, 2), make(chan struct{}, 2)
	r := startFarEnd(t, sending(begun, stopped))
	client := open(t, r.code, twoWayRequest())
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err != nil {
		t.Fatal(err)
	}
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 2, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err == nil {
		t.Error("SECURITY: two trials ran at once")
	}
	r.endedFor(t, refsession.ReasonRequest)
	if len(begun) != 1 || len(stopped) != 1 {
		t.Errorf("%d trials began and %d stopped, want one", len(begun), len(stopped))
	}
}

// Whatever ends the session ends the sending, and nothing else starts before that.
func TestTheEndOfTheSessionStopsTheFarEnd(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(*reflector, *refsession.Client)
		want refsession.Reason
	}{
		"goodbye": {func(_ *reflector, c *refsession.Client) { _ = c.Close() }, refsession.ReasonFinished},
		"revoked": {func(r *reflector, _ *refsession.Client) { r.Revoke() }, refsession.ReasonRevoked},
		"stopped": {
			func(r *reflector, _ *refsession.Client) { r.Current().End(refsession.ReasonIdle) }, refsession.ReasonIdle,
		},
	} {
		t.Run(name, func(t *testing.T) {
			begun, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
			r := startFarEnd(t, sending(begun, stopped))
			client := open(t, r.code, twoWayRequest())
			if err := client.StartTrial(
				t.Context(),
				refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
			); err != nil {
				t.Fatal(err)
			}
			tc.end(r, client)
			r.endedFor(t, tc.want)
			if len(stopped) != 1 {
				t.Error("SECURITY: the session was cleared away while the far end still sent")
			}
			if _, err := client.TrialCounts(t.Context(), 1); err == nil {
				t.Error("a trial that was cut short has counts")
			}
		})
	}
}

func TestAReflectorSaysWhyItHasNoCounts(t *testing.T) {
	for _, tc := range []struct {
		failure  refsession.TrialFailure
		listened bool
		says     string
	}{
		{refsession.TrialNoPort, false, "another program on the reflector holds the UDP port of the two-way test"},
		{refsession.TrialNothingArrived, true, "none of the test's frames reached the reflector"},
		{refsession.TrialTwoTags, true, "the test's frames reach the reflector with two VLAN tags"},
		{refsession.TrialFailed, true, "the reflector could not run its half of the trial"},
		{"of a later version", true, "the reflector could not run its half of the trial"},
	} {
		t.Run(string(tc.failure), func(t *testing.T) {
			r := startFarEnd(t, func(
				_ context.Context, _ *refsession.Session, _ refsession.Trial, listening func(),
			) refsession.TrialCounts {
				if tc.listened {
					listening()
				}
				return refsession.TrialCounts{Failure: tc.failure}
			})
			client := open(t, r.code, twoWayRequest())
			err := client.StartTrial(t.Context(), refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5})
			if tc.listened {
				if err != nil {
					t.Fatal(err)
				}
				_, err = client.TrialCounts(t.Context(), 1)
			}
			var failed *refsession.TrialError
			if !errors.As(err, &failed) || failed.Failure != tc.failure || err.Error() != tc.says {
				t.Errorf("got %v, want %q", err, tc.says)
			}
		})
	}
}

// Counts that cannot be of the whole trial would pass for loss, or for none.
func TestCountsOfNoWholeTrialAreNoResult(t *testing.T) {
	for name, counts := range map[string]refsession.TrialCounts{
		"only a number":     {},
		"no time":           {Sent: 100, Received: 100},
		"nothing was due":   {Seconds: 5, Received: 100},
		"cut short":         {Sent: 100, Seconds: 4.9, Received: 100},
		"far too long":      {Sent: 100, Seconds: 6.1, Received: 100},
		"of less than none": {Sent: 100, Seconds: -5, Received: 100},
	} {
		t.Run(name, func(t *testing.T) {
			answers := []refsession.TrialCounts{counts, {NotSent: 1, Seconds: 5.01}}
			r := startFarEnd(t, func(
				_ context.Context, _ *refsession.Session, trial refsession.Trial, listening func(),
			) refsession.TrialCounts {
				listening()
				return answers[trial.Number-1]
			})
			client := open(t, r.code, twoWayRequest())
			if err := client.StartTrial(
				t.Context(),
				refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
			); err != nil {
				t.Fatal(err)
			}
			got, err := client.TrialCounts(t.Context(), 1)
			var failed *refsession.TrialError
			if !errors.As(err, &failed) || got != (refsession.TrialCounts{}) {
				t.Errorf("TrialCounts = %+v, %v, want no counts", got, err)
			}
			// The trial is over all the same, and the session goes on to the next.
			if err = client.StartTrial(
				t.Context(),
				refsession.Trial{Number: 2, UpMbps: 1, DownMbps: 1, Seconds: 5},
			); err != nil {
				t.Fatal(err)
			}
			if _, err = client.TrialCounts(t.Context(), 2); err != nil {
				t.Errorf("a whole trial that sent nothing of what was due: %v", err)
			}
		})
	}
}

// Only the first word that the far end listens is passed on, and none after its trial: the
// test master would take it for the next trial's.
func TestTheFarEndListensOnce(t *testing.T) {
	var late func()
	r := startFarEnd(t, func(
		ctx context.Context, s *refsession.Session, trial refsession.Trial, listening func(),
	) refsession.TrialCounts {
		if trial.Number == 1 {
			late = listening
			return refsession.TrialCounts{Failure: refsession.TrialNoPort}
		}
		late()
		listening()
		return counting(ctx, s, trial, listening)
	})
	client := open(t, r.code, twoWayRequest())
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err == nil {
		t.Fatal("a trial without its port was started")
	}
	for number := uint32(2); number <= 3; number++ {
		if err := client.StartTrial(
			t.Context(),
			refsession.Trial{Number: number, UpMbps: 1, DownMbps: 1, Seconds: 5},
		); err != nil {
			t.Fatalf("trial %d: %v", number, err)
		}
		if _, err := client.TrialCounts(t.Context(), number); err != nil {
			t.Fatalf("trial %d: %v", number, err)
		}
	}
}

// After either, the test master cannot say what the reflector is sending.
func TestAnAnswerThatDoesNotFitEndsTheSession(t *testing.T) {
	t.Run("another trial's", func(t *testing.T) {
		r := startFarEnd(t, counting)
		client := open(t, r.code, twoWayRequest())
		if err := client.StartTrial(
			t.Context(),
			refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
		); err != nil {
			t.Fatal(err)
		}
		if got, err := client.TrialCounts(t.Context(), 2); err == nil {
			t.Errorf("trial 2 got %+v", got)
		}
		<-client.Done()
	})
	t.Run("none in time", func(t *testing.T) {
		begun, stopped := make(chan struct{}, 1), make(chan struct{}, 1)
		r := startFarEnd(t, sending(begun, stopped))
		client := open(t, r.code, twoWayRequest())
		if err := client.StartTrial(
			t.Context(),
			refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
		); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if _, err := client.TrialCounts(ctx, 1); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("TrialCounts = %v, want the deadline", err)
		}
		<-client.Done()
		<-stopped
	})
}

// The reflector must not go on sending for a test master that is gone. A full link can hold up
// the messages of one that is not, while its frames arrive.
func TestATwoWaySessionEndsSoonWithoutASignOfLife(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		frames bool
		lasts  time.Duration
	}{
		"silent":     {false, 3 * time.Second},
		"its frames": {true, 14 * time.Second}, // Longer than another session may be silent.
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := startFarEnd(t, sending(make(chan struct{}, 1), make(chan struct{}, 1)))
			conn := refsession.GreetForTest(t, r.code, twoWayRequest())
			defer func() { _ = conn.Close() }()
			began := time.Now()
			if tc.frames {
				session := r.Current()
				for time.Since(began) < tc.lasts-3*time.Second {
					session.Heard()
					time.Sleep(10 * time.Millisecond)
				}
			}
			r.endedFor(t, refsession.ReasonQuiet)
			if took := time.Since(began); took < tc.lasts-200*time.Millisecond || took > tc.lasts+paused {
				t.Errorf("it ended after %v, want %v", took, tc.lasts)
			}
		})
	}
}

// overheard passes on what is written to it, and sets said each time. While silence is set it holds
// everything back, the end of the connection too, as a path does that carries nothing.
type overheard struct {
	to            io.Writer
	silence, said *atomic.Bool
	over          <-chan struct{}
}

func (o overheard) Write(b []byte) (int, error) {
	o.said.Store(true)
	o.hold()
	return o.to.Write(b)
}

// hold waits until silence is over or the test is.
func (o overheard) hold() {
	for o.silence.Load() {
		select {
		case <-o.over:
			return
		case <-time.After(time.Millisecond):
		}
	}
}

// between is an address that leads to the one given. there overhears what goes there, and back
// what comes from there; the rest of them is set here.
func between(t *testing.T, address string, there, back overheard) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	there.over, back.over = t.Context().Done(), t.Context().Done()
	carry := func(near net.Conn, there, back overheard) { // Each connection has its own two.
		defer func() { _ = near.Close() }()
		far, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
		if dialErr != nil {
			return
		}
		there.to, back.to = far, near
		go func() {
			_, _ = io.Copy(there, near)
			there.hold()
			_ = far.Close()
		}()
		_, _ = io.Copy(back, far)
		back.hold()
	}
	go func() {
		for {
			near, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go carry(near, there, back)
		}
	}()
	return ln.Addr().String()
}

// silenced is an address that leads to the one given until silence is set. From then on nothing
// comes back from there, while everything still arrives.
func silenced(t *testing.T, address string, silence *atomic.Bool) string {
	t.Helper()
	return between(t, address,
		overheard{silence: new(atomic.Bool), said: new(atomic.Bool)},
		overheard{silence: silence, said: new(atomic.Bool)})
}

// The test master must not go on sending to a reflector that it no longer hears either. When it
// stops, a reflector that still hears it stops too.
func TestATestMasterEndsItsTwoWaySessionSoonWithoutASignOfLife(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		frames bool
		lasts  time.Duration
	}{
		"silent":     {false, 3 * time.Second},
		"its frames": {true, 14 * time.Second}, // Longer than another session may be silent.
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := startFarEnd(t, counting)
			var silence atomic.Bool
			code := r.code
			code.Address = silenced(t, code.Address, &silence)
			client := open(t, code, twoWayRequest())
			silence.Store(true)
			began := time.Now()
			for tc.frames && time.Since(began) < tc.lasts-3*time.Second {
				client.Heard(true)
				r.Current().Heard() // The frames of the test master go on too.
				time.Sleep(10 * time.Millisecond)
			}
			select {
			case <-client.Done():
			case <-time.After(3*time.Second + paused):
				t.Fatal("the test master goes on")
			}
			if took := time.Since(began); client.Why() != refsession.ReasonQuiet ||
				took < tc.lasts-200*time.Millisecond || took > tc.lasts+paused {
				t.Errorf("it ended for %q after %v, want %v", client.Why(), took, tc.lasts)
			}
			r.endedFor(t, refsession.ReasonDisconnect)
			if took := time.Since(began); took > tc.lasts+paused {
				t.Errorf("the reflector ended after %v, want it to end with the test master", took)
			}
		})
	}
}

func TestATestMasterKeepsItsTwoWaySessionOpen(t *testing.T) {
	r := startFarEnd(t, counting)
	client := open(t, r.code, twoWayRequest())
	select {
	case <-client.Done():
		t.Fatalf("the session ended for %q", client.Why())
	case <-time.After(3500 * time.Millisecond):
	}
}

// Its frames may not reach the reflector, or seldom, while the reflector's arrive.
func TestATestMasterSaysThatItIsThereWhenItsFramesDoNotArrive(t *testing.T) {
	t.Parallel()
	r := startFarEnd(t, counting)
	client := open(t, r.code, twoWayRequest())
	for began := time.Now(); time.Since(began) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
		client.Heard(false)
	}
	if why := client.Why(); why != "" {
		t.Errorf("the session ended for %q", why)
	}
}

// begun is a session whose first trial has begun, and what silences either end.
func begun(t *testing.T, farEnd refsession.FarEnd) (*reflector, *refsession.Client, *atomic.Bool, *atomic.Bool) {
	t.Helper()
	r := startFarEnd(t, farEnd)
	var masterSilent, reflectorSilent atomic.Bool
	code := r.code
	code.Address = between(t, code.Address,
		overheard{silence: &masterSilent, said: new(atomic.Bool)},
		overheard{silence: &reflectorSilent, said: new(atomic.Bool)})
	client := open(t, code, twoWayRequest())
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err != nil {
		t.Fatal(err)
	}
	return r, client, &masterSilent, &reflectorSilent
}

// paused is how much later than it should a session may end here, because a busy computer lets the
// test wait. It still tells the 3 s of a trial from the 9 s after one.
const paused = 3 * time.Second

func endedQuietAfter(t *testing.T, why refsession.Reason, took, want time.Duration) {
	t.Helper()
	if why != refsession.ReasonQuiet || took < want-200*time.Millisecond || took > want+paused {
		t.Errorf("it ended for %q after %v, want %v", why, took, want)
	}
}

// After its last frames an end may hear nothing until a long queue on the way has emptied. It
// sends nothing then, so it waits longer than during a trial, but not forever.
func TestATestMasterWaitsLongerForTheCounts(t *testing.T) {
	t.Parallel()
	const late = 5 * time.Second
	_, client, _, reflectorSilent := begun(t, func(
		_ context.Context, s *refsession.Session, trial refsession.Trial, listening func(),
	) refsession.TrialCounts {
		listening()
		for began := time.Now(); time.Since(began) < late; time.Sleep(time.Second) {
			s.Heard() // The test master's last frames.
		}
		return countsOf(trial)
	})
	reflectorSilent.Store(true)
	client.Heard(true) // The reflector's last frame.
	time.AfterFunc(late+time.Second, func() { reflectorSilent.Store(false) })
	if _, err := client.TrialCounts(t.Context(), 1); err != nil {
		t.Errorf("no counts: %v; the session ended for %q", err, client.Why())
	}
}

const afterATrial = 9 * time.Second

func TestATestMasterDoesNotWaitForeverForTheCounts(t *testing.T) {
	t.Parallel()
	_, client, _, reflectorSilent := begun(t, func(
		ctx context.Context, _ *refsession.Session, _ refsession.Trial, listening func(),
	) refsession.TrialCounts {
		listening()
		<-ctx.Done()
		return refsession.TrialCounts{}
	})
	reflectorSilent.Store(true)
	client.Heard(true)
	began := time.Now()
	if _, err := client.TrialCounts(t.Context(), 1); err == nil {
		t.Error("there are counts")
	}
	endedQuietAfter(t, client.Why(), time.Since(began), afterATrial)
}

func TestAReflectorWaitsLongerAfterATrial(t *testing.T) {
	t.Parallel()
	r, client, masterSilent, _ := begun(t, counting)
	if _, err := client.TrialCounts(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	masterSilent.Store(true)
	r.Current().Heard()
	began := time.Now()
	time.Sleep(afterATrial / 2)
	r.endedFor(t, refsession.ReasonQuiet)
	endedQuietAfter(t, refsession.ReasonQuiet, time.Since(began), afterATrial)
}

// The reflector waits for a test master that has lost the connection. When it asks again, nobody
// else is using the reflector, and a new try a few seconds later works.
func TestASessionThatItsTestMasterLeftIsStillEnding(t *testing.T) {
	t.Parallel()
	r, client, masterSilent, _ := begun(t, counting)
	if _, err := client.TrialCounts(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	masterSilent.Store(true)
	r.Current().Heard()
	time.Sleep(afterATrial / 3)
	_, err := refsession.TryForTest(t.Context(), r.code, twoWayRequest())
	refusedFor(t, err, refsession.ReasonEnding)
	r.endedFor(t, refsession.ReasonQuiet)
	open(t, r.code, twoWayRequest())
}

func TestNeitherEndWaitsLongerInTheNextTrial(t *testing.T) {
	t.Parallel()
	r, client, masterSilent, reflectorSilent := begun(t, func(
		ctx context.Context, _ *refsession.Session, trial refsession.Trial, listening func(),
	) refsession.TrialCounts {
		listening()
		if trial.Number > 1 {
			<-ctx.Done()
		}
		return countsOf(trial)
	})
	if _, err := client.TrialCounts(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 2, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err != nil {
		t.Fatal(err)
	}
	masterSilent.Store(true)
	reflectorSilent.Store(true)
	client.Heard(true)
	r.Current().Heard()
	began := time.Now()
	r.endedFor(t, refsession.ReasonQuiet)
	endedQuietAfter(t, refsession.ReasonQuiet, time.Since(began), 3*time.Second)
	<-client.Done()
	endedQuietAfter(t, client.Why(), time.Since(began), 3*time.Second)
}

// On a long way the reflector's first frames take a while. Its answer that it listens covers it.
func TestATestMasterSaysNothingBesideTheFirstFramesOfATrial(t *testing.T) {
	t.Parallel()
	r := startFarEnd(t, counting)
	var said atomic.Bool
	code := r.code
	code.Address = between(t, code.Address,
		overheard{silence: new(atomic.Bool), said: &said},
		overheard{silence: new(atomic.Bool), said: new(atomic.Bool)})
	client := open(t, code, twoWayRequest())
	time.Sleep(400 * time.Millisecond) // The next message is due 0.35 s after the trial's start.
	if err := client.StartTrial(
		t.Context(),
		refsession.Trial{Number: 1, UpMbps: 1, DownMbps: 1, Seconds: 5},
	); err != nil {
		t.Fatal(err)
	}
	said.Store(false)
	time.Sleep(600 * time.Millisecond)
	if said.Load() {
		t.Error("the test master sent a message beside the first frames")
	}
}

// A message beside a trial's frames may be lost again and again, and would hold up those after
// the trial.
func TestATestMasterSaysNothingWhileItHearsTheReflector(t *testing.T) {
	t.Parallel()
	r := startFarEnd(t, counting)
	var said atomic.Bool
	code := r.code
	code.Address = between(t, code.Address,
		overheard{silence: new(atomic.Bool), said: &said},
		overheard{silence: new(atomic.Bool), said: new(atomic.Bool)})
	client := open(t, code, twoWayRequest())
	hears := func(frames bool, lasts time.Duration) bool {
		time.Sleep(100 * time.Millisecond) // What was said before is through.
		said.Store(false)
		for began := time.Now(); time.Since(began) < lasts; time.Sleep(10 * time.Millisecond) {
			if frames {
				client.Heard(true)
				r.Current().Heard()
			}
		}
		return said.Load()
	}
	if hears(true, 4*time.Second) {
		t.Error("the test master sent a message beside the frames")
	}
	if !hears(false, 1500*time.Millisecond) {
		t.Error("the test master said nothing once the frames had ended")
	}
	if why := client.Why(); why != "" {
		t.Errorf("the session ended for %q", why)
	}
}
