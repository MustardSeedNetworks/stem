// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// The in-place update surface (ADR-0012). The daemon runs unprivileged and
// never installs: it saves the operator's two opt-ins, looks for a newer
// release while checking is on, and writes the install request a root-owned
// trigger hands to `stem update --scheduled`.

// newUpdateChecker is the daemon's look for a newer release, over the data
// directory the update verb reads. It makes no request while checking is off
// or before setupComplete reports the administrator set up.
func newUpdateChecker(dataDir string, setupComplete func() (bool, error)) (*update.Checker, error) {
	checker, err := update.NewChecker(updatepolicy.Product(), dataDir, version.GetVersion(), setupComplete)
	if err != nil {
		return nil, fmt.Errorf("update checker: %w", err)
	}
	checker.Log = logging.Get()
	return checker, nil
}

// handleUpdateState answers what the Settings notice shows.
func (s *Server) handleUpdateState(w http.ResponseWriter, r *http.Request) {
	s.writeUpdateState(w, r, http.StatusOK)
}

// handleUpdateSettings saves both opt-ins at once. Automatic needs Check.
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req UpdateSettingsRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) || !validateStruct(w, r, &req) {
		return
	}
	if *req.Automatic && !*req.Check {
		writeError(w, r, apierr.New(apierr.InvalidInput,
			"Installing updates automatically needs checking for updates on.",
			"Turn on checking for updates as well, or leave automatic installs off.").WithField("automatic"))
		return
	}

	s.updateMu.Lock()
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		s.updateMu.Unlock()
		writeError(w, r, updateFileUnreadable(err))
		return
	}
	previous := settings
	settings.Check, settings.Automatic = *req.Check, *req.Automatic
	err = update.SaveSettings(s.dataDir, settings)
	s.updateMu.Unlock()
	if err != nil {
		writeError(w, r, storageError(err, "The update settings"))
		return
	}
	claims, _ := s.extractClaims(r)
	logging.Info("update settings changed",
		"event", "update.settings_changed", "user", claims.Username,
		"check", settings.Check, "automatic", settings.Automatic,
		"previous_check", previous.Check, "previous_automatic", previous.Automatic,
		"source", settings.SourceSpec())
	s.writeUpdateState(w, r, http.StatusOK)
}

// handleUpdateCheck looks for a newer release now. A check that could not
// reach the source still answers 200: the failure is part of the state, shown
// in the notice like a failed periodic check.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		writeError(w, r, updateFileUnreadable(err))
		return
	}
	if !settings.Check {
		writeError(w, r, errUpdateCheckOff)
		return
	}
	if _, err = s.updates.Check(r.Context()); errors.Is(err, update.ErrCheckOff) {
		writeError(w, r, errUpdateCheckOff)
		return
	}
	s.writeUpdateState(w, r, http.StatusOK)
}

// handleUpdateInstall asks the root-owned update trigger to install the
// newest release. The request names no version: the verb resolves and
// verifies the newest release itself, so the service account can ask for an
// install but never choose what is installed.
func (s *Server) handleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	s.updateMu.Lock()
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		s.updateMu.Unlock()
		writeError(w, r, updateFileUnreadable(err))
		return
	}
	avail, checked := s.updates.Last()
	switch {
	case !settings.Check:
		s.updateMu.Unlock()
		writeError(w, r, errUpdateCheckOff)
		return
	case !checked || !avail.Available:
		s.updateMu.Unlock()
		writeError(w, r, apierr.New(apierr.Conflict, "No newer release is available to install.",
			"Check for updates first; Install appears once a newer release is found."))
		return
	}
	claims, _ := s.extractClaims(r)
	err = update.SaveRequest(s.dataDir, update.Request{RequestedAt: time.Now().UTC(), By: claims.Username})
	s.updateMu.Unlock()
	if err != nil {
		writeError(w, r, storageError(err, "The install request"))
		return
	}
	logging.Info("update requested",
		"event", "update.requested", "user", claims.Username,
		"running", avail.Running, "latest", avail.Latest, "run_active", s.runActive())
	s.writeUpdateState(w, r, http.StatusAccepted)
}

func (s *Server) writeUpdateState(w http.ResponseWriter, r *http.Request, status int) {
	state, err := s.updateState()
	if err != nil {
		writeError(w, r, err)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), status, state)
}

func (s *Server) updateState() (UpdateState, error) {
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	state := UpdateState{
		Settings: UpdateSettings{
			Check:     settings.Check,
			Automatic: settings.Automatic,
			Source:    settings.SourceSpec(),
		},
		RunActive: s.runActive(),
	}
	// The checker keeps its last answer until its next round; once checking
	// is off that answer is no longer the operator's to see.
	if avail, ok := s.updates.Last(); ok && settings.Check {
		state.Availability = &avail
	}
	attempt, attempted, err := update.LoadStatus(s.dataDir)
	if err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	if attempted {
		state.LastAttempt = &attempt
	}
	if _, state.RequestPending, err = update.PendingRequest(s.dataDir); err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	return state, nil
}

// holdRunLock takes one hold on the run lock for a test or reflector run.
// `stem update` refuses while any hold is out, so an update never replaces
// the binary under a run. Releasing the last hold raises a waiting install
// request again, so an Install pressed during a run happens once it ends.
func (s *Server) holdRunLock() (func(), error) {
	release, err := s.runGuard.Acquire()
	if err != nil {
		return nil, err
	}
	s.runHoldsMu.Lock()
	s.runHolds++
	s.runHoldsMu.Unlock()
	return sync.OnceFunc(func() {
		release()
		s.runHoldsMu.Lock()
		s.runHolds--
		last := s.runHolds == 0
		s.runHoldsMu.Unlock()
		if last {
			s.reraiseUpdateRequest()
		}
	}), nil
}

// runActive reports a test or reflector run holding the run lock: what makes
// an update wait.
func (s *Server) runActive() bool {
	s.runHoldsMu.Lock()
	defer s.runHoldsMu.Unlock()
	return s.runHolds > 0
}

// reraisedBy names the daemon in an install request it raises again once the
// run that held the update back has ended.
const reraisedBy = "stem (after the run ended)"

// reraiseUpdateRequest rewrites an install request that waited for the last
// run to end, so the root-owned trigger that watches the file runs the update
// now. The verb leaves a request in place while a run is active.
func (s *Server) reraiseUpdateRequest() {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	_, pending, err := update.PendingRequest(s.dataDir)
	if err != nil {
		logging.Warn("read the waiting update request", "event", "update.reraise_failed", "error", err)
		return
	}
	if !pending {
		return
	}
	req := update.Request{RequestedAt: time.Now().UTC(), By: reraisedBy}
	if err = update.SaveRequest(s.dataDir, req); err != nil {
		logging.Warn("raise the waiting update request again", "event", "update.reraise_failed", "error", err)
		return
	}
	logging.Info("the run ended; the waiting update installs now", "event", "update.requested", "user", reraisedBy)
}

var errUpdateCheckOff = apierr.New(apierr.Conflict, "Checking for updates is off.",
	"Turn on checking for updates in Settings > Updates.")

// updateFileUnreadable is an update file the daemon could not read.
func updateFileUnreadable(err error) error {
	if e := classify.Cause(err); e != nil {
		return e
	}
	return apierr.Wrap(
		fmt.Errorf("read the update files: %w", err),
		apierr.Internal,
		"The update settings or status could not be read.",
		"The service log names the file; deleting a damaged update.json restores the default (both opt-ins off).",
	)
}
