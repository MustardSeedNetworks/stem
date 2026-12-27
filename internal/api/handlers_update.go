// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"
	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// The in-place update surface (ADR-0012). The daemon runs unprivileged and
// never installs: it saves the operator's update mode, looks for a newer
// release while updates are on, shows its changelog, and writes the install
// or rollback request a root-owned trigger hands to `stem update --scheduled`.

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

// handleUpdateSettings saves the update mode. A settings file the daemon
// cannot read is replaced rather than refused: saving is how an operator
// repairs it, and only its source is lost.
func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req UpdateSettingsRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) || !validateStruct(w, r, &req) {
		return
	}

	s.updateMu.Lock()
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		logging.Warn("the unreadable update settings are replaced", "event", "update.settings_replaced", "error", err)
		settings = update.Settings{Mode: update.ModeOff, Source: ""}
	}
	previous := settings.Mode
	settings.Mode = req.Mode
	err = update.SaveSettings(s.dataDir, settings)
	s.updateMu.Unlock()
	if err != nil {
		writeError(w, r, storageError(err, "The update settings"))
		return
	}
	claims, _ := s.extractClaims(r)
	logging.Info("update settings changed",
		"event", "update.settings_changed", "user", claims.Username,
		"mode", settings.Mode, "previous_mode", previous, "source", settings.ShownSource())
	s.writeUpdateState(w, r, http.StatusOK)
}

// handleUpdateCheck looks for a newer release now. A check that could not
// reach the source still answers 200: the failure is part of the state, shown
// in the notice like a failed periodic check.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		writeError(w, r, updateSettingsUnreadable(err))
		return
	}
	if !settings.CallsOut() {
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
		writeError(w, r, updateSettingsUnreadable(err))
		return
	}
	avail, checked := s.updates.Last()
	switch {
	case !settings.CallsOut():
		s.updateMu.Unlock()
		writeError(w, r, errUpdateCheckOff)
		return
	case !checked || !avail.Available:
		s.updateMu.Unlock()
		writeError(w, r, errNoNewerRelease)
		return
	}
	claims, _ := s.extractClaims(r)
	err = s.requestUpdateLocked(r.Context(), update.Request{
		Action: update.ActionInstall, By: claims.Username,
	})
	s.updateMu.Unlock()
	if err != nil {
		writeError(w, r, storageError(err, "The update request"))
		return
	}
	logging.Info("update requested",
		"event", "update.requested", "user", claims.Username,
		"running", avail.Running, "latest", avail.Latest, "run_active", s.runActive())
	s.writeUpdateState(w, r, http.StatusAccepted)
}

// requestUpdateLocked leaves an administrator's request for the updater and starts
// it. While a run is active an install is not started: the updater would only leave
// the request in place, and the end of the run starts it. Callers hold s.updateMu,
// so a run that ends meanwhile finds the request.
func (s *Server) requestUpdateLocked(ctx context.Context, req update.Request) error {
	err := s.requests.Save(ctx, req)
	if err == nil && !s.runActive() {
		err = s.requests.Start(ctx)
	}
	return updateRequestRefusal(err)
}

// updateRequestRefusal words why an update request was not taken. The page has its
// own texts for UpdateState.Updater; these are for who calls the API.
func updateRequestRefusal(err error) error {
	switch {
	case errors.Is(err, update.ErrRequestWaiting):
		return errUpdateRequested
	case errors.Is(err, update.ErrRequestKept):
		return apierr.Wrap(err, apierr.Internal,
			"The updater could not be started, and the request could not be withdrawn.",
			"The updater's daily run may still take it. The service log says why it could not be withdrawn.")
	}
	down, ok := errors.AsType[*update.StarterError](err)
	if !ok {
		return err
	}
	var message, hint string
	switch down.State {
	case update.StarterMissing:
		message = "The updater is missing on this computer (%s). Nothing was changed."
		hint = "Install the newest Stem package again on this computer."
	case update.StarterOff:
		message = "The updater is switched off on this computer (%s). Nothing was changed."
		hint = "To switch it on, run on this computer as administrator: " + down.Fix
	case update.StarterFailed:
		message = "The updater did not start on this computer (%s). Nothing was changed."
		hint = "To see why, run on this computer as administrator: " + down.Log + " Then start it again: " + down.Fix
	}
	return apierr.Wrap(err, apierr.Conflict, fmt.Sprintf(message, down.Name), hint)
}

// updaterState is what the page shows while the updater would not take a request.
func (s *Server) updaterState(ctx context.Context, last update.Status) *UpdaterDown {
	down := s.requests.Down(ctx, last)
	if down == nil {
		return nil
	}
	return &UpdaterDown{
		State: string(down.State), Name: down.Name, Fix: down.Fix, Log: down.Log, Shell: string(down.Shell),
	}
}

// dropExpiredRollback ends a rollback that nothing on the host took. Only the
// daemon can say so then, and the page would call it requested for good. The page
// does not wait for a request that is being started: that one has not expired.
func (s *Server) dropExpiredRollback(ctx context.Context) error {
	if !s.updateMu.TryLock() {
		return nil
	}
	defer s.updateMu.Unlock()
	return s.requests.DropExpiredRollback(ctx)
}

// handleUpdateRollback asks the root-owned update trigger to restore the
// release, and the state, from before the last update. The verb restores
// only the rollback point it kept itself, and only if that is the version the
// administrator was shown. It calls out nowhere, so it does not need updates on.
// It never waits for a run, which would discard what the run saved.
func (s *Server) handleUpdateRollback(w http.ResponseWriter, r *http.Request) {
	var req UpdateRollbackRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) || !validateStruct(w, r, &req) {
		return
	}
	claims, _ := s.extractClaims(r)
	point, err := s.requestRollback(r.Context(), req.Version, claims.Username)
	if err != nil {
		writeError(w, r, storageError(err, "The update request"))
		return
	}
	logging.Info("update rollback requested",
		"event", "update.rollback_requested", "user", claims.Username,
		"running", point.ReplacedBy, "restores", point.Version, "since", point.At)
	s.writeUpdateState(w, r, http.StatusAccepted)
}

func (s *Server) requestRollback(ctx context.Context, shown, by string) (update.RollbackPoint, error) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	point, found, err := update.LoadRollbackPoint(s.dataDir, version.GetVersion())
	switch {
	case err != nil:
		return point, updateFileUnreadable(err)
	case !found:
		return point, errNoRollbackPoint
	case point.Version != shown:
		return point, errRollbackPointChanged
	case s.sampleReflector().exec != nil:
		return point, errRollbackReflectorRunning
	case s.runActive():
		return point, errRollbackRunActive
	}
	return point, s.requestUpdateLocked(ctx, update.Request{
		Action: update.ActionRollback, By: by, Version: point.Version,
	})
}

// handleUpdateChangelog answers the release notes of the newer release the
// last check found. The target is always that release, never the caller's
// choice, and a fetched changelog is kept per target: the unauthenticated
// GitHub API allows 60 requests an hour per address.
func (s *Server) handleUpdateChangelog(w http.ResponseWriter, r *http.Request) {
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		writeError(w, r, updateSettingsUnreadable(err))
		return
	}
	if !settings.CallsOut() {
		writeError(w, r, errUpdateCheckOff)
		return
	}
	avail, checked := s.updates.Last()
	if !checked || !avail.Available || avail.Latest == "" {
		writeError(w, r, errNoNewerRelease)
		return
	}

	s.changelogMu.Lock()
	defer s.changelogMu.Unlock()
	if s.changelog.Target != avail.Latest {
		fetched, fetchErr := s.fetchChangelog(r, avail)
		if fetchErr != nil {
			writeError(w, r, fetchErr)
			return
		}
		s.changelog = fetched
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, s.changelog)
}

func (s *Server) fetchChangelog(r *http.Request, avail update.Availability) (UpdateChangelog, error) {
	changelog := UpdateChangelog{Target: avail.Latest, Notes: []release.Notes{}, NotesURL: avail.NotesURL}
	notes, err := s.updates.Changelog(r.Context(), avail.Latest)
	switch {
	case err == nil:
		changelog.Notes = notes
	case errors.Is(err, release.ErrNoNotes):
	case errors.Is(err, update.ErrCheckOff):
		return UpdateChangelog{}, errUpdateCheckOff
	case errors.Is(err, update.ErrNotNewer):
		return UpdateChangelog{}, errNoNewerRelease
	default:
		return UpdateChangelog{}, apierr.Wrap(fmt.Errorf("fetch the release notes: %w", err), apierr.Unreachable,
			"The release notes could not be fetched.",
			"Check that this host can reach the release source, then open Settings > Updates again.")
	}
	return changelog, nil
}

func (s *Server) writeUpdateState(w http.ResponseWriter, r *http.Request, status int) {
	state, err := s.updateState(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), status, state)
}

func (s *Server) updateState(ctx context.Context) (UpdateState, error) {
	if err := s.dropExpiredRollback(ctx); err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	settings, err := update.LoadSettings(s.dataDir)
	var mode *update.Mode
	switch {
	case err == nil:
		mode = &settings.Mode
	case settingsRefused(err):
		// The state still loads, with no mode: the notice asks for one, and
		// choosing it replaces the file. Nothing calls out meanwhile.
		logging.Warn("the update settings were refused; a mode must be chosen again",
			"event", "update.settings_refused", "error", err)
		settings = update.DefaultSettings()
	default:
		return UpdateState{}, updateFileUnreadable(err)
	}
	state := UpdateState{
		Settings:      UpdateSettings{Mode: mode, Source: settings.ShownSource()},
		Availability:  nil,
		LastAttempt:   nil,
		Rollback:      nil,
		Undone:        nil,
		PendingAction: nil,
		RunActive:     s.runActive(),
		WaitingFor:    nil,
		Updater:       nil,
	}
	// The checker keeps its last answer until its next round; once updates
	// are off that answer is no longer the operator's to see.
	if avail, ok := s.updates.Last(); ok && mode != nil && settings.CallsOut() {
		state.Availability = &avail
	}
	if state.Undone, err = undoneUpdate(s.dataDir, mode != nil && settings.CallsOut()); err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	point, found, err := update.LoadRollbackPoint(s.dataDir, version.GetVersion())
	if err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	if found {
		state.Rollback = &point
	}
	attempt, attempted, err := update.LoadStatus(s.dataDir)
	if err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	state.Updater = s.updaterState(ctx, attempt)
	if attempted {
		state.LastAttempt = &attempt
		if _, state.Waiting = attempt.Waiting(); !state.Waiting {
			state.CutShort = attempt.CutShort(time.Now())
		}
	}
	pending, found, err := update.PendingRequest(s.dataDir)
	if err != nil {
		return UpdateState{}, updateFileUnreadable(err)
	}
	if found {
		state.PendingAction = &pending.Action
	}
	state.WaitingFor = s.updateWait(pending, found, state.Availability)
	return state, nil
}

func undoneUpdate(dataDir string, updatesOn bool) (*UndoneUpdate, error) {
	undone, found, err := update.LoadUndoneUpdate(dataDir, version.GetVersion())
	if err != nil || !found {
		return nil, err
	}
	out := &UndoneUpdate{
		Version: undone.Version, At: undone.At, Cause: string(undone.Cause),
		Held: updatesOn && undone.Held(time.Now()), Until: nil, Room: undone.Room,
	}
	if updatesOn && !undone.Until.IsZero() {
		out.Until = &undone.Until
	}
	return out, nil
}

// handleUpdateUndoneLog answers what the undone release logged last. No
// redaction is certain, so the route is for who may install: the signed-in
// administrator, never an API token.
func (s *Server) handleUpdateUndoneLog(w http.ResponseWriter, r *http.Request) {
	lines, err := update.LoadUndoneLog(s.dataDir, version.GetVersion())
	if err != nil {
		writeError(w, r, updateFileUnreadable(err))
		return
	}
	if lines == nil {
		lines = []string{}
	}
	w.Header().Set("Cache-Control", "no-store")
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, UpdateUndoneLog{Lines: lines})
}

// updateWait names what a pending install waits for when the reflector holds
// it back. Only a newer release is worth waiting for.
func (s *Server) updateWait(pending update.Request, found bool, avail *update.Availability) *UpdateWait {
	if !found || pending.Action != update.ActionInstall || avail == nil || !avail.Available {
		return nil
	}
	s.statsMu.RLock()
	held := s.reflectorRelease != nil
	s.statsMu.RUnlock()
	if !held {
		return nil
	}
	wait := waitReflectorInUse
	return &wait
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
		if last {
			s.runsFreeSince = time.Now()
		}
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

// reraiseUpdateRequest raises an install that waited for the last run to end, or
// for Stem to start again. The verb leaves it in place while a run is active.
func (s *Server) reraiseUpdateRequest() {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	s.requests.Raise(context.Background())
}

var errUpdateCheckOff = apierr.New(apierr.Conflict, "Updates are off.",
	"Choose Check and notify, or Install automatically, in Settings > Updates.")

var errNoNewerRelease = apierr.New(apierr.Conflict, "No newer release is available.",
	"Check for updates first; Install and the release notes appear once a newer release is found.")

var errUpdateRequested = apierr.New(apierr.Conflict, "An update or roll back is already waiting.",
	"Settings > Updates shows how it went once it has run. Then ask again.")

var errRollbackPointChanged = apierr.New(apierr.Conflict, "Another update has run since this page was loaded.",
	"Reload the page to see which version Stem can roll back to now.")

var errRollbackReflectorRunning = apierr.New(apierr.Conflict, "The reflector is running. Stop the reflector first.",
	"Choose Stop Reflector on the Reflector page, or press Ctrl+C where `stem reflect` runs. Then roll back.")

var errRollbackRunActive = apierr.New(apierr.Conflict, "A run is active.",
	"Wait until it ends, or stop it. Then roll back.")

var errNoRollbackPoint = apierr.New(apierr.Conflict, "There is no update to roll back.",
	"Roll back is offered after an update this host installed.")

var errUpdateSettingsRefused = apierr.New(apierr.Precondition,
	"The update settings need to be chosen again.",
	"The saved settings are not valid, so nothing calls out. "+
		"Choose a mode in Settings > Updates, or run `stem update --mode off|check|automatic`; either replaces the file.")

// settingsRefused reports whether the settings file was read but refused for
// its content (an unknown field, an empty or unknown mode),
// rather than not read at all. roots types only the mode error, so anything
// the OS did not cause counts as the content.
func settingsRefused(err error) bool {
	return errors.Is(err, update.ErrMode) || classify.Cause(err) == nil
}

// updateSettingsUnreadable is an update settings file the daemon could not use.
func updateSettingsUnreadable(err error) error {
	if settingsRefused(err) {
		return apierr.Wrap(err, apierr.Precondition, errUpdateSettingsRefused.Message, errUpdateSettingsRefused.Hint)
	}
	return updateFileUnreadable(err)
}

// updateFileUnreadable is an update file the daemon could not read.
func updateFileUnreadable(err error) error {
	if e := classify.Cause(err); e != nil {
		return e
	}
	return apierr.Wrap(
		fmt.Errorf("read the update files: %w", err),
		apierr.Internal,
		"The update settings or status could not be read.",
		"The service log names the file. Choose an update mode in Settings > Updates or run "+
			"`stem update --mode check` (or off) to rewrite update.json; deleting it restores the default, check and notify.",
	)
}
