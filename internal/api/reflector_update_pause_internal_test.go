// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/version"
)

func TestPausesReflectorForUpdates(t *testing.T) {
	for goos, want := range map[string]bool{"linux": true, "darwin": true, "windows": false} {
		if got := pausesReflectorForUpdates(goos); got != want {
			t.Errorf("pausesReflectorForUpdates(%q) = %v, want %v", goos, got, want)
		}
	}
}

// An update pauses only an idle reflector that is the run lock's only hold,
// only for an install request, and only when a newer release is known.
func TestShouldPauseReflector(t *testing.T) {
	install := update.Request{Action: update.ActionInstall, Trigger: update.TriggerRequest, By: "admin"}
	idle := pauseInputs{request: install, pending: true, newer: true, onlyHold: true, idleFor: reflectorIdleWindow}
	for _, tc := range []struct {
		name string
		edit func(*pauseInputs)
		want bool
	}{
		{name: "idle reflector, install pending", edit: func(*pauseInputs) {}, want: true},
		{name: "a test run also holds the lock", edit: func(in *pauseInputs) { in.onlyHold = false }},
		{name: "reflector busy", edit: func(in *pauseInputs) { in.idleFor = reflectorIdleWindow - time.Second }},
		{name: "no request", edit: func(in *pauseInputs) { in.pending = false }},
		{
			name: "rollback request",
			edit: func(in *pauseInputs) { in.request.Action = update.ActionRollback },
		},
		{name: "nothing newer", edit: func(in *pauseInputs) { in.newer = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := idle
			tc.edit(&in)
			if got := shouldPauseReflector(in); got != tc.want {
				t.Fatalf("shouldPauseReflector = %v, want %v", got, tc.want)
			}
		})
	}
}

// Idle time counts from the last change of the reflected-packet counter, and
// a new executor starts a new window: a restart must not read as idle.
func TestReflectorIdleObserve(t *testing.T) {
	start := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	first, second := &fakeReflector{}, &fakeReflector{}
	var idle reflectorIdle

	steps := []struct {
		exec    pausableReflector
		packets uint64
		at      time.Duration
		want    time.Duration
	}{
		{exec: first, packets: 10, at: 0, want: 0},
		{exec: first, packets: 10, at: 30 * time.Second, want: 30 * time.Second},
		{exec: first, packets: 11, at: 40 * time.Second, want: 0},
		{exec: first, packets: 11, at: 100 * time.Second, want: 60 * time.Second},
		{exec: second, packets: 11, at: 105 * time.Second, want: 0},
		{at: 110 * time.Second, want: 0},
		{exec: second, packets: 11, at: 115 * time.Second, want: 0},
	}
	for i, step := range steps {
		if got := idle.observe(step.exec, step.packets, start.Add(step.at)); got != step.want {
			t.Fatalf("step %d: idle for %v, want %v", i, got, step.want)
		}
	}
}

func TestResumeMarkerHonouredBy(t *testing.T) {
	paused := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	marker := resumeMarker{UpdateID: "abc", From: "1.1.0", To: "1.2.0", PausedAt: paused}
	for _, tc := range []struct {
		name    string
		running string
		after   time.Duration
		want    bool
	}{
		{name: "the to-version", running: "1.2.0", after: time.Minute, want: true},
		{name: "newer than the to-version", running: "1.3.0", after: time.Minute, want: true},
		{name: "the from-version after a rollback", running: "1.1.0", after: time.Minute, want: true},
		{name: "a third, older version", running: "1.0.0", after: time.Minute},
		{name: "too old", running: "1.2.0", after: resumeMarkerMaxAge + time.Second},
		{name: "from the future", running: "1.2.0", after: -time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := marker.honouredBy(tc.running, paused.Add(tc.after)); got != tc.want {
				t.Fatalf("honouredBy(%q) = %v, want %v", tc.running, got, tc.want)
			}
		})
	}
}

// The marker is consumed once, and one this daemon does not honour, or
// cannot read, is removed rather than left for a later boot.
func TestTakeResumeMarker(t *testing.T) {
	now := time.Now().UTC()
	honoured := resumeMarker{
		UpdateID: "abc", From: "1.1.0", To: "1.2.0", PausedAt: now,
		Interface: "eth1", Profile: "netally",
	}
	for _, tc := range []struct {
		name   string
		write  func(t *testing.T, s *Server)
		wantOK bool
	}{
		{
			name: "honoured",
			write: func(t *testing.T, s *Server) {
				t.Helper()
				if err := s.writeResumeMarker(honoured); err != nil {
					t.Fatal(err)
				}
			},
			wantOK: true,
		},
		{
			name: "stale",
			write: func(t *testing.T, s *Server) {
				t.Helper()
				stale := honoured
				stale.PausedAt = now.Add(-time.Hour)
				if err := s.writeResumeMarker(stale); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "unreadable",
			write: func(t *testing.T, s *Server) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(s.dataDir, resumeMarkerFile), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{name: "none", write: func(*testing.T, *Server) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newReflectorUpdateServer(t)
			tc.write(t, s)

			got, ok := s.takeResumeMarker("1.2.0", now)
			if ok != tc.wantOK || (ok && !reflect.DeepEqual(got, honoured)) {
				t.Fatalf("takeResumeMarker = %+v, %v; want %v", got, ok, tc.wantOK)
			}
			if _, err := os.Stat(filepath.Join(s.dataDir, resumeMarkerFile)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the marker is still there: %v", err)
			}
			if _, again := s.takeResumeMarker("1.2.0", now); again {
				t.Fatal("the marker was honoured twice")
			}
		})
	}
}

func TestWriteResumeMarkerIsOwnerOnly(t *testing.T) {
	s := newReflectorUpdateServer(t)
	if err := s.writeResumeMarker(resumeMarker{UpdateID: "abc"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(s.dataDir, resumeMarkerFile))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		t.Fatalf("marker mode %o, want owner-only", perm)
	}
}

// pausedServer is a daemon whose reflector an update paused PausedAt ago.
func pausedServer(t *testing.T, pausedAgo time.Duration) *Server {
	t.Helper()
	s := newReflectorUpdateServer(t)
	marker := resumeMarker{
		UpdateID: "abc", From: "1.1.0", To: "1.2.0", PausedAt: time.Now().Add(-pausedAgo),
		Interface: "stem-nonexistent-if0", Profile: "netally",
	}
	if err := s.writeResumeMarker(marker); err != nil {
		t.Fatal(err)
	}
	s.pauser.paused = &marker
	return s
}

func saveInstallRequest(t *testing.T, s *Server) {
	t.Helper()
	if err := update.SaveRequest(
		s.dataDir,
		update.Request{Action: update.ActionInstall, Trigger: update.TriggerRequest, By: "admin"},
	); err != nil {
		t.Fatal(err)
	}
}

func markerGone(t *testing.T, s *Server) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(s.dataDir, resumeMarkerFile))
	return errors.Is(err, os.ErrNotExist)
}

// An install that does not restart the daemon resumes the reflector here, but
// only once the request is gone and the run lock is free: retaking the lock
// while the request waits would make the trigger find it held.
func TestResumeAfterUpdateWaitsForTheRequest(t *testing.T) {
	s := pausedServer(t, time.Minute)
	saveInstallRequest(t, s)

	s.resumeAfterUpdate(time.Now())

	if s.pauser.paused == nil || markerGone(t, s) || s.runActive() {
		t.Fatal("the reflector resumed while the install request was waiting")
	}
}

func TestResumeAfterUpdateWaitsForTheUpdater(t *testing.T) {
	s := pausedServer(t, time.Minute)
	release, err := update.NewRunGuard(s.dataDir).Acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, probeErr := update.NewRunGuard(s.dataDir).Acquire(); !errors.Is(probeErr, update.ErrRunLockHeld) {
		t.Skipf("this platform's run lock is per process, not per file: %v", probeErr)
	}

	s.resumeAfterUpdate(time.Now())

	if s.pauser.paused == nil || markerGone(t, s) {
		t.Fatal("the reflector resumed while the updater held the run lock")
	}
}

// Each outcome that leaves the daemon running resumes the reflector here.
func TestResumeAfterUpdateWithoutARestart(t *testing.T) {
	for _, outcome := range []update.Outcome{update.OutcomeUpToDate, update.OutcomeHeld, update.OutcomeFailed} {
		t.Run(string(outcome), func(t *testing.T) {
			s := pausedServer(t, time.Minute)
			status := update.Status{At: time.Now(), Outcome: outcome, From: "1.1.0"}
			if err := update.SaveStatus(s.dataDir, status); err != nil {
				t.Fatal(err)
			}

			s.resumeAfterUpdate(time.Now())

			assertResumed(t, s)
			if got := s.lastUpdateOutcome(); got != string(outcome) {
				t.Fatalf("resume reason = %q, want %q", got, outcome)
			}
		})
	}
}

// A request nothing takes is dropped, so the resumed reflector is not paused
// again for it.
func TestResumeAfterUpdateTimesOut(t *testing.T) {
	s := pausedServer(t, pausedRequestTimeout+time.Second)
	saveInstallRequest(t, s)

	s.resumeAfterUpdate(time.Now())

	assertResumed(t, s)
	if _, pending, err := update.PendingRequest(s.dataDir); err != nil || pending {
		t.Fatalf("request pending = %v (%v): a resumed reflector would be paused again", pending, err)
	}
}

// assertResumed checks the pause is over and its marker gone. The test
// interface does not exist, so the start fails; the hold it took must not be
// left behind.
func assertResumed(t *testing.T, s *Server) {
	t.Helper()
	if s.pauser.paused != nil || !markerGone(t, s) {
		t.Fatal("the paused reflector was not resumed")
	}
	if s.runActive() {
		t.Fatal("a failed resume kept the run lock")
	}
}

// A boot that consumes an honoured marker starts the reflector from it and
// does not also autostart; the marker is gone either way.
func TestStartReflectorAtBootConsumesTheMarker(t *testing.T) {
	s := newReflectorUpdateServer(t)
	marker := resumeMarker{
		UpdateID: "abc", From: version.GetVersion(), To: "999.0.0", PausedAt: time.Now(),
		Interface: "stem-nonexistent-if0", Profile: "netally",
	}
	if err := s.writeResumeMarker(marker); err != nil {
		t.Fatal(err)
	}

	s.startReflectorAtBoot(t.Context())

	if !markerGone(t, s) {
		t.Fatal("the marker survived the boot that consumed it")
	}
	if s.runActive() {
		t.Fatal("a failed start kept the run lock")
	}
}

// Settings > Updates says an install waits for the reflector only when one is
// pending, a newer release is known and the reflector holds the run lock.
func TestUpdateWait(t *testing.T) {
	install := update.Request{Action: update.ActionInstall, Trigger: update.TriggerRequest, By: "admin"}
	newer := &update.Availability{Available: true}
	inUse, running := waitReflectorInUse, waitReflectorRunning
	for _, tc := range []struct {
		name      string
		request   update.Request
		found     bool
		avail     *update.Availability
		reflector bool
		pauses    bool
		want      *UpdateWait
	}{
		{name: "reflector holds it", request: install, found: true, avail: newer, reflector: true, pauses: true, want: &inUse},
		{name: "on Windows", request: install, found: true, avail: newer, reflector: true, want: &running},
		{name: "no reflector", request: install, found: true, avail: newer, pauses: true},
		{name: "no request", avail: newer, reflector: true, pauses: true},
		{name: "nothing newer", request: install, found: true, avail: &update.Availability{}, reflector: true, pauses: true},
		{
			name: "rollback", request: update.Request{Action: update.ActionRollback, Trigger: update.TriggerRequest}, found: true,
			avail: newer, reflector: true, pauses: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{pausesReflector: tc.pauses}
			if tc.reflector {
				s.reflectorRelease = func() {}
			}
			got := s.updateWait(tc.request, tc.found, tc.avail)
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("updateWait = %v, want %v", got, tc.want)
			}
		})
	}
}

// fakeReflector stands in for the dataplane reflector, which tests lack.
type fakeReflector struct {
	mu        sync.Mutex
	running   bool
	reflected uint64
	iface     string
}

func (f *fakeReflector) IsRunning() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *fakeReflector) Reflected() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reflected
}

func (f *fakeReflector) Interface() string { return f.iface }

func (f *fakeReflector) Stop() { f.set(false, f.Reflected()) }

func (f *fakeReflector) set(running bool, reflected uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running, f.reflected = running, reflected
}

type reflectorStart struct{ iface, profile string }

// pauseFixture is a daemon whose checker shows v9.0.0, with updates on and a
// fake reflector on eth1 holding the run lock alone.
type pauseFixture struct {
	s       *Server
	fake    *fakeReflector
	starts  []reflectorStart
	lastRun ReflectorConfig
}

// An automatic install kept during the reflector's run is dropped by the verb
// once automatic updates are off, so the reflector is not paused for it.
func TestAKeptAutomaticInstallPausesOnlyInAutomaticMode(t *testing.T) {
	for mode, wantPause := range map[update.Mode]bool{update.ModeAutomatic: true, update.ModeCheck: false} {
		t.Run(string(mode), func(t *testing.T) {
			f := newPauseFixture(t)
			if err := update.SaveSettings(f.s.dataDir, update.Settings{Mode: mode}); err != nil {
				t.Fatal(err)
			}
			if err := update.SaveRequest(f.s.dataDir, update.Request{
				Action:  update.ActionInstall,
				Trigger: update.TriggerAutomatic,
				By:      "stem (scheduled)",
				Version: "9.0.0",
			}); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			f.tick(start)
			f.tick(start.Add(reflectorIdleWindow))
			if paused := f.s.pauser.paused != nil; paused != wantPause {
				t.Fatalf("paused = %v, want %v", paused, wantPause)
			}
		})
	}
}

func newPauseFixture(t *testing.T) *pauseFixture {
	t.Helper()
	s, _, _ := updateServer(t)
	if err := update.SaveSettings(s.dataDir, update.Settings{Mode: update.ModeCheck}); err != nil {
		t.Fatal(err)
	}
	if avail, err := s.updates.Check(t.Context()); err != nil || !avail.Available {
		t.Fatalf("check = %+v, %v; want a newer release", avail, err)
	}
	f := &pauseFixture{s: s, fake: &fakeReflector{running: true, reflected: 100, iface: "eth1"}}
	s.reflectorHooks = reflectorHooks{
		current: func() pausableReflector {
			if f.fake.IsRunning() {
				return f.fake
			}
			return nil
		},
		start: func(run ReflectorConfig, release func()) error {
			f.starts = append(f.starts, reflectorStart{run.Interface, run.Profile})
			f.lastRun = run
			f.fake.set(true, 0)
			f.holdAs(release, run)
			return nil
		},
	}
	release, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	f.holdAs(release, ReflectorConfig{Interface: "eth1", Profile: "netally"})
	return f
}

// holdAs makes release the running reflector's hold, as startReflector does.
func (f *pauseFixture) holdAs(release func(), run ReflectorConfig) {
	f.s.statsMu.Lock()
	f.s.reflectorRelease = release
	f.s.reflectorRun = run
	f.s.statsMu.Unlock()
}

func (f *pauseFixture) tick(at time.Time) { f.s.reflectorPauseTick(f.s.sampleReflector(), at) }

// An idle reflector-only hold is paused for a pending install: the marker is
// written, the hold released and the request raised again for the trigger.
// The reflector stays down while the request waits, and starts again from
// the marker once an install that restarted nothing is over.
func TestPauseIdleReflectorAndResume(t *testing.T) {
	f := newPauseFixture(t)
	saveInstallRequest(t, f.s)
	start := time.Now()

	f.tick(start)
	if !f.fake.IsRunning() {
		t.Fatal("a reflector idle for no time was paused")
	}
	f.tick(start.Add(reflectorIdleWindow))
	if f.fake.IsRunning() || f.s.pauser.paused == nil {
		t.Fatal("the idle reflector was not paused")
	}
	if f.s.runActive() {
		t.Fatal("the paused reflector kept its hold")
	}
	marker, found, err := f.s.readResumeMarker()
	want := resumeMarker{
		UpdateID: f.s.pauser.paused.UpdateID, From: version.GetVersion(), To: "9.0.0",
		PausedAt:  start.Add(reflectorIdleWindow),
		Interface: "eth1", Profile: "netally",
	}
	if err != nil || !found || !marker.PausedAt.Equal(want.PausedAt) {
		t.Fatalf("marker = %+v, %v, %v; want %+v", marker, found, err, want)
	}
	marker.PausedAt = want.PausedAt
	if !reflect.DeepEqual(marker, want) {
		t.Fatalf("marker = %+v, want %+v", marker, want)
	}
	if req, pending, _ := update.PendingRequest(f.s.dataDir); !pending || req.RequestedAt.IsZero() {
		t.Fatalf("request = %+v (pending %v), want it raised again for the trigger", req, pending)
	}

	f.tick(start.Add(reflectorIdleWindow + reflectorPauseTick))
	if len(f.starts) != 0 {
		t.Fatal("the reflector started while the install request waited")
	}

	// The updater takes the request and finds nothing to install.
	if _, _, err = update.TakeRequest(f.s.dataDir); err != nil {
		t.Fatal(err)
	}
	f.tick(start.Add(reflectorIdleWindow + 2*reflectorPauseTick))
	if len(f.starts) != 1 || f.starts[0] != (reflectorStart{"eth1", "netally"}) {
		t.Fatalf("starts = %+v, want the paused reflector once", f.starts)
	}
	if f.s.pauser.paused != nil || !markerGone(t, f.s) || !f.s.runActive() {
		t.Fatal("the resumed reflector left the pause behind")
	}

	f.tick(start.Add(2 * reflectorIdleWindow))
	if len(f.starts) != 1 || !f.fake.IsRunning() {
		t.Fatal("the resumed reflector was paused again with no request")
	}
}

// No pause for a test run, a counter that moved before the locks were
// taken, or updates turned off.
func TestPauseSkipsWhatItMustNotStop(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, f *pauseFixture)
		// moved is the reflected count the reflector reaches between the
		// sample and the locks.
		moved uint64
	}{
		{
			name: "a test run also holds the lock",
			setup: func(t *testing.T, f *pauseFixture) {
				t.Helper()
				release, err := f.s.holdRunLock()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(release)
			},
		},
		{name: "traffic arrived after the sample", setup: func(*testing.T, *pauseFixture) {}, moved: 101},
		{
			name: "updates were turned off",
			setup: func(t *testing.T, f *pauseFixture) {
				t.Helper()
				if err := update.SaveSettings(f.s.dataDir, update.Settings{Mode: update.ModeOff}); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPauseFixture(t)
			saveInstallRequest(t, f.s)
			tc.setup(t, f)
			start := time.Now()
			f.tick(start)
			sample := f.s.sampleReflector()
			if tc.moved != 0 {
				f.fake.set(true, tc.moved)
			}

			f.s.reflectorPauseTick(sample, start.Add(reflectorIdleWindow))

			if !f.fake.IsRunning() || f.s.pauser.paused != nil || !markerGone(t, f.s) {
				t.Fatal("the reflector was paused")
			}
		})
	}
}

// A run an operator starts while the reflector is paused ends the pause; the
// administrator's request stays for that run to end.
func TestPauseAbandonedWhenARunStarts(t *testing.T) {
	f := newPauseFixture(t)
	saveInstallRequest(t, f.s)
	start := time.Now()
	f.tick(start)
	f.tick(start.Add(reflectorIdleWindow))
	if f.s.pauser.paused == nil {
		t.Fatal("the idle reflector was not paused")
	}
	release, err := f.s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	f.tick(start.Add(reflectorIdleWindow + pausedRequestTimeout))

	if f.s.pauser.paused != nil || !markerGone(t, f.s) || len(f.starts) != 0 {
		t.Fatal("the pause outlived the run an operator started")
	}
	if _, pending, _ := update.PendingRequest(f.s.dataDir); !pending {
		t.Fatal("the administrator's request was dropped")
	}
}

// A one-off run's filters are saved nowhere else, so the pause has to keep
// them, or the reflector comes back on the saved configuration's.
func TestAPausedReflectorComesBackWithItsOwnFilters(t *testing.T) {
	f := newPauseFixture(t)
	run := ReflectorConfig{Interface: "eth1", Profile: "custom", OUIFilter: "00:c0:17", PortFilter: 4000}
	f.s.reflectorRun = run
	saveInstallRequest(t, f.s)
	start := time.Now().Add(-reflectorIdleWindow)
	f.tick(start)
	f.tick(start.Add(reflectorIdleWindow))

	f.s.startReflectorAtBoot(t.Context())

	if len(f.starts) != 1 || !reflect.DeepEqual(f.lastRun, run) {
		t.Fatalf("started %+v (%d starts), want %+v", f.lastRun, len(f.starts), run)
	}
}

// Boot starts the reflector from an honoured marker and does not also
// autostart it; without a marker it autostarts as configured.
func TestStartReflectorAtBootHasOneStartPath(t *testing.T) {
	for _, tc := range []struct {
		name   string
		marker bool
		want   reflectorStart
	}{
		{name: "after an update", marker: true, want: reflectorStart{"eth1", "msn"}},
		{name: "plain boot", want: reflectorStart{"eth0", "netally"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPauseFixture(t)
			f.s.takeReflectorReleaseLocked()()
			f.fake.set(false, 0)
			f.s.reflectorConfig = ReflectorConfig{Profile: "netally", Interface: "eth0", Autostart: true}
			if tc.marker {
				marker := resumeMarker{
					UpdateID: "abc", From: version.GetVersion(), To: "999.0.0", PausedAt: time.Now(),
					Interface: "eth1", Profile: "msn",
				}
				if err := f.s.writeResumeMarker(marker); err != nil {
					t.Fatal(err)
				}
			}

			f.s.startReflectorAtBoot(t.Context())

			if len(f.starts) != 1 || f.starts[0] != tc.want {
				t.Fatalf("starts = %+v, want only %+v", f.starts, tc.want)
			}
		})
	}
}
