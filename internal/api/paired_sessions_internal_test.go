// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// broadcastReflector answers broadcast frames only in the session it was given.
type broadcastReflector struct {
	mu      sync.Mutex
	stopped bool
	session uint32
	bytes   uint64
}

func (f *broadcastReflector) IsRunning() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.stopped
}

func (f *broadcastReflector) GetStats() reflectorDP.Stats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return reflectorDP.Stats{BroadcastBytes: f.bytes}
}

func (f *broadcastReflector) AnswerBroadcasts(session uint32, _ net.HardwareAddr) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.session = session
	return nil
}

func (f *broadcastReflector) StopBroadcasts() error { return f.AnswerBroadcasts(0, nil) }

func (f *broadcastReflector) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *broadcastReflector) answering() uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.session
}

// pairedWith serves paired sessions with f and returns the test master's code.
func pairedWith(t *testing.T, f *broadcastReflector) pairing.Code {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	guard, err := lockout.New(lockout.Config{
		MaxFailures:           5,
		LockDuration:          time.Minute,
		MaxVerifiesPerClient:  1,
		MaxConcurrentVerifies: 1,
		VerifyWait:            time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessions := &pairedSessions{reflector: func() broadcaster { return f }, every: time.Millisecond}
	store := pairing.NewStore(t.TempDir(), securedir.Options{})
	host := refsession.NewHost(refsession.HostConfig{
		Guard:    guard,
		Limits:   refsession.Limits{RateMbps: 1000, Duration: time.Hour, Streams: 1},
		Observer: sessions,
		Prepare:  sessions.prepare,
		Stream:   func(context.Context, *refsession.Session, net.Conn) {},
		Store:    store,
		Listen:   func(context.Context) (net.Listener, error) { return ln, nil },
		Failed:   func(err error) { t.Errorf("the session port stopped: %v", err) },
	})
	t.Cleanup(host.Close)
	code, err := host.Pair(t.Context(), ln.Addr().String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func openBroadcast(t *testing.T, code pairing.Code) (*refsession.Client, error) {
	t.Helper()
	return refsession.Open(t.Context(), code, refsession.Request{
		Test: refsession.TestBroadcast, Duration: time.Minute, RateMbps: 8, MAC: net.HardwareAddr{2, 0, 0, 0, 0, 1},
	})
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 2000 {
		if ok() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal(what)
}

func TestBroadcastsAreAnsweredOnlyWhileTheSessionLasts(t *testing.T) {
	f := &broadcastReflector{}
	client, err := openBroadcast(t, pairedWith(t, f))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.answering(); got != client.ID() {
		t.Errorf("answering session %d, want %d", got, client.ID())
	}
	_ = client.Close()
	eventually(t, "still answering after the session", func() bool { return f.answering() == 0 })
}

func TestASessionEndsWhen(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*broadcastReflector)
		want   refsession.Reason
	}{
		// 8 Mb/s is 1 MB a second, and a second's worth is allowed at once.
		"it is sent more than it agreed": {func(f *broadcastReflector) { f.bytes += 3_000_000 }, refsession.ReasonExceeded},
		"the reflector stops":            {func(f *broadcastReflector) { f.stopped = true }, refsession.ReasonIdle},
	} {
		t.Run(name, func(t *testing.T) {
			f := &broadcastReflector{bytes: 9_000_000}
			client, err := openBroadcast(t, pairedWith(t, f))
			if err != nil {
				t.Fatal(err)
			}
			f.set(func() { f.bytes += 500_000 })
			select {
			case <-client.Done():
				t.Fatalf("ended within its rate: %s", client.Why())
			case <-time.After(50 * time.Millisecond):
			}
			f.set(func() { tc.change(f) })
			<-client.Done()
			if client.Why() != tc.want {
				t.Errorf("ended for %q, want %q", client.Why(), tc.want)
			}
			eventually(t, "still answering", func() bool { return f.answering() == 0 })
		})
	}
}

func TestAStoppedReflectorServesNoSession(t *testing.T) {
	_, err := openBroadcast(t, pairedWith(t, &broadcastReflector{stopped: true}))
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("err = %v, want it to say the reflector is not running", err)
	}
}

// endedSession is over before the test it was opened for.
type endedSession struct{ closed bool }

func (*endedSession) ID() uint32 { return 7 }
func (*endedSession) Done() <-chan struct{} {
	over := make(chan struct{})
	close(over)
	return over
}
func (*endedSession) Why() refsession.Reason { return refsession.ReasonRevoked }
func (s *endedSession) Close() error         { s.closed = true; return nil }

// recordingExecutor runs until it is cancelled.
type recordingExecutor struct {
	session   any
	cancelled chan struct{}
}

func (e *recordingExecutor) Execute(_ string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	e.session = cfg.Params[certify.ParamPairedSession]
	<-e.cancelled
	return &modtypes.Result{}, nil
}
func (e *recordingExecutor) Cancel() { close(e.cancelled) }
func (*recordingExecutor) Close()    {}

// Frames sent after the session has ended are not answered, which would read as
// the switch losing them.
func TestATestWhoseSessionEndedHasNoResult(t *testing.T) {
	session := &endedSession{}
	s := &Server{broadcastSession: func(*modtypes.TestConfig) (pairedSession, error) { return session, nil }}
	exec := &recordingExecutor{cancelled: make(chan struct{})}
	result, err := s.executeOne(exec, certify.TestRFC2889Broadcast, &modtypes.TestConfig{Params: map[string]any{}})
	if result != nil || err == nil || !strings.Contains(stepFailureText(err), "code replaced") {
		t.Errorf("result %v, err %v; want no result and the reason", result, err)
	}
	if exec.session != uint32(7) || !session.closed {
		t.Errorf("ran in session %v, closed %t; want 7 and closed", exec.session, session.closed)
	}
}

func TestAFailedSessionSaysWhatToDo(t *testing.T) {
	refused := func(why refsession.Reason) error {
		return sessionRefused(&refsession.RefusedError{Reason: why, Limit: 3600}, "192.0.2.10:3842")
	}
	for want, err := range map[string]error{
		"could not be reached":       sessionRefused(context.DeadlineExceeded, "192.0.2.10:3842"),
		"is not the one you paired":  sessionRefused(refsession.ErrOtherReflector, "192.0.2.10:3842"),
		"does not accept":            refused(refsession.ReasonCredentials),
		"too many wrong":             refused(refsession.ReasonLocked),
		"another test master":        refused(refsession.ReasonBusy),
		"is not running":             refused(refsession.ReasonIdle),
		"allows 3600 Mbps":           refused(refsession.ReasonRate),
		"longer than the 60 minutes": refused(refsession.ReasonDuration),
		"refused the test":           refused(refsession.ReasonRequest),
		"code replaced":              sessionEnded(refsession.ReasonRevoked),
		"was stopped":                sessionEnded(refsession.ReasonIdle),
		"the time agreed":            sessionEnded(refsession.ReasonExpired),
		"was lost":                   sessionEnded(refsession.ReasonDisconnect),
	} {
		failure := classifyRunFailure(fmt.Errorf("step: %w", err))
		if !strings.Contains(failure.Message, want) || failure.Hint == "" || stepFailureText(err) != failure.Message {
			t.Errorf("%v: %+v, want a message with %q and a hint", err, failure, want)
		}
	}
}
