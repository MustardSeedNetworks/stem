// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

const wrongSecrets = 50

// journal is what an operator could find out afterwards.
type journal struct {
	mu     sync.Mutex
	events []string
	ended  chan refsession.Reason
	// windDown is how long the end of a session takes.
	windDown time.Duration
	// hung is the steps that took too long.
	hung chan string
}

func (j *journal) add(event string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.events = append(j.events, event)
}

func (j *journal) SessionStarted(*refsession.Session) { j.add("started") }

func (j *journal) SessionEnded(s *refsession.Session, why refsession.Reason) {
	j.mu.Lock()
	windDown := j.windDown
	j.mu.Unlock()
	if windDown > 0 {
		s.Ending("winding down")
	}
	time.Sleep(windDown)
	j.add("ended " + string(why))
	j.ended <- why
}

func (j *journal) StillEnding(_ *refsession.Session, step string) { j.hung <- step }

// all is what has happened so far.
func (j *journal) all() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.events)
}

// begun is all, once there is something: the reflector answers before it reports.
func (j *journal) begun() []string {
	const patience, look = 5 * time.Second, 5 * time.Millisecond
	for waited := time.Duration(0); len(j.all()) == 0 && waited < patience; waited += look {
		time.Sleep(look)
	}
	return j.all()
}

func (j *journal) Forbidden(netip.Addr) { j.add("forbidden") }

// warnAfter is less than the ten seconds of the product.
const warnAfter = 500 * time.Millisecond

type reflector struct {
	*refsession.Server

	code    pairing.Code
	store   *pairing.Store
	journal *journal
}

func newStore(t *testing.T) *pairing.Store {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return pairing.NewStore(dir, trust)
}

func startReflector(t *testing.T, limits refsession.Limits) *reflector {
	t.Helper()
	return serve(t, limits, nil)
}

func startPrepared(t *testing.T, prepare refsession.Prepare) *reflector {
	t.Helper()
	return serve(t, generous(), prepare)
}

func serve(t *testing.T, limits refsession.Limits, prepare refsession.Prepare) *reflector {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serveOn(t, ln, limits, prepare)
}

func serveOn(
	t *testing.T, ln net.Listener, limits refsession.Limits, prepare refsession.Prepare,
) *reflector {
	t.Helper()
	return serveWith(t, ln, refsession.ServerConfig{Limits: limits, Prepare: prepare})
}

// serveWith serves config, with the rest of it filled in.
func serveWith(t *testing.T, ln net.Listener, config refsession.ServerConfig) *reflector {
	t.Helper()
	store := newStore(t)
	paired, code, err := store.Create(ln.Addr().String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	j := &journal{ended: make(chan refsession.Reason, 8), hung: make(chan string, 8)}
	// The stream handler sends back what it gets, and counts it.
	config.Stream = func(_ context.Context, s *refsession.Session, stream net.Conn) {
		n, _ := io.Copy(stream, stream)
		s.Received.Add(uint64(n))
	}
	config.Observer = j
	config.State = func() refsession.State {
		return refsession.State{
			Running: true, LinkMbps: 2500, Profile: "custom", Filter: "y1564", Port: 4000, OUI: "00:11:22",
		}
	}
	server := refsession.NewServer(paired, config)
	server.WarnAfterForTest(warnAfter)
	served := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { served <- server.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if serveErr := <-served; serveErr != nil {
			t.Errorf("Serve: %v", serveErr)
		}
	})
	return &reflector{Server: server, code: code, store: store, journal: j}
}

// wrongCode is the reflector's code with another secret.
func (r *reflector) wrongCode() pairing.Code {
	wrong := r.code
	wrong.Secret = pairing.SecretFrom(bytes.Repeat([]byte{1}, 32))
	return wrong
}

func generous() refsession.Limits {
	return refsession.Limits{RateMbps: 1000, Duration: time.Hour, Streams: 4}
}

func tcpRequest() refsession.Request {
	return refsession.Request{Test: refsession.TestTCP, Duration: time.Minute, RateMbps: 100, Streams: 2}
}

func open(t *testing.T, code pairing.Code, request refsession.Request) *refsession.Client {
	t.Helper()
	client, err := refsession.Open(t.Context(), code, request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func (r *reflector) endedFor(t *testing.T, want refsession.Reason) {
	t.Helper()
	select {
	case got := <-r.journal.ended:
		if got != want {
			t.Errorf("the reflector ended the session for %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the reflector did not end the session")
	}
}

func refusedFor(t *testing.T, err error, want refsession.Reason) {
	t.Helper()
	var refused *refsession.RefusedError
	if !errors.As(err, &refused) || refused.Reason != want {
		t.Errorf("Open = %v, want a refusal for %q", err, want)
	}
}

func TestAPairedTestMasterGetsItsStreams(t *testing.T) {
	r := startReflector(t, generous())
	client := open(t, r.code, tcpRequest())
	for range 2 {
		stream, err := client.OpenStream(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = stream.Write([]byte("test data")); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len("test data"))
		if _, err = io.ReadFull(stream, got); err != nil || !bytes.Equal(got, []byte("test data")) {
			t.Fatalf("the stream returned %q: %v", got, err)
		}
	}
	if session := r.Current(); session == nil || session.Key != client.Key() {
		t.Error("the reflector and the test master disagree about the session")
	}
	_ = client.Close()
	r.endedFor(t, refsession.ReasonFinished)
	if want := []string{"started", "ended finished"}; !slices.Equal(r.journal.all(), want) {
		t.Errorf("journal = %v, want %v", r.journal.all(), want)
	}
}

// A device that answers at the reflector's address, or the reflector after its
// code was replaced, never sees the secret.
func TestAnotherReflectorIsNotGivenTheSecret(t *testing.T) {
	other := startReflector(t, generous())
	// Its own secret, so that a session would start if it were given.
	code := other.code
	code.Fingerprint = startReflector(t, generous()).code.Fingerprint
	if _, err := refsession.Open(t.Context(), code, tcpRequest()); !errors.Is(err, refsession.ErrOtherReflector) {
		t.Errorf("Open = %v, want ErrOtherReflector", err)
	}
	if got, want := other.journal.begun(), []string{"forbidden"}; !slices.Equal(got, want) {
		t.Errorf("the other reflector's journal = %v, want %v", got, want)
	}
}

// Nobody can lock the port: the right secret works after any number of wrong ones.
func TestWrongSecretsDoNotLockTheSessionPort(t *testing.T) {
	r := startReflector(t, generous())
	for range wrongSecrets {
		_, err := refsession.Open(t.Context(), r.wrongCode(), tcpRequest())
		refusedFor(t, err, refsession.ReasonCredentials)
	}
	open(t, r.code, tcpRequest())
	if want := []string{"forbidden", "started"}; !slices.Equal(r.journal.all(), want) {
		t.Errorf("journal = %v, want %v: one line for one address", r.journal.all(), want)
	}
}

func TestTheReflectorEnforcesItsLimits(t *testing.T) {
	r := startReflector(t, generous())
	from := func(mac ...byte) func(*refsession.Request) {
		return func(q *refsession.Request) { q.Test, q.Streams, q.MAC = refsession.TestBroadcast, 0, mac }
	}
	for name, tc := range map[string]struct {
		change func(*refsession.Request)
		want   refsession.Reason
		limit  float64
	}{
		"rate":              {func(q *refsession.Request) { q.RateMbps = 1001 }, refsession.ReasonRate, 1000},
		"duration":          {func(q *refsession.Request) { q.Duration = 2 * time.Hour }, refsession.ReasonDuration, 3600},
		"streams":           {func(q *refsession.Request) { q.Streams = 5 }, refsession.ReasonStreams, 4},
		"no rate":           {func(q *refsession.Request) { q.RateMbps = 0 }, refsession.ReasonRateLow, 0.001},
		"a rate too small":  {func(q *refsession.Request) { q.RateMbps = 0.000999 }, refsession.ReasonRateLow, 0.001},
		"no duration":       {func(q *refsession.Request) { q.Duration = 0 }, refsession.ReasonRequest, 0},
		"negative streams":  {func(q *refsession.Request) { q.Streams = -1 }, refsession.ReasonRequest, 0},
		"unknown test":      {func(q *refsession.Request) { q.Test = "other" }, refsession.ReasonRequest, 0},
		"broadcast, no MAC": {from(), refsession.ReasonRequest, 0},
		// An answer to one of these would go to every host, or to none.
		"broadcast, from everybody": {from(0xff, 0xff, 0xff, 0xff, 0xff, 0xff), refsession.ReasonRequest, 0},
		"broadcast, from a group":   {from(1, 0, 0x5e, 0, 0, 1), refsession.ReasonRequest, 0},
		"broadcast, from nobody":    {from(0, 0, 0, 0, 0, 0), refsession.ReasonRequest, 0},
		"broadcast, a long MAC":     {from(2, 0, 0, 0, 0, 1, 2, 3), refsession.ReasonRequest, 0},
	} {
		t.Run(name, func(t *testing.T) {
			request := tcpRequest()
			tc.change(&request)
			_, err := refsession.Open(t.Context(), r.code, request)
			refusedFor(t, err, tc.want)
			var refused *refsession.RefusedError
			if errors.As(err, &refused) && refused.Limit != tc.limit {
				t.Errorf("limit = %g, want %g", refused.Limit, tc.limit)
			}
		})
	}
	if r.Current() != nil {
		t.Error("a refused request left a session behind")
	}
}

// Two tests of one plan follow each other at once. The second does not find the
// reflector busy with the first.
func TestTheNextSessionCanStartWhenOneIsClosed(t *testing.T) {
	r := startReflector(t, generous())
	r.journal.mu.Lock()
	r.journal.windDown = 200 * time.Millisecond
	r.journal.mu.Unlock()
	for range 3 {
		c := open(t, r.code, tcpRequest())
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if c.Why() != refsession.ReasonFinished || r.Current() != nil {
			t.Errorf("closed: %s, the reflector still has %v", c.Why(), r.Current())
		}
	}
}

// A test master that says goodbye and then keeps its side open, a test stream
// included, does not keep the reflector.
func TestAGoodbyeFreesTheReflectorWhateverTheTestMasterDoes(t *testing.T) {
	r := startReflector(t, generous())
	c := open(t, r.code, tcpRequest())
	stream, err := c.OpenStream(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	if err = c.SayGoodbyeForTest(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Done():
	case <-time.After(refsession.LetGoWithinForTest / 2):
		t.Fatal("the reflector did not close the connection")
	}
	if r.Current() != nil {
		t.Error("the reflector still has the session")
	}
	_ = stream.SetReadDeadline(time.Now().Add(time.Second))
	if _, err = stream.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the test stream: %v, want it closed", err)
	}
}

// The connection does not wait for a session that is slow to wind down. The
// reflector does: until then the next session could meet what is left of this one.
func TestASlowEndDoesNotKeepTheConnection(t *testing.T) {
	r := startReflector(t, generous())
	const windDown = refsession.LetGoWithinForTest + time.Second
	r.journal.mu.Lock()
	r.journal.windDown = windDown
	r.journal.mu.Unlock()
	c := open(t, r.code, tcpRequest())
	began := time.Now()
	if err := c.SayGoodbyeForTest(); err != nil {
		t.Fatal(err)
	}
	<-c.Done()
	if took := time.Since(began); took >= windDown || r.Current() == nil {
		t.Errorf("closed after %v, session %v; want it closed while the end is in progress", took, r.Current())
	}
	_, err := refsession.TryForTest(t.Context(), r.code, tcpRequest())
	refusedFor(t, err, refsession.ReasonEnding)
	if step := <-r.journal.hung; step != "winding down" {
		t.Errorf("the warning names %q, want the step it hangs in", step)
	}
	<-r.journal.ended
	if len(r.journal.hung) != 0 {
		t.Error("warned more than once")
	}
}

func TestOneTestMasterAtATime(t *testing.T) {
	r := startReflector(t, generous())
	first := open(t, r.code, tcpRequest())
	_, err := refsession.Open(t.Context(), r.code, tcpRequest())
	refusedFor(t, err, refsession.ReasonBusy)
	_ = first.Close()
	r.endedFor(t, refsession.ReasonFinished)
	open(t, r.code, tcpRequest())
}

func TestRevokingThePairingEndsTheSessionAndItsStreams(t *testing.T) {
	r := startReflector(t, generous())
	client := open(t, r.code, tcpRequest())
	stream, err := client.OpenStream(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stream.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadFull(stream, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	r.Revoke()
	r.endedFor(t, refsession.ReasonRevoked)
	<-client.Done()
	if client.Why() != refsession.ReasonRevoked {
		t.Errorf("the test master was told %q", client.Why())
	}
	_ = stream.SetReadDeadline(time.Now().Add(5 * time.Second))
	var timeout net.Error
	if _, err = stream.Read(make([]byte, 1)); err == nil || (errors.As(err, &timeout) && timeout.Timeout()) {
		t.Errorf("the stream outlived the session: %v", err)
	}
	_, err = refsession.Open(t.Context(), r.code, tcpRequest())
	refusedFor(t, err, refsession.ReasonRevoked)
}

func TestASessionEndsWhenItsTimeIsOver(t *testing.T) {
	r := startReflector(t, generous())
	request := tcpRequest()
	request.Duration = 300 * time.Millisecond
	client := open(t, r.code, request)
	r.endedFor(t, refsession.ReasonExpired)
	<-client.Done()
	if client.Why() != refsession.ReasonExpired {
		t.Errorf("the test master was told %q", client.Why())
	}
}

func TestASessionHasNoMoreStreamsThanItAskedFor(t *testing.T) {
	r := startReflector(t, generous())
	client := open(t, r.code, tcpRequest())
	for range 2 {
		stream, err := client.OpenStream(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = stream.Close()
	}
	if _, err := client.OpenStream(t.Context(), nil); err == nil {
		t.Error("a third stream was opened in a session for two")
	}
}

// A reflector that is not running answers no frame, so it says so rather than
// let a test measure 100 % loss.
func TestAReflectorThatIsNotReadyRefusesTheSession(t *testing.T) {
	ready := false
	r := startPrepared(t, func(*refsession.Session) *refsession.RefusedError {
		if ready {
			return nil
		}
		return &refsession.RefusedError{Reason: refsession.ReasonIdle}
	})
	_, err := refsession.Open(t.Context(), r.code, tcpRequest())
	refusedFor(t, err, refsession.ReasonIdle)
	if len(r.journal.all()) != 0 || r.Current() != nil {
		t.Errorf("a refused session left %v and %v", r.journal.all(), r.Current())
	}
	ready = true
	open(t, r.code, tcpRequest())
}
