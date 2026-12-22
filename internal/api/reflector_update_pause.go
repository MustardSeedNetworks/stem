// SPDX-License-Identifier: BUSL-1.1

package api

// An update pauses an idle reflector (D-STEM-111, ADR-0012 amendment
// 2026-12-22). A reflector-only host holds the run lock all the time, so an
// install request would otherwise wait forever. When an install is pending,
// the checker shows a newer release, the reflector is the only hold and it
// has reflected nothing for reflectorIdleWindow, the daemon writes a resume
// marker and stops the reflector. Releasing the last hold raises the request
// again, so the root trigger installs. The daemon the install starts (or the
// old one a failed install restarts) starts the reflector from the marker;
// an install that restarts nothing is resumed in-process. A test run is
// never paused.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/services/reflector"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

const (
	// reflectorIdleWindow is how long a reflector must reflect nothing before
	// an update may pause it. A generator that pauses longer than this can
	// see one brief interruption; ADR-0012 accepts that because automatic
	// installs are opt-in.
	reflectorIdleWindow = 60 * time.Second

	// reflectorPauseTick is how often the daemon samples the reflector.
	reflectorPauseTick = 5 * time.Second

	// resumeMarkerFile records the reflector an update paused.
	resumeMarkerFile = "reflector-resume.json"

	// resumeMarkerMaxAge bounds how long after the pause a marker is
	// honoured. An install restarts the daemon within minutes; a marker
	// older than this is one a rollback restored from an old state copy.
	resumeMarkerMaxAge = 30 * time.Minute

	// pausedRequestTimeout is how long a paused reflector waits for the root
	// trigger to take the request. A trigger that never runs must not leave
	// the reflector down, so the daemon then drops the request and resumes.
	pausedRequestTimeout = 10 * time.Minute

	// updateIDBytes is the random part of an update ID: enough to tell one
	// pause from another in the log.
	updateIDBytes = 8

	// maxResumeMarkerBytes caps the marker read; a real one is a few hundred.
	maxResumeMarkerBytes = 4 << 10
)

// pausesReflectorForUpdates reports whether goos has a trigger that runs an
// install request as soon as it is written. Windows has only the daily task,
// so a pause there would leave the reflector down until the next day: a held
// update waits for a daily run that finds the reflector stopped.
func pausesReflectorForUpdates(goos string) bool { return goos != "windows" }

// resumeMarker is the reflector an update paused, consumed once.
type resumeMarker struct {
	UpdateID  string    `json:"updateId"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	PausedAt  time.Time `json:"pausedAt"`
	Interface string    `json:"interface"`
	Profile   string    `json:"profile"`
}

// honouredBy reports whether the daemon running version should start the
// reflector from m: the to-version or newer (the installer may resolve a
// newer release than the checker saw), or the from-version after a failed
// install rolled back, and only shortly after the pause.
func (m resumeMarker) honouredBy(running string, now time.Time) bool {
	age := now.Sub(m.PausedAt)
	if age < 0 || age > resumeMarkerMaxAge {
		return false
	}
	return running == m.From || !update.Newer(m.To, running)
}

// reflectorIdle tracks how long the running reflector has reflected nothing.
type reflectorIdle struct {
	exec    pausableReflector // the reflector sampled; a new one starts a new window
	packets uint64
	since   time.Time
}

// observe records one sample and returns how long the counter has stood
// still. A reflector that is not running has no idle time.
func (i *reflectorIdle) observe(exec pausableReflector, packets uint64, now time.Time) time.Duration {
	if exec == nil {
		*i = reflectorIdle{}
		return 0
	}
	if exec != i.exec || packets != i.packets {
		*i = reflectorIdle{exec: exec, packets: packets, since: now}
	}
	return now.Sub(i.since)
}

// pauseInputs is what the pause decision reads.
type pauseInputs struct {
	request  update.Request
	pending  bool
	newer    bool // the checker's last answer shows a newer release
	onlyHold bool // the running reflector is the run lock's only hold
	idleFor  time.Duration
}

func shouldPauseReflector(in pauseInputs) bool {
	return in.pending && in.request.Action == update.ActionInstall &&
		in.newer && in.onlyHold && in.idleFor >= reflectorIdleWindow
}

// reflectorPauser is the state of the pause worker. Only that goroutine
// touches it.
type reflectorPauser struct {
	idle    reflectorIdle
	paused  *resumeMarker
	dropped bool // the request timed out and the daemon took it
	// failedFor is the request whose pause could not write its marker, so
	// the failure is logged once rather than every tick.
	failedFor time.Time
}

// pausableReflector is what the pause needs of the running reflector.
type pausableReflector interface {
	IsRunning() bool
	Reflected() uint64
	Interface() string
	Stop()
}

// executorReflector is the dataplane reflector as the pause sees it.
type executorReflector struct{ *reflector.Executor }

func (e executorReflector) Reflected() uint64 { return e.GetStats().PacketsReflected }
func (e executorReflector) Interface() string { return e.Dataplane().Interface() }

// reflectorHooks replace the dataplane in tests, which have none: the
// running reflector the pause sees, and the start of a reflector no request
// asked for. Nil fields use the daemon's own.
type reflectorHooks struct {
	current func() pausableReflector
	start   func(iface, profile string, release func()) error
}

// currentReflectorLocked is the running reflector, or nil. Callers hold
// s.statsMu.
func (s *Server) currentReflectorLocked() pausableReflector {
	if s.reflectorHooks.current != nil {
		return s.reflectorHooks.current()
	}
	if s.reflectorExec == nil || !s.reflectorExec.IsRunning() {
		return nil
	}
	return executorReflector{s.reflectorExec}
}

// startUnrequestedReflector starts a reflector at boot or after a pause.
func (s *Server) startUnrequestedReflector(iface, profile string, release func()) error {
	if s.reflectorHooks.start != nil {
		return s.reflectorHooks.start(iface, profile, release)
	}
	return s.startDaemonReflector(iface, profile, release)
}

// reflectorSample is one look at the reflector.
type reflectorSample struct {
	exec     pausableReflector
	packets  uint64
	onlyHold bool
}

func (s *Server) sampleReflector() reflectorSample {
	s.statsMu.RLock()
	exec := s.currentReflectorLocked()
	held := s.reflectorRelease != nil
	s.statsMu.RUnlock()
	if exec == nil {
		return reflectorSample{}
	}
	return reflectorSample{exec: exec, packets: exec.Reflected(), onlyHold: held && s.runHoldCount() == 1}
}

// runReflectorUpdatePauser pauses an idle reflector for a pending install
// and resumes it when the install did not restart the daemon.
func (s *Server) runReflectorUpdatePauser(ctx context.Context) {
	ticker := time.NewTicker(reflectorPauseTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		s.reflectorPauseTick(s.sampleReflector(), time.Now())
	}
}

func (s *Server) reflectorPauseTick(sample reflectorSample, now time.Time) {
	if s.pauser.paused != nil {
		s.resumeAfterUpdate(now)
		return
	}
	idleFor := s.pauser.idle.observe(sample.exec, sample.packets, now)
	req, pending, err := update.PendingRequest(s.dataDir)
	if err != nil {
		logging.Warn("read the waiting update request", "event", "update.pause_failed", "error", err)
		return
	}
	// The checker keeps its last answer after updates are turned off. A request
	// left then is one the verb only drops, and so is an automatic install once
	// automatic updates are off.
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil || !settings.CallsOut() ||
		pending && req.Trigger == update.TriggerAutomatic && !settings.Automatic() {
		return
	}
	avail, checked := s.updates.Last()
	if !shouldPauseReflector(pauseInputs{
		request: req, pending: pending, newer: checked && avail.Available,
		onlyHold: sample.onlyHold, idleFor: idleFor,
	}) {
		return
	}
	id, err := newUpdateID()
	if err != nil {
		logging.Warn("name the update pause", "event", "update.pause_failed", "error", err)
		return
	}
	marker := resumeMarker{UpdateID: id, From: version.GetVersion(), To: avail.Latest, PausedAt: now}
	paused, err := s.pauseReflectorForUpdate(&marker, sample.packets)
	if err != nil && !req.RequestedAt.Equal(s.pauser.failedFor) {
		s.pauser.failedFor = req.RequestedAt
		logging.Warn("the reflector keeps running: its resume marker could not be written",
			"event", "update.pause_failed", "update_id", marker.UpdateID, "error", err)
	}
	if !paused {
		return
	}
	s.pauser.paused = &marker
	logging.Info("an update paused the idle reflector",
		"event", "update.reflector_paused", "update_id", marker.UpdateID,
		"from", marker.From, "to", marker.To, "interface", marker.Interface, "profile", marker.Profile)
}

// pauseReflectorForUpdate stops the reflector the way handleTestStop does,
// after checking again under the locks that it is still running, idle and
// the only hold. The marker is written before the hold is released: the
// release re-raises the request, and the install can restart the daemon at
// once. It reports whether it stopped the reflector.
func (s *Server) pauseReflectorForUpdate(marker *resumeMarker, packets uint64) (bool, error) {
	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()

	s.statsMu.Lock()
	exec := s.currentReflectorLocked()
	if exec == nil || s.reflectorRelease == nil || exec.Reflected() != packets || s.runHoldCount() != 1 {
		s.statsMu.Unlock()
		return false, nil
	}
	marker.Interface = exec.Interface()
	marker.Profile = s.reflectorProfile
	if err := s.writeResumeMarker(*marker); err != nil {
		s.statsMu.Unlock()
		return false, err
	}
	s.statsMu.Unlock()
	exec.Stop()
	s.statsMu.Lock()
	s.markStoppedLocked()
	s.takeReflectorReleaseLocked()()
	s.statsMu.Unlock()
	return true, nil
}

func (s *Server) runHoldCount() int {
	s.runHoldsMu.Lock()
	defer s.runHoldsMu.Unlock()
	return s.runHolds
}

// resumeAfterUpdate starts a paused reflector again once the install request
// is gone and the run lock is free. A held lock means the updater is
// installing: a successful install restarts the daemon, and the new one
// starts the reflector from the marker. Never retake the lock while the
// request waits, or the trigger finds it held. A run an operator starts
// meanwhile ends the pause: the request then waits for that run, as any
// other does, and the reflector is the operator's to start again.
func (s *Server) resumeAfterUpdate(now time.Time) {
	marker := *s.pauser.paused
	if s.runActive() {
		s.pauser = reflectorPauser{}
		if err := s.removeResumeMarker(); err != nil {
			logging.Warn("remove the reflector resume marker", "event", "update.resume_failed", "error", err)
		}
		logging.Info("a run started while the reflector was paused; it is not started again",
			"event", "update.reflector_resume_abandoned", "update_id", marker.UpdateID)
		return
	}
	_, pending, err := update.PendingRequest(s.dataDir)
	if err != nil {
		logging.Warn("read the waiting update request", "event", "update.resume_failed", "error", err)
		return
	}
	if pending {
		if now.Sub(marker.PausedAt) < pausedRequestTimeout {
			return
		}
		s.updateMu.Lock()
		_, _, err = update.TakeRequest(s.dataDir)
		s.updateMu.Unlock()
		if err != nil {
			logging.Warn("drop the update request nothing took", "event", "update.resume_failed", "error", err)
			return
		}
		s.pauser.dropped = true
	}
	release, err := s.holdRunLock()
	if errors.Is(err, update.ErrRunLockHeld) {
		return
	}
	if err != nil {
		logging.Error("the paused reflector could not take the run lock",
			"event", "update.resume_failed", "update_id", marker.UpdateID, "error", err)
		return
	}
	reason := "timeout"
	if !s.pauser.dropped {
		reason = s.lastUpdateOutcome()
	}
	s.pauser = reflectorPauser{}
	if err = s.removeResumeMarker(); err != nil {
		logging.Warn("remove the reflector resume marker", "event", "update.resume_failed", "error", err)
	}
	s.resumeReflector(marker, reason, release)
}

// lastUpdateOutcome names how the last install attempt ended, for the
// resumed event.
func (s *Server) lastUpdateOutcome() string {
	status, found, err := update.LoadStatus(s.dataDir)
	if err != nil || !found {
		return "unknown"
	}
	return string(status.Outcome)
}

func (s *Server) resumeReflector(marker resumeMarker, reason string, release func()) {
	if err := s.startUnrequestedReflector(marker.Interface, marker.Profile, release); err != nil {
		logging.Error("the reflector an update paused did not start again",
			"event", "update.resume_failed", "update_id", marker.UpdateID,
			"interface", marker.Interface, "profile", marker.Profile, "error", err)
		return
	}
	logging.Info("the reflector an update paused started again",
		"event", "update.reflector_resumed", "update_id", marker.UpdateID, "reason", reason,
		"interface", marker.Interface, "profile", marker.Profile)
}

// startReflectorAtBoot starts the reflector an update paused, when this
// daemon honours its marker, and otherwise autostarts it as configured. One
// start path only: a second would overwrite a running reflector's status.
func (s *Server) startReflectorAtBoot(ctx context.Context) {
	marker, ok := s.takeResumeMarker(version.GetVersion(), time.Now())
	if !ok {
		s.autostartReflector(ctx)
		return
	}
	s.withRunLock(ctx, "update.resume_failed", func(release func()) {
		// Read once the updater has let go, so it names this install.
		s.resumeReflector(marker, s.lastUpdateOutcome(), release)
	})
}

// takeResumeMarker reads and removes the marker. A marker this daemon does
// not honour is removed too, and logged: it is from another update, or a
// rollback restored it from an old state copy.
func (s *Server) takeResumeMarker(running string, now time.Time) (resumeMarker, bool) {
	marker, found, err := s.readResumeMarker()
	if found || err != nil {
		if rmErr := s.removeResumeMarker(); rmErr != nil {
			logging.Warn("remove the reflector resume marker", "event", "update.resume_failed", "error", rmErr)
		}
	}
	switch {
	case err != nil:
		logging.Warn("the reflector resume marker could not be read; it is ignored",
			"event", "update.resume_marker_stale", "error", err)
		return resumeMarker{}, false
	case !found:
		return resumeMarker{}, false
	case !marker.honouredBy(running, now):
		logging.Info("a reflector resume marker from another update is ignored",
			"event", "update.resume_marker_stale", "update_id", marker.UpdateID,
			"from", marker.From, "to", marker.To, "paused_at", marker.PausedAt, "running", running)
		return resumeMarker{}, false
	}
	return marker, true
}

func (s *Server) resumeMarkerPath() (string, error) {
	dir, err := filepath.Abs(s.dataDir)
	if err != nil {
		return "", err
	}
	if dir, err = securedir.Canonical(dir, s.stateTrust); err != nil {
		return "", err
	}
	return filepath.Join(dir, resumeMarkerFile), nil
}

func (s *Server) writeResumeMarker(marker resumeMarker) error {
	path, err := s.resumeMarkerPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(marker)
	if err != nil {
		return err
	}
	return securedir.WriteFile(path, data, s.stateTrust)
}

func (s *Server) readResumeMarker() (resumeMarker, bool, error) {
	path, err := s.resumeMarkerPath()
	if err != nil {
		return resumeMarker{}, false, err
	}
	file, err := securedir.OpenFile(path, os.O_RDONLY, s.stateTrust)
	if errors.Is(err, os.ErrNotExist) {
		return resumeMarker{}, false, nil
	}
	if err != nil {
		return resumeMarker{}, true, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxResumeMarkerBytes+1))
	if err != nil {
		return resumeMarker{}, true, err
	}
	if len(data) > maxResumeMarkerBytes {
		return resumeMarker{}, true, fmt.Errorf("%s is larger than %d bytes", resumeMarkerFile, maxResumeMarkerBytes)
	}
	var marker resumeMarker
	if err = json.Unmarshal(data, &marker); err != nil {
		return resumeMarker{}, true, fmt.Errorf("decode %s: %w", resumeMarkerFile, err)
	}
	return marker, true, nil
}

func (s *Server) removeResumeMarker() error {
	path, err := s.resumeMarkerPath()
	if err != nil {
		return err
	}
	if err = os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func newUpdateID() (string, error) {
	id := make([]byte, updateIDBytes)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	return hex.EncodeToString(id), nil
}
