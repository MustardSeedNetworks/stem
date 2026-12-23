// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

// broadcastReflector answers broadcast frames only in the session it was given.
type broadcastReflector struct {
	mu      sync.Mutex
	stopped bool
	key     refsession.FrameKey
	lasts   time.Duration
	bytes   uint64
	// stuck is a reflector that cannot be told to stop answering.
	stuck bool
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

func (f *broadcastReflector) AnswerBroadcasts(key [16]byte, _ net.HardwareAddr, lasts time.Duration) error {
	f.set(func() { f.key, f.lasts = key, lasts })
	return nil
}

func (f *broadcastReflector) StopBroadcasts() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stuck {
		return errors.New("the program did not take it")
	}
	f.key = refsession.FrameKey{}
	return nil
}

func (f *broadcastReflector) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *broadcastReflector) answering() refsession.FrameKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.key
}

// pairedWith serves paired sessions with f and returns the test master's code.
func pairedWith(t *testing.T, f *broadcastReflector) pairing.Code {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sessions := &pairedSessions{
		reflector: func() broadcaster { return f },
		halt:      func() { f.set(func() { f.stopped = true }) },
		every:     time.Millisecond,
	}
	store := pairing.NewStore(t.TempDir(), securedir.Options{})
	host := refsession.NewHost(refsession.HostConfig{
		Limits:   refsession.Limits{RateMbps: maxSessionMbps, Duration: time.Hour, Streams: tcptest.StreamsNeeded(1)},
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
	if got := f.answering(); got != client.Key() || got == (refsession.FrameKey{}) {
		t.Error("the reflector does not answer the frames of this session")
	}
	if f.lasts <= 0 || f.lasts > time.Minute {
		t.Errorf("the answers last %v, want the session's minute at most", f.lasts)
	}
	_ = client.Close()
	eventually(t, "still answering after the session", func() bool { return f.answering() == (refsession.FrameKey{}) })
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
			eventually(t, "still answering", func() bool { return f.answering() == (refsession.FrameKey{}) })
		})
	}
}

func TestAStoppedReflectorServesNoSession(t *testing.T) {
	_, err := openBroadcast(t, pairedWith(t, &broadcastReflector{stopped: true}))
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("err = %v, want it to say the reflector is not running", err)
	}
}

// A reflector that cannot be told to stop answering is stopped, so that no session's
// frames are answered after it.
func TestAReflectorThatCannotStopAnsweringIsStopped(t *testing.T) {
	f := &broadcastReflector{stuck: true}
	client, err := openBroadcast(t, pairedWith(t, f))
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	eventually(t, "still running, and answering", func() bool { return !f.IsRunning() })
}

// An operator can type one address and be paired with a reflector at another. The
// result is recorded under the address typed, so only the reflector there counts.
func TestABroadcastSessionOpensAtTheRunsPeer(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	wired := slices.IndexFunc(interfaces, func(i net.Interface) bool { return len(i.HardwareAddr) == 6 })
	if wired < 0 {
		t.Skip("no interface has a MAC address to send from")
	}
	paired, other := &broadcastReflector{}, &broadcastReflector{}
	code, otherCode := pairedWith(t, paired), pairedWith(t, other)
	port := func(c pairing.Code) string {
		_, p, splitErr := net.SplitHostPort(c.Address)
		if splitErr != nil {
			t.Fatal(splitErr)
		}
		return p
	}
	run := func(t *testing.T, address string) (*countingExecutor, error) {
		t.Helper()
		s := &Server{pairings: pairing.NewStore(t.TempDir(), securedir.Options{})}
		s.reflectorSession = s.openPairedSession
		saved := code
		saved.Address = address
		if saveErr := s.pairings.SaveReflector(saved); saveErr != nil {
			t.Fatal(saveErr)
		}
		exec := &countingExecutor{}
		_, runErr := s.executeOne(exec, certify.TestRFC2889Broadcast, &modtypes.TestConfig{
			Interface: interfaces[wired].Name, Peer: "127.0.0.1", Params: map[string]any{"frame_size": uint32(64)},
		})
		return exec, runErr
	}

	// The code was made for an address that is not this run's peer.
	if exec, runErr := run(t, net.JoinHostPort("192.0.2.77", port(code))); runErr != nil || exec.ran != 1 {
		t.Errorf("the paired reflector is at the peer: ran %d times, %v", exec.ran, runErr)
	}
	exec, runErr := run(t, net.JoinHostPort("192.0.2.77", port(otherCode)))
	if exec.ran != 0 {
		t.Error("another reflector is at the peer, and the test ran")
	}
	if text := stepFailureText(runErr); !strings.Contains(text, "127.0.0.1 is not the one you paired with") {
		t.Errorf("another reflector is at the peer: %q", text)
	}
	if other.answering() != (refsession.FrameKey{}) {
		t.Error("the other reflector was given a session")
	}
}

// countingExecutor counts the tests that were started.
type countingExecutor struct{ ran int }

func (e *countingExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	e.ran++
	return &modtypes.Result{}, nil
}
func (*countingExecutor) Close() {}

// endedSession is over before the test it was opened for.
type endedSession struct {
	grantedSession

	closed bool
}

func (*endedSession) Key() refsession.FrameKey { return refsession.FrameKey{7} }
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
	s := &Server{reflectorSession: func(string, *modtypes.TestConfig) (pairedSession, error) { return session, nil }}
	exec := &recordingExecutor{cancelled: make(chan struct{})}
	result, err := s.executeOne(exec, certify.TestRFC2889Broadcast, &modtypes.TestConfig{Params: map[string]any{}})
	if result != nil || err == nil || !strings.Contains(stepFailureText(err), "code replaced") {
		t.Errorf("result %v, err %v; want no result and the reason", result, err)
	}
	if exec.session != (refsession.FrameKey{7}) || !session.closed {
		t.Errorf("ran in session %v, closed %t; want 7 and closed", exec.session, session.closed)
	}
}

// The connections cross the path under test: they go to the run's peer, whatever
// address the pairing code names, and only the paired reflector will do there.
func TestATCPSessionOpensAtTheRunsPeer(t *testing.T) {
	loopback := loopbackInterface(t)
	paired, other := pairedWith(t, &broadcastReflector{}), pairedWith(t, &broadcastReflector{})
	open := func(at pairing.Code) error {
		s := &Server{pairings: pairing.NewStore(t.TempDir(), securedir.Options{})}
		_, port, err := net.SplitHostPort(at.Address)
		if err != nil {
			t.Fatal(err)
		}
		saved := paired
		saved.Address = net.JoinHostPort("192.0.2.77", port)
		if err = s.pairings.SaveReflector(saved); err != nil {
			t.Fatal(err)
		}
		session, err := s.openPairedSession(certify.TestTCPThroughput, &modtypes.TestConfig{
			Interface: loopback, Peer: "127.0.0.1", Params: map[string]any{"bottleneck_mbps": 100.0},
		})
		if err != nil {
			return err
		}
		return session.Close()
	}
	if err := open(paired); err != nil {
		t.Errorf("the paired reflector is at the peer: %v", err)
	}
	if text := stepFailureText(open(other)); !strings.Contains(text, "127.0.0.1 is not the one you paired with") {
		t.Errorf("another reflector is at the peer: %q", text)
	}
}

// Nothing answers at a mistyped address either.
func TestAnUnreachableReflectorMayBeAWrongPeer(t *testing.T) {
	failure := classifyRunFailure(sessionRefused(context.DeadlineExceeded, "192.0.2.10:3842"))
	if !strings.Contains(failure.Hint, "Check that the peer is the paired reflector's address") {
		t.Errorf("hint %q", failure.Hint)
	}
}

func loopbackInterface(t *testing.T) string {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range interfaces {
		if i.Flags&net.FlagLoopback != 0 {
			return i.Name
		}
	}
	t.Skip("no loopback interface")
	return ""
}

func TestAFailedSessionSaysWhatToDo(t *testing.T) {
	refused := func(why refsession.Reason) error {
		return sessionRefused(&refsession.RefusedError{Reason: why, Limit: 3600}, "192.0.2.10:3842")
	}
	for want, err := range map[string]error{
		"could not be reached":       sessionRefused(context.DeadlineExceeded, "192.0.2.10:3842"),
		"is not the one you paired":  sessionRefused(refsession.ErrOtherReflector, "192.0.2.10:3842"),
		"does not accept":            refused(refsession.ReasonCredentials),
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
