// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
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
	return pairedOver(t, f, 1000)
}

// pairedOver is pairedWith on a link of linkMbps, or 0 for an unknown one.
func pairedOver(t *testing.T, f *broadcastReflector, linkMbps float64) pairing.Code {
	t.Helper()
	return pairedStreams(t, f, linkMbps, func(context.Context, *refsession.Session, net.Conn) {})
}

// pairedStreams is pairedOver with a reflector that serves streams with stream.
func pairedStreams(t *testing.T, f *broadcastReflector, linkMbps float64, stream refsession.Handler) pairing.Code {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sessions := &pairedSessions{
		reflector: func() broadcaster { return f },
		linkMbps:  func(*refsession.Session) float64 { return linkMbps },
		halt:      func() { f.set(func() { f.stopped = true }) },
		every:     time.Millisecond,
	}
	store := pairing.NewStore(t.TempDir(), securedir.Options{})
	host := refsession.NewHost(refsession.HostConfig{
		Limits:   refsession.Limits{RateMbps: maxSessionMbps, Duration: time.Hour, Streams: tcptest.StreamsNeeded(1)},
		Observer: sessions,
		State:    func() refsession.State { return refsession.State{Running: true, LinkMbps: linkMbps} },
		Prepare:  sessions.prepare,
		Stream:   stream,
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

// The rate is for whoever sends to keep, and the session's end does not rest on it.
func TestAReflectorThatSendsTooMuchEndsTheSession(t *testing.T) {
	const atRate = 1000 // bytes a millisecond, at 8 Mbps
	for name, tc := range map[string]struct {
		everyMs uint64
		want    refsession.Reason
	}{
		"ten times the rate": {10 * atRate, refsession.ReasonExceeded},
		"half the rate":      {atRate / 2, ""},
	} {
		t.Run(name, func(t *testing.T) {
			code := pairedStreams(t, &broadcastReflector{stopped: true}, 1000,
				func(ctx context.Context, s *refsession.Session, _ net.Conn) {
					began, sent := time.Now(), uint64(0)
					for ctx.Err() == nil {
						due := uint64(time.Since(began).Milliseconds()) * tc.everyMs
						s.Sent.Add(due - sent)
						sent = due
						time.Sleep(time.Millisecond)
					}
				})
			client, err := refsession.Open(t.Context(), code, refsession.Request{
				Test: refsession.TestTCP, Duration: time.Minute, RateMbps: 8, Streams: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			stream, err := client.OpenStream(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stream.Close() }()
			select {
			case <-client.Done():
			case <-time.After(1500 * time.Millisecond):
			}
			if client.Why() != tc.want {
				t.Errorf("the session ended for %q, want %q", client.Why(), tc.want)
			}
		})
	}
}

// A reflector that paces itself has no reason to catch up after a pause. The answers to
// broadcast frames come when the frames do, and the path can hold those up.
func TestWhatAPauseSavesUp(t *testing.T) {
	const second = 1_000_000 // bytes, at 8 Mbps
	began := time.Now()
	for name, tc := range map[string]struct {
		looks          []uint64 // the bytes sent by the end of each second
		tcp, broadcast int      // the look that finds too many, or -1
	}{
		"at the rate":             {[]uint64{second, 2 * second, 3 * second, 4 * second}, -1, -1},
		"a second's worth more":   {[]uint64{2 * second, 3 * second, 4 * second}, -1, -1},
		"more than that":          {[]uint64{2*second + 1}, 0, 0},
		"a little more each time": {[]uint64{1_400_000, 2_800_000, 4_200_000}, 2, 2},
		"two seconds' at once":    {[]uint64{0, 0, 0, 2 * second}, -1, -1},
		"three seconds' at once":  {[]uint64{0, 0, 0, 3 * second}, 3, -1},
		"more than the session's": {[]uint64{0, 0, 0, 5*second + 1}, 3, 3},
	} {
		for test, want := range map[refsession.Test]int{
			refsession.TestTCP: tc.tcp, refsession.TestBroadcast: tc.broadcast,
		} {
			a := newAllowance(&refsession.Session{Started: began, Request: refsession.Request{Test: test, RateMbps: 8}})
			ended := -1
			for i, sent := range tc.looks {
				if !a.covers(sent, began.Add(time.Duration(i+1)*time.Second)) {
					ended = i
					break
				}
			}
			if ended != want {
				t.Errorf("%s, %s: ended at look %d, want %d", test, name, ended, want)
			}
		}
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

// pairedTestInterfaces gives an interface for each paired test: a broadcast goes out
// from a card's own address, and the TCP test reaches the reflector here over loopback.
func pairedTestInterfaces(t *testing.T) map[string]string {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	wired := slices.IndexFunc(interfaces, func(i net.Interface) bool { return len(i.HardwareAddr) == 6 })
	if wired < 0 {
		t.Skip("no interface has a MAC address to send from")
	}
	return map[string]string{
		certify.TestRFC2889Broadcast: interfaces[wired].Name, certify.TestTCPThroughput: loopbackInterface(t),
	}
}

// runPaired runs testType over a link of 1000 Mbps, on a path entered as 100, paired
// with the reflector of code, at the port of the one at.
func runPaired(t *testing.T, testType, iface string, code, at pairing.Code) (*countingExecutor, error) {
	t.Helper()
	_, port, err := net.SplitHostPort(at.Address)
	if err != nil {
		t.Fatal(err)
	}
	paired := pairing.DevicePairing{Fingerprint: code.Fingerprint, Port: port, Secret: code.Secret}
	s := &Server{dialFrom: tcptest.Dialer, vlanTags: vlantags.New(t.TempDir(), securedir.Options{})}
	if testType == certify.TestRFC2889Broadcast {
		s.dialFrom = fromAnywhere // The reflector is on loopback, which has no MAC address.
	}
	s.reflectorSession = func(
		ctx context.Context, _ runDevice, testType string, cfg *modtypes.TestConfig,
	) (pairedSession, error) {
		return s.openSessionWith(ctx, paired, testType, cfg)
	}
	exec := &countingExecutor{}
	_, err = s.executeOne(t.Context(), exec, runDevice{}, testType, &modtypes.TestConfig{
		Interface: iface, Peer: "127.0.0.1", LinkBps: 1_000_000_000,
		Params: map[string]any{"frame_size": uint32(64), "bottleneck_mbps": 100.0},
	})
	return exec, err
}

// A result is recorded under the peer, so only the reflector that is paired there
// counts, whatever address its code was made for.
func TestAPairedSessionNeedsTheReflectorAtThePeer(t *testing.T) {
	for testType, iface := range pairedTestInterfaces(t) {
		t.Run(testType, func(t *testing.T) {
			other := &broadcastReflector{}
			there, elsewhere := pairedWith(t, &broadcastReflector{}), pairedWith(t, other)
			if exec, err := runPaired(t, testType, iface, there, there); err != nil || exec.ran != 1 {
				t.Errorf("the paired reflector is at the peer: ran %d times, %v", exec.ran, err)
			}
			exec, err := runPaired(t, testType, iface, there, elsewhere)
			if exec.ran != 0 {
				t.Error("another reflector is at the peer, and the test ran")
			}
			text := classifyRunFailure(err).Message
			if !strings.Contains(text, "127.0.0.1 is not the one you paired with") {
				t.Errorf("another reflector is at the peer: %q", text)
			}
			if other.answering() != (refsession.FrameKey{}) {
				t.Error("the other reflector was given a session")
			}
		})
	}
}

// A paired test asks for the rate it sends at, so a reflector whose link carries less
// refuses it before a frame is sent.
func TestAPairedTestIsRefusedByASlowerReflector(t *testing.T) {
	sends := map[string]float64{certify.TestRFC2889Broadcast: 1000, certify.TestTCPThroughput: 100}
	for testType, iface := range pairedTestInterfaces(t) {
		t.Run(testType, func(t *testing.T) {
			link := sends[testType] - 1
			slower := pairedOver(t, &broadcastReflector{}, link)
			exec, err := runPaired(t, testType, iface, slower, slower)
			if want := fmt.Sprintf("carries at most %g Mbps", link); exec.ran != 0 || err == nil ||
				!strings.Contains(err.Error(), want) {
				t.Errorf("ran %d times, %v, want a refusal that says %q", exec.ran, err, want)
			}
		})
	}
}

func fromAnywhere(string, string) (*net.Dialer, error) { return &net.Dialer{}, nil }

// countingExecutor counts the tests that were started.
type countingExecutor struct{ ran int }

func (e *countingExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	e.ran++
	return &modtypes.Result{}, nil
}
func (*countingExecutor) Close() {}

// grantedSession is a session with a reflector that is not there.
type grantedSession struct{}

func (grantedSession) Key() refsession.FrameKey { return refsession.FrameKey{1} }
func (grantedSession) Done() <-chan struct{}    { return nil }
func (grantedSession) Why() refsession.Reason   { return "" }
func (grantedSession) Close() error             { return nil }
func (grantedSession) OpenStream(context.Context, func(syscall.RawConn) error) (net.Conn, error) {
	return nil, net.ErrClosed
}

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
	s := &Server{}
	s.reflectorSession = func(context.Context, runDevice, string, *modtypes.TestConfig) (pairedSession, error) {
		return session, nil
	}
	exec := &recordingExecutor{cancelled: make(chan struct{})}
	cfg := &modtypes.TestConfig{Params: map[string]any{}}
	result, err := s.executeOne(t.Context(), exec, runDevice{}, certify.TestRFC2889Broadcast, cfg)
	if result != nil || err == nil || !strings.Contains(classifyRunFailure(err).Message, "code replaced") {
		t.Errorf("result %v, err %v; want no result and the reason", result, err)
	}
	if exec.session != (refsession.FrameKey{7}) || !session.closed {
		t.Errorf("ran in session %v, closed %t; want 7 and closed", exec.session, session.closed)
	}
}

// Nothing answers at a mistyped address either.
func TestAnUnreachableReflectorMayBeAWrongPeer(t *testing.T) {
	failure := classifyRunFailure(sessionRefused(context.DeadlineExceeded, "192.0.2.10:3842"))
	if !strings.Contains(failure.Hint, "Check that the peer is the paired reflector's address") {
		t.Errorf("hint %q", failure.Hint)
	}
}

// stepExecutor does something in each test of a run.
type stepExecutor struct{ step func() }

func (e stepExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	e.step()
	return &modtypes.Result{Verdict: modtypes.VerdictPass}, nil
}
func (stepExecutor) Close() {}

// twoDevices is a test master with Oslo and Bergen, each paired with a reflector
// of its own that checks the secret and has its own certificate.
type twoDevices struct {
	s            *Server
	iface        string
	oslo, bergen device.Device
	codes        map[string]pairing.Code // by device ID
	opened       []string                // the certificate of each proof and each session
}

// newTwoDevices reaches the reflectors over loopback.
func newTwoDevices(t *testing.T) *twoDevices {
	t.Helper()
	d := savedTwoDevices(t)
	s := d.s
	s.dialFrom = fromAnywhere
	loopback := loopbackInterface(t)
	s.checkReflector = func(ctx context.Context, _ string, code pairing.Code) (refsession.State, error) {
		_, port, splitErr := net.SplitHostPort(code.Address)
		if splitErr != nil {
			return refsession.State{}, splitErr
		}
		code.Address = net.JoinHostPort("127.0.0.1", port)
		state, checkErr := refsession.CheckFrom(ctx, &net.Dialer{}, code)
		if checkErr == nil {
			d.opened = append(d.opened, code.Fingerprint)
		}
		return state, checkErr
	}
	s.reflectorSession = func(
		ctx context.Context, target runDevice, testType string, cfg *modtypes.TestConfig,
	) (pairedSession, error) {
		// Both reflectors are on this computer, told apart by the port they were paired at.
		here := *cfg
		here.Peer, here.Interface = "127.0.0.1", loopback
		if testType != certify.TestTCPThroughput { // Loopback has no MAC address to send from.
			here.Interface = interfaceWithMAC(t)
		}
		session, openErr := s.openPairedSession(ctx, target, testType, &here)
		if openErr == nil {
			d.opened = append(d.opened, target.fingerprint())
		}
		return session, openErr
	}
	return d
}

func savedTwoDevices(t *testing.T) *twoDevices {
	t.Helper()
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	s := newTestServer(t)
	s.dataplaneAvailability = func() (bool, string) { return true, "" }
	s.UseLineRateForTest(1e9)
	d := &twoDevices{s: s, iface: ifaces[0].Name, codes: map[string]pairing.Code{}}
	d.oslo, d.bergen = d.add(t, "Oslo", "192.0.2.10"), d.add(t, "Bergen", "192.0.2.11")
	return d
}

func (d *twoDevices) add(t *testing.T, name, address string) device.Device {
	t.Helper()
	saved, err := d.s.devices.Add(device.Target{Name: name, Address: address, Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	code := pairedWith(t, &broadcastReflector{})
	if _, err = d.s.savePairing(saved.ID, code); err != nil {
		t.Fatal(err)
	}
	d.codes[saved.ID] = code
	return saved
}

// run sends two TCP tests to peer, does during in the first, and returns the
// record and what each step came to.
func (d *twoDevices) run(t *testing.T, peer string, during func()) (runstore.Record, []RunPlanStep) {
	t.Helper()
	return d.runTwo(t, certify.TestTCPThroughput, peer, during)
}

func (d *twoDevices) runTwo(t *testing.T, testType, peer string, during func()) (runstore.Record, []RunPlanStep) {
	t.Helper()
	first := true
	d.s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) {
			return stepExecutor{step: func() {
				if first {
					first = false
					during()
				}
			}}, nil
		}, true
	})
	started, err := d.s.startRun(TestStartRequest{Interface: d.iface, Peer: peer, Tests: []TestStepRequest{
		{TestType: testType}, {TestType: testType},
	}}, requester{account: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	var record runstore.Record
	eventually(t, "the run did not end", func() bool {
		record, err = d.s.runs.Get(started.SuiteID)
		return err == nil
	})
	d.s.statsMu.RLock()
	defer d.s.statsMu.RUnlock()
	return record, slices.Clone(d.s.runPlan.Steps)
}

// A run uses the reflector of the device it was started for, and its record says
// which device and certificate that was.
func TestEachDeviceIsTestedWithItsOwnPairing(t *testing.T) {
	d := newTwoDevices(t)
	for _, target := range []device.Device{d.oslo, d.bergen} {
		d.opened = nil
		record, steps := d.run(t, target.Address, func() {})
		want := d.codes[target.ID].Fingerprint
		if !slices.Equal(d.opened, []string{want, want}) {
			t.Errorf("%s: sessions with %v, want two with %s; steps %+v", target.Name, d.opened, want, steps)
		}
		if record.DeviceID != target.ID || record.Fingerprint != want {
			t.Errorf("%s: recorded device %q with %q", target.Name, record.DeviceID, record.Fingerprint)
		}
	}
}

// The secret is checked too, not only the certificate.
func TestADeviceWithTheWrongSecretGetsNoSession(t *testing.T) {
	d := newTwoDevices(t)
	mixed := d.codes[d.oslo.ID]
	mixed.Secret = d.codes[d.bergen.ID].Secret
	if _, err := d.s.savePairing(d.oslo.ID, mixed); err != nil {
		t.Fatal(err)
	}
	_, steps := d.run(t, d.oslo.Address, func() {})
	if len(d.opened) != 0 || !strings.Contains(steps[0].Error, "does not accept this pairing code") {
		t.Errorf("sessions %v, step %+v", d.opened, steps[0])
	}
}

func TestANewAddressKeepsThePairing(t *testing.T) {
	d := newTwoDevices(t)
	move := func(address string) {
		if _, err := d.s.devices.Update(
			d.oslo.ID, device.Target{Name: "Oslo", Address: address, Port: 3842},
		); err != nil {
			t.Error(err)
		}
	}
	want := d.codes[d.oslo.ID].Fingerprint
	record, _ := d.run(t, d.oslo.Address, func() { move("192.0.2.20") })
	if !slices.Equal(d.opened, []string{want, want}) || record.Peer != d.oslo.Address {
		t.Errorf("moved during the run: sessions %v at %s", d.opened, record.Peer)
	}
	d.opened = nil
	if record, _ = d.run(t, "192.0.2.20", func() {}); record.DeviceID != d.oslo.ID ||
		!slices.Equal(d.opened, []string{want, want}) {
		t.Errorf("at the new address: device %q, sessions %v", record.DeviceID, d.opened)
	}
}

// Whatever happens to the device during a run, its second step never uses another
// device's reflector.
func TestADeviceSwappedDuringTheRunEndsIt(t *testing.T) {
	for name, change := range map[string]func(d *twoDevices) error{
		"another device at its address": func(d *twoDevices) error {
			_, err := d.s.removeDevice(d.oslo.ID)
			_, moveErr := d.s.devices.Update(
				d.bergen.ID, device.Target{Name: "Bergen", Address: d.oslo.Address, Port: 3842})
			return errors.Join(err, moveErr)
		},
		"paired with the other's reflector": func(d *twoDevices) error {
			_, err := d.s.removeDevice(d.bergen.ID)
			_, pairErr := d.s.savePairing(d.oslo.ID, d.codes[d.bergen.ID])
			return errors.Join(err, pairErr)
		},
		"unpaired": func(d *twoDevices) error { return d.s.pairings.ForgetDevice(d.oslo.ID) },
	} {
		for _, testType := range []string{certify.TestTCPThroughput, "rfc2544_throughput"} {
			t.Run(name+", "+testType, func(t *testing.T) { assertSwapEnds(t, testType, change) })
		}
	}
}

func assertSwapEnds(t *testing.T, testType string, change func(*twoDevices) error) {
	t.Helper()
	d := newTwoDevices(t)
	own := d.codes[d.oslo.ID].Fingerprint
	record, steps := d.runTwo(t, testType, d.oslo.Address, func() {
		if err := change(d); err != nil {
			t.Error(err)
		}
	})
	if !slices.Equal(d.opened, []string{own}) {
		t.Errorf("SECURITY: sessions with %v, want one with %s", d.opened, own)
	}
	if steps[1].Status != stepFailed || steps[1].Error != "The device changed during the run." {
		t.Errorf("second step = %s %q", steps[1].Status, steps[1].Error)
	}
	if record.DeviceID != d.oslo.ID || record.Fingerprint != own || record.Verdict == "pass" {
		t.Errorf("record = %+v", record.Run)
	}
}

// Any test would be answered by another reflector at the device's address. A pairing that
// cannot be read must not turn the device into an address that anyone may answer at.
func TestEveryTestOfAPairedDeviceRequiresItsCertificate(t *testing.T) {
	d := newTwoDevices(t)
	plan, err := planRun(TestStartRequest{
		Peer: d.oslo.Address, Tests: []TestStepRequest{{TestType: "rfc2544_throughput"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = d.s.resolveDevice(plan); err != nil || plan.Device.id != d.oslo.ID || plan.Device.fingerprint() == "" {
		t.Errorf("device %q with %q, %v", plan.Device.id, plan.Device.fingerprint(), err)
	}
	file := filepath.Join(d.s.dataDir, pairing.DevicesDir, d.oslo.ID+".json")
	if err = os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = d.s.resolveDevice(
		plan,
	); err == nil ||
		!strings.Contains(err.Error(), "cannot read this device's pairing") {
		t.Errorf("SECURITY: a device with a damaged pairing is tested by its address: %v", err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, device.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.s.devices, _ = device.Open(dir)
	if err = d.s.resolveDevice(plan); err == nil {
		t.Error("SECURITY: with a damaged device list a paired device is tested by its address")
	}
}

// The proof, the session and the frames leave by the same port: over another one the same
// address may be another machine's.
func TestTheProofLeavesByTheTestInterface(t *testing.T) {
	d := savedTwoDevices(t)
	var from []string
	d.s.dialFrom = func(iface, _ string) (*net.Dialer, error) {
		return &net.Dialer{Control: func(string, string, syscall.RawConn) error {
			from = append(from, iface)
			return errors.New("not in this test")
		}}, nil
	}
	for _, testType := range []string{certify.TestTCPThroughput, certify.TestRFC2889Broadcast, "rfc2544_throughput"} {
		from = nil
		_, steps := d.runTwo(t, testType, d.oslo.Address, func() { t.Errorf("SECURITY: %s ran unproven", testType) })
		if !slices.Equal(from, []string{d.iface}) || steps[0].Error != "The paired reflector could not be reached." {
			t.Errorf("%s: proof over %v, want %s; %q", testType, from, d.iface, steps[0].Error)
		}
	}
	from, d.s.selectedIface = nil, d.iface
	oslo, err := d.s.runDeviceOf(d.oslo.ID)
	if err != nil {
		t.Fatal(err)
	}
	found, err := d.s.probeDevice(t.Context(), oslo, d.oslo.Target, "", MarkSettings{}, requester{})
	if err != nil || !slices.Equal(from, []string{d.iface}) || found.Answer != ProbeNoAnswer {
		t.Errorf("probe: proof over %v, want %s; %+v, %v", from, d.iface, found, err)
	}
}

// The proof and the frames take the same way: off the VLAN, another machine may have the
// device's address. Without an interface on the VLAN nothing may be sent.
func TestTheProofGoesOverTheVLAN(t *testing.T) {
	d := savedTwoDevices(t)
	var from string
	d.s.dialFrom = func(iface, _ string) (*net.Dialer, error) {
		return &net.Dialer{Control: func(string, string, syscall.RawConn) error {
			from = iface
			return errors.New("not in this test")
		}}, nil
	}
	d.s.vlanInterface = func(port string, id uint16) (vlanInterface, error) {
		if id == 104 {
			return vlanInterface{}, errors.New("not in this test")
		}
		return map[uint16]vlanInterface{
			100: {name: port + ".100", on: true, hasAddress: true},
			101: {name: port + ".101", hasAddress: true},
			102: {name: port + ".102", on: true},
		}[id], nil
	}
	oslo, err := d.s.runDeviceOf(d.oslo.ID)
	if err != nil {
		t.Fatal(err)
	}
	for id, tc := range map[uint16]struct {
		from string
		why  i18n.Code
	}{
		0:   {d.iface, i18n.NotReached},
		100: {d.iface + ".100", i18n.NotReachedVLAN},
		101: {"", i18n.NoVLANInterface}, // Turned off.
		102: {"", i18n.NoVLANInterface}, // Without an address.
		103: {"", i18n.NoVLANInterface},
		104: {"", i18n.NoVLANInterface}, // Not known.
	} {
		step := RunPlanStep{TestType: "rfc2544_latency", Config: &TestConfig{
			RFC2544: &RFC2544TestConfig{VLANID: id, FrameSizes: []uint32{128}},
		}}
		plan := &runPlan{Device: oslo, Peer: d.oslo.Address, Steps: []RunPlanStep{step}}
		cfg := &modtypes.TestConfig{Interface: d.iface, Peer: d.oslo.Address, VLAN: modtypes.VLAN{ID: id}}
		for what, ask := range map[string]func() runFailure{
			"probe": func() runFailure {
				_, found := d.s.identify(t.Context(), oslo, d.iface, id, d.oslo.Target)
				if refused := tc.why == i18n.NoVLANInterface; (found.Answer == ProbeFailed) != refused {
					t.Errorf("probe on VLAN %d: %s", id, found.Answer)
				}
				return runFailure{Failure: found.Failure}
			},
			"test": func() runFailure {
				_, proveErr := d.s.proveDevice(t.Context(), plan, d.iface, step)
				return classifyRunFailure(proveErr).onVLAN(step)
			},
			"session": func() runFailure {
				_, openErr := d.s.openSessionWith(t.Context(), *oslo.paired, certify.TestRFC2889Broadcast, cfg)
				return classifyRunFailure(openErr).onVLAN(step)
			},
		} {
			from = ""
			if why := ask().Failure; why == nil || why.Code != tc.why || from != tc.from {
				t.Errorf("SECURITY: %s on VLAN %d: by %q for %+v, want %q for %s", what, id, from, why, tc.from, tc.why)
			}
		}
		refused := ""
		if tc.why == i18n.NoVLANInterface {
			refused = "vlanId"
		}
		if got := refusedField(t, d.s.checkPairedWay(plan, d.iface)); got != refused {
			t.Errorf("start on VLAN %d: refused for %q, want %q", id, got, refused)
		}
		plan.Device.paired = nil // Tested with just an address.
		if err = d.s.checkPairedWay(plan, d.iface); err != nil {
			t.Errorf("start on VLAN %d, not paired: %v", id, err)
		}
	}
}

// campaign runs tests against the devices and returns what became of it.
func (d *twoDevices) campaign(t *testing.T, ids []string, tests ...TestStepRequest) campaign.Campaign {
	t.Helper()
	planned, err := d.s.planCampaign(
		CampaignRequest{DeviceIDs: ids, Interface: d.iface, Tests: tests}, requester{account: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.s.startCampaign(planned); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the campaign did not end", func() bool { return d.s.activeCampaign.Load() == nil })
	c, err := d.s.campaigns.Get(planned.ID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Each device of a campaign answers for itself in the tests that need pairing.
func TestACampaignRunsPairedTestsWithEachDevicesOwnReflector(t *testing.T) {
	d := newTwoDevices(t)
	d.s.UseTestExecutorResolver(func(module string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) {
			if module == certify.ModuleName {
				return stepExecutor{step: func() {}}, nil
			}
			return answeringProbe{}, nil
		}, true
	})
	c := d.campaign(t, []string{d.bergen.ID, d.oslo.ID},
		TestStepRequest{TestType: "rfc2889_broadcast"}, TestStepRequest{TestType: certify.TestTCPThroughput})
	oslo, bergen := d.codes[d.oslo.ID].Fingerprint, d.codes[d.bergen.ID].Fingerprint
	// Each proves itself for the probe, for the question how it is set before the broadcast
	// test, and for each of the two sessions.
	if !slices.Equal(d.opened, slices.Concat(slices.Repeat([]string{bergen}, 4), slices.Repeat([]string{oslo}, 4))) ||
		c.Verdict != modtypes.VerdictPass {
		t.Errorf("SECURITY: sessions with %v; campaign %s %+v", d.opened, c.Verdict, c.Devices)
	}
}

// What becomes of the device list between the probe and the test counts too.
func TestACampaignLooksForTheDeviceAgainBeforeTheTest(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *twoDevices){
		"another device at its address": func(t *testing.T, d *twoDevices) {
			_, err := d.s.removeDevice(d.oslo.ID)
			_, moveErr := d.s.devices.Update(
				d.bergen.ID, device.Target{Name: "Bergen", Address: d.oslo.Address, Port: 3842})
			if err = errors.Join(err, moveErr); err != nil {
				t.Error(err)
			}
		},
		"a list that cannot be read": func(t *testing.T, d *twoDevices) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, device.FileName), []byte("{"), 0o600); err != nil {
				t.Error(err)
			}
			d.s.devices, _ = device.Open(dir)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newTwoDevices(t)
			if err := d.s.pairings.ForgetDevice(d.oslo.ID); err != nil {
				t.Fatal(err)
			}
			d.s.UseTestExecutorResolver(func(module string) (TestExecutorFactory, bool) {
				return func(string) (testExecutor, error) {
					if module == measure.ModuleName {
						return answeringProbe{answers: func() { change(t, d) }}, nil
					}
					return stepExecutor{step: func() { t.Error("SECURITY: the address was tested") }}, nil
				}, true
			})
			c := d.campaign(t, []string{d.oslo.ID}, TestStepRequest{TestType: "rfc2544_throughput"})
			if c.Devices[0].State != campaign.NotRun || c.Devices[0].Reason == "" ||
				c.Verdict != modtypes.VerdictInconclusive {
				t.Errorf("campaign %s %+v", c.Verdict, c.Devices)
			}
		})
	}
}

// answeringProbe is a probe that every frame came back from.
type answeringProbe struct{ answers func() }

func (answeringProbe) Close() {}

func (p answeringProbe) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	if p.answers != nil {
		p.answers()
	}
	return &modtypes.Result{
		Verdict: modtypes.VerdictPass, Data: &dataplane.ProbeResult{FramesSent: 5, FramesReceived: 5},
	}, nil
}

// A test is held to what the paired reflector allows, by the rate it really sends at.
func TestATestMustFitThePairedReflector(t *testing.T) {
	link := linkspeed.Speed{Mbps: 1000, Source: linkspeed.Reported}
	for name, tt := range map[string]struct {
		test  TestStepRequest
		state refsession.State
		want  refsession.Reason
	}{
		"line rate on the same link": {
			TestStepRequest{TestType: "rfc2544_throughput"}, refsession.State{LinkMbps: 1000}, "",
		},
		"line rate on a slower link": {
			TestStepRequest{TestType: "rfc2544_throughput"}, refsession.State{LinkMbps: 100}, refsession.ReasonLink,
		},
		"a low rate on a slower link": {serviceAt(10), refsession.State{LinkMbps: 100}, ""},
		"exactly the limit, without its overhead": {
			serviceAt(50), refsession.State{LinkMbps: 1000, MaxMbps: 50}, refsession.ReasonRate,
		},
		"below the limit with its overhead": {serviceAt(40), refsession.State{LinkMbps: 1000, MaxMbps: 50}, ""},
		"a link that is not known":          {serviceAt(10), refsession.State{}, refsession.ReasonLinkUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			plan, err := planRun(TestStartRequest{Tests: []TestStepRequest{tt.test}})
			if err != nil {
				t.Fatal(err)
			}
			var got refsession.Reason
			if refused, ok := errors.AsType[*refsession.RefusedError](
				allowedBy(tt.state, plan.Steps, "eth0", link)); ok {
				got = refused.Reason
			}
			if got != tt.want {
				t.Errorf("refused for %q, want %q", got, tt.want)
			}
		})
	}
}

func serviceAt(mbps float64) TestStepRequest {
	return TestStepRequest{TestType: "y1564_config", Config: &TestConfig{Y1564: &Y1564TestConfig{
		CIR: mbps, FrameSizes: []uint32{512}, ConfigStepDuration: 1,
	}}}
}

func interfaceWithMAC(t *testing.T) string {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Error(err)
	}
	for _, i := range interfaces {
		if len(i.HardwareAddr) == 6 && !bytes.Equal(i.HardwareAddr, make([]byte, 6)) {
			return i.Name
		}
	}
	t.Error("no interface of this computer has a MAC address")
	return ""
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
		"has no IPv4 address":        sessionRefused(tcptest.ErrNoAddress, "192.0.2.10:3842"),
		"could not be reached":       sessionRefused(context.DeadlineExceeded, "192.0.2.10:3842"),
		"is not the one you paired":  sessionRefused(refsession.ErrOtherReflector, "192.0.2.10:3842"),
		"does not accept":            refused(refsession.ReasonCredentials),
		"another test master":        refused(refsession.ReasonBusy),
		"still ending the last test": refused(refsession.ReasonEnding),
		"is not running":             refused(refsession.ReasonIdle),
		"allows 3600 Mbps":           refused(refsession.ReasonRate),
		"longer than the 60 minutes": refused(refsession.ReasonDuration),
		"refused the test":           refused(refsession.ReasonRequest),
		"code replaced":              sessionEnded(refsession.ReasonRevoked),
		"was stopped":                sessionEnded(refsession.ReasonIdle),
		"agreed rate or time":        sessionEnded(refsession.ReasonExpired),
		"was lost":                   sessionEnded(refsession.ReasonDisconnect),
	} {
		failure := classifyRunFailure(fmt.Errorf("step: %w", err))
		if !strings.Contains(failure.Message, want) || failure.Hint == "" {
			t.Errorf("%v: %+v, want a message with %q and a hint", err, failure, want)
		}
	}
}

// The slower of the two links counts: a reflector refuses what its own does not carry.
func TestASessionIsHeldToTheReflectorsLink(t *testing.T) {
	for _, tc := range []struct {
		linkMbps float64
		want     refsession.Reason
	}{{8, ""}, {7.9, refsession.ReasonLink}, {0, refsession.ReasonLinkUnknown}} {
		client, err := openBroadcast(t, pairedOver(t, &broadcastReflector{}, tc.linkMbps))
		refused, _ := errors.AsType[*refsession.RefusedError](err)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("8 Mbps over a link of %g: %v", tc.linkMbps, err)
		case tc.want != "" && (refused == nil || refused.Reason != tc.want || refused.Limit != tc.linkMbps):
			t.Errorf("8 Mbps over a link of %g: %v, want %s", tc.linkMbps, err, tc.want)
		}
		if err == nil {
			_ = client.Close()
		}
	}
}

func TestInterfaceWithAnAddress(t *testing.T) {
	if name := interfaceWith(
		netip.MustParseAddr("127.0.0.1"),
	); !strings.HasPrefix(name, "lo") &&
		runtime.GOOS != "windows" {
		t.Errorf("127.0.0.1 is on %q", name)
	}
	if name := interfaceWith(netip.MustParseAddr("192.0.2.77")); name != "" {
		t.Errorf("an address of no interface is on %q", name)
	}
}
