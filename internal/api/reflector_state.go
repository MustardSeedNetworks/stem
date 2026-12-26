// SPDX-License-Identifier: BUSL-1.1

package api

// Reflector state that outlives the process (#1166). The daemon owns the
// reflector now, so it has to remember what an operator configured and
// whether they asked for it at boot — that is what the hand-written
// `stem reflect` systemd unit used to encode.
//
// This is a file in the data directory, next to the licence and the daemon
// descriptor, rather than a database row: the daemon has no database, and
// adding SQLite to startup for one small record would buy a migration path
// and a new failure mode for nothing.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

const (
	// reflectorStateFile holds the persisted reflector configuration.
	reflectorStateFile = "reflector.json"

	// maxReflectorStateBytes caps the state file; a real one is a few hundred.
	maxReflectorStateBytes = 64 << 10
)

// reflectorStatePath returns the state file inside dataDir.
func reflectorStatePath(dataDir string) string {
	return filepath.Join(dataDir, reflectorStateFile)
}

// savedReflectorState is what the state file holds: the reflector
// configuration, and the role the daemon starts in.
type savedReflectorState struct {
	ReflectorConfig

	// Mode is the role an operator chose, empty until one has.
	Mode string `json:"mode,omitempty"`
}

func reflectorStateKind() storedfile.Kind { return storedfile.First(maxReflectorStateBytes) }

// Check refuses a role that this version does not have.
func (s savedReflectorState) Check() error {
	switch s.Mode {
	case "", modeTestMaster, modeReflector:
		return nil
	}
	return fmt.Errorf("unknown role %q", s.Mode)
}

// CheckReflectorSettings refuses the content of a reflector.json that the daemon refuses.
func CheckReflectorSettings(data []byte) error {
	_, err := storedfile.Decode[savedReflectorState](reflectorStateKind(), reflectorStateFile, data)
	return err
}

// persistReflectorState writes the current reflector configuration and role with save.
func (s *Server) persistReflectorState(save func(savedReflectorState) error) error {
	s.statsMu.RLock()
	state := savedReflectorState{ReflectorConfig: s.reflectorConfig, Mode: s.bootMode}
	s.statsMu.RUnlock()
	return save(state)
}

// saveReflectorState writes state, and adopts it only once it is on disk, so
// a failed save changes nothing. A file that Stem refused stays as it is.
// Callers hold reflectorMu.
func (s *Server) saveReflectorState(state savedReflectorState) error {
	err := storedfile.Write(reflectorStateKind(), reflectorStatePath(s.dataDir), state, s.stateTrust)
	if err != nil {
		return fmt.Errorf("write reflector state: %w", err)
	}
	s.adoptReflectorState(state)
	return nil
}

func (s *Server) adoptReflectorState(state savedReflectorState) {
	s.statsMu.Lock()
	s.reflectorConfig = state.ReflectorConfig
	s.bootMode = state.Mode
	s.statsMu.Unlock()
}

// replaceReflectorState writes the settings a person entered as a whole. A file that Stem
// refused is kept beside the new one, and the reflector can start again.
func (s *Server) replaceReflectorState(state savedReflectorState) error {
	err := storedfile.Replace(reflectorStateKind(), reflectorStatePath(s.dataDir), state, s.stateTrust)
	if err != nil {
		return fmt.Errorf("write reflector state: %w", err)
	}
	s.statsMu.Lock()
	s.stateRefused = nil
	s.statsMu.Unlock()
	return nil
}

// loadReflectorState restores a previously persisted configuration and role. A file
// that is absent is a fresh install, not a failure. A file that cannot be
// read is reported and the defaults are left alone: a daemon must not infer
// "bring a dataplane up on some interface" from a damaged file.
func (s *Server) loadReflectorState() error {
	path := reflectorStatePath(s.dataDir)
	state, err := storedfile.Read[savedReflectorState](reflectorStateKind(), path, s.stateTrust)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read reflector state: %w", err)
	}

	// A build with no dataplane cannot adopt the Reflector role, so it stays
	// in Test Master, as the mode endpoint would keep it.
	available, _ := s.dataplaneAvailable()

	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if state.Mode == modeReflector && available {
		s.mode = modeReflector
	}
	s.reflectorConfig = state.ReflectorConfig
	s.bootMode = state.Mode
	return nil
}

// autostartReflector brings the reflector up at boot when an operator asked
// for it, unless the role chosen since is Test Master. A failure is logged,
// not fatal: the daemon's API and UI must come up so the operator can see why
// the reflector did not.
//
// `stem update` holds the run lock through the restart it causes, so the
// daemon it just started can find the lock held. The reflector then comes up
// once the update lets go, and the API serves meanwhile: the update's health
// check reads it.
func (s *Server) autostartReflector(ctx context.Context) {
	cfg, starts := s.startAtBoot()
	if !starts {
		return
	}

	s.withRunLock(ctx, "reflector.autostart.failed", func(release func()) {
		if err := s.startUnrequestedReflector(cfg, release); err != nil {
			logging.Error("reflector autostart failed",
				"event", "reflector.autostart.failed",
				"interface", cfg.Interface, "profile", cfg.Profile, "error", err)
			return
		}
		logging.Info("reflector started at boot",
			"event", "reflector.autostart", "interface", cfg.Interface, "profile", cfg.Profile)
	})
}

// startAtBoot is the saved settings and whether the reflector starts with the daemon.
func (s *Server) startAtBoot() (ReflectorConfig, bool) {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	return s.reflectorConfig, s.reflectorConfig.shouldAutostart() && s.bootMode != modeTestMaster
}

// runLockRetry is how often a waiting start asks for the run lock again.
// An update holds it for tens of seconds, so a second's delay is noise.
const runLockRetry = time.Second

// withRunLock runs start with a hold on the run lock. A lock the update
// holds is waited for in the background, so the API serves meanwhile: the
// update's health check reads it. failEvent names the log event of a lock
// that cannot be taken at all.
func (s *Server) withRunLock(ctx context.Context, failEvent string, start func(release func())) {
	release, err := s.holdRunLock()
	switch {
	case errors.Is(err, update.ErrRunLockHeld):
		logging.Info("the reflector waits for the update being installed",
			"event", "reflector.autostart.waiting")
		go s.waitForRunLock(ctx, failEvent, start)
	case err != nil:
		logging.Error("the reflector could not take the run lock", "event", failEvent, "error", err)
	default:
		start(release)
	}
}

func (s *Server) waitForRunLock(ctx context.Context, failEvent string, start func(release func())) {
	ticker := time.NewTicker(runLockRetry)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		release, err := s.holdRunLock()
		if errors.Is(err, update.ErrRunLockHeld) {
			continue
		}
		if err != nil {
			logging.Error("the reflector could not take the run lock", "event", failEvent, "error", err)
			return
		}
		start(release)
		return
	}
}

// startDaemonReflector starts a reflector no request asked for: at boot, or
// after an update paused it. A failure is left in the run state for the UI.
func (s *Server) startDaemonReflector(run ReflectorConfig, release func()) error {
	if _, err := s.beginTestRun(testTypeReflect, "reflector"); err != nil {
		release()
		return err
	}
	s.attributeRun(run.Interface, requester{})
	if err := s.executeReflector(run, release); err != nil {
		s.statsMu.Lock()
		s.testStatus = statusError
		s.testError = classifyRunFailure(err)
		s.currentTest = ""
		s.currentRunID = ""
		s.statsMu.Unlock()
		return err
	}
	return nil
}

// initStateFromDataDir prepares the per-daemon state that depends on the
// data directory: what an operator configured before the last restart, and
// the run-ID segment identifying this daemon lifetime.
//
// A reflector state file that cannot be read is reported and the defaults
// stand — a damaged file must not stop the daemon serving, and must not be
// read as "bring a dataplane up on some interface". The daemon is not ready
// until the settings are saved again, or a reflector that stopped reflecting
// would look healthy. A run instance that cannot be generated is fatal:
// without it run IDs would repeat.
func (s *Server) initStateFromDataDir() error {
	runs, err := openRuns(s.dataDir, s.stateTrust)
	if err != nil {
		return err
	}
	s.runs = runs
	s.devices = openDevices(s.dataDir, s.stateTrust)
	if s.campaigns, err = openCampaigns(s.dataDir, s.stateTrust); err != nil {
		return err
	}
	if s.apiTokens, err = openAPITokens(s.dataDir, s.stateTrust); err != nil {
		return err
	}
	if stateErr := s.loadReflectorState(); stateErr != nil {
		s.reportUnreadableState(stateErr)
	}

	instanceID, err := newRunInstanceID()
	if err != nil {
		return err
	}
	s.runInstanceID = instanceID
	s.initPairing()
	s.removeLeftoverPairings()
	return nil
}

// reportUnreadableState says which file stopped the reflector and why, in the
// log, in the run state the UI and `stem status` show, and through readiness.
func (s *Server) reportUnreadableState(cause error) {
	path := reflectorStatePath(s.dataDir)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	logging.Error("the reflector settings cannot be read, so the reflector is not started",
		"event", "reflector.state.unusable", "path", path, "error", cause)

	refused := &failureError{failure: settingsFailure(path, cause), cause: cause.Error()}
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	s.stateRefused = refused
	s.testStatus = statusError
	s.testError = failed(refused.failure)
}

func settingsFailure(path string, cause error) i18n.Failure {
	switch {
	case storedfile.Later(cause):
		return i18n.LaterSettings(path)
	case storedfile.Damaged(cause):
		return i18n.DamagedSettings(path)
	}
	if pathErr, ok := errors.AsType[*os.PathError](cause); ok {
		cause = pathErr.Err
	}
	return i18n.CannotReadSettings(path, cause.Error())
}

// checkSettingsFile is [Server.refusedSettings] for a change of the settings: the file may
// have become another since the daemon started.
func (s *Server) checkSettingsFile() error {
	if refused := s.refusedSettings(); refused != nil {
		return refused
	}
	path := reflectorStatePath(s.dataDir)
	_, err := storedfile.Read[savedReflectorState](reflectorStateKind(), path, s.stateTrust)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	logging.Error("the file of the reflector settings changed and cannot be used",
		"event", "reflector.state.unusable", "path", path, "error", err)
	s.statsMu.Lock()
	s.stateRefused = &failureError{failure: settingsFailure(path, err), cause: err.Error()}
	s.statsMu.Unlock()
	return s.refusedSettings()
}

// refusedSettings is why no reflector starts: Stem could not read the settings, and the
// defaults may answer what they kept out. It is nil when they were read.
func (s *Server) refusedSettings() error {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	if s.stateRefused == nil {
		return nil
	}
	return s.stateRefused
}
