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
		Action: update.ActionInstall, Trigger: update.TriggerRequest,
		RequestedAt: time.Now().UTC(), By: claims.Username,
	})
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

// requestUpdateLocked saves an administrator's request, unless one waits
// already, which it would replace, or nothing would take it, and starts the
// updater on it. While a run is
// active an install is not started: the updater would only leave the request in
// place, and the end of the run starts it. Callers hold s.updateMu, so a run
// that ends meanwhile finds the request.
func (s *Server) requestUpdateLocked(ctx context.Context, req update.Request) error {
	switch _, waiting, err := update.PendingRequest(s.dataDir); {
	case err != nil:
		return updateFileUnreadable(err)
	case waiting:
		return errUpdateRequested
	}
	s.startFailure = failedStart{}
	if err := s.starter.Check(context.WithoutCancel(ctx)); err != nil {
		return updaterDown(err)
	}
	if err := update.SaveRequest(s.dataDir, req); err != nil {
		return err
	}
	if s.runActive() {
		return nil
	}
	return s.startUpdateLocked(ctx)
}

// startUpdateLocked starts the updater on the saved request. If it cannot, it
// withdraws the request: one left behind would install by surprise at the daily
// run, or hold a paused reflector down. Callers hold s.updateMu.
func (s *Server) startUpdateLocked(ctx context.Context) error {
	// A browser that goes away must not stop the start halfway.
	err := s.starter.Start(context.WithoutCancel(ctx))
	if err == nil {
		return nil
	}
	failed := time.Now()
	if withdrawn, answer := s.withdrawRequestLocked(err); answer != nil || !withdrawn {
		return answer
	}
	if down, ok := errors.AsType[*update.StarterError](err); ok {
		s.startFailure = failedStart{down: down, at: failed}
	}
	return updaterDown(err)
}

// withdrawRequestLocked takes back the request whose updater did not start. The
// updater may have it after all, and then the update is under way. Callers hold
// s.updateMu.
func (s *Server) withdrawRequestLocked(cause error) (bool, error) {
	_, withdrawn, err := update.TakeRequest(s.dataDir)
	switch {
	case err != nil:
		err = errors.Join(cause, fmt.Errorf("withdraw the update request: %w", err))
		logging.Error("the updater did not start", "event", "update.trigger_failed", "error", err)
		return false, apierr.Wrap(err, apierr.Internal,
			"The updater could not be started, and the request could not be withdrawn.",
			"The updater's daily run may still take it. The service log says why it could not be withdrawn.")
	case !withdrawn:
		logging.Warn("the start of the updater failed, but it has the request",
			"event", "update.start_unclear", "error", cause)
	}
	return withdrawn, nil
}

// updateStarter has the host's updater take the request in the data directory. Both
// methods fail with a [*update.StarterError] if it would not, or did not.
// *[update.Starter] is the daemon's.
type updateStarter interface {
	Check(ctx context.Context) error
	Start(ctx context.Context) error
}

// failedStart is why the updater did not start, and when.
type failedStart struct {
	down *update.StarterError
	at   time.Time
}

// updaterDown words why the updater does not take a request. The page has its own
// texts for UpdateState.Updater; these are for who calls the API.
func updaterDown(err error) error {
	logging.Error("the updater does not start", "event", "update.trigger_failed", "error", err)
	down, ok := errors.AsType[*update.StarterError](err)
	if !ok {
		return apierr.Wrap(err, apierr.Internal,
			"The updater could not be started. Nothing was changed.", "The service log says why.")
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

// updaterState is why the updater would not take a request now, or did not start on
// the last one and has made no attempt since. The host can be slow to answer, so it
// is asked without updateMu.
func (s *Server) updaterState(ctx context.Context, last update.Status) *UpdaterDown {
	down, ok := errors.AsType[*update.StarterError](s.starter.Check(ctx))
	if !ok {
		s.updateMu.Lock()
		if !last.At.After(s.startFailure.at) {
			down = s.startFailure.down
		}
		s.updateMu.Unlock()
	}
	if down == nil {
		return nil
	}
	return &UpdaterDown{
		State: string(down.State), Name: down.Name, Fix: down.Fix, Log: down.Log, Shell: string(down.Shell),
	}
}

// dropExpiredRollback ends a rollback that nothing on the host took. Only the
// daemon can say so then, and the page would call it requested for good.
func (s *Server) dropExpiredRollback() error {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	err := update.DropExpiredRollback(s.dataDir, version.GetVersion())
	if errors.Is(err, update.ErrRollbackRefused) {
		logging.Warn("a rollback was not started in time, and does not wait",
			"event", "update.rollback_refused", "reason", err)
		return nil
	}
	return err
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
		writeError(w, r, storageError(err, "The rollback request"))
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
		Action: update.ActionRollback, Trigger: update.TriggerRequest,
		RequestedAt: time.Now().UTC(), By: by, Version: point.Version,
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
	if err := s.dropExpiredRollback(); err != nil {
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
		state.CutShort = attempt.CutShort(time.Now())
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
			s.reraiseUpdateRequest(reraisedBy)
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

// reraisedBy names the daemon in the log of a request it raises again once the
// run that held the update back has ended.
const reraisedBy = "stem (after the run ended)"

// reraiseUpdateRequest raises an install that waited for the last run to end, or
// for Stem to start again, so the root-owned trigger that watches the file runs
// it now. The verb leaves it in place while a run is active. A rollback never
// waits: roots drops it and records that as the last attempt.
func (s *Server) reraiseUpdateRequest(by string) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	waiting, raised, err := update.RaiseRequest(s.dataDir, version.GetVersion())
	switch {
	case errors.Is(err, update.ErrRollbackRefused):
		logging.Warn("a rollback was refused and does not wait", "event", "update.rollback_refused", "reason", err)
		return
	case err != nil:
		logging.Warn("raise the waiting update request again", "event", "update.reraise_failed", "error", err)
		return
	case !raised:
		return
	}
	logging.Info("the waiting update request is raised again and runs now",
		"event", "update.requested", "user", by, "action", waiting.Action, "trigger", waiting.Trigger)
	ctx := context.Background()
	if err = s.starter.Check(ctx); err == nil {
		err = s.starter.Start(ctx)
	}
	if err != nil {
		s.withdrawWaitingLocked(err)
	}
}

// withdrawWaitingLocked takes back a waiting install whose updater does not start.
// Nobody waits for an answer here, so Settings shows it as the last attempt.
// Callers hold s.updateMu.
func (s *Server) withdrawWaitingLocked(cause error) {
	withdrawn, err := s.withdrawRequestLocked(cause)
	if err == nil && !withdrawn {
		return
	}
	// The cause can hold what the system printed, which is for the log.
	reason := "The updater does not start. The service log says why."
	if down, ok := errors.AsType[*update.StarterError](cause); ok {
		reason = fmt.Sprintf("The updater does not start: %s is %s.", down.Name, down.State)
	}
	if err != nil {
		reason += " The request could not be withdrawn, so the updater's daily run may still take it."
	} else {
		logging.Error("the updater did not start; the request is withdrawn",
			"event", "update.trigger_failed", "error", cause)
	}
	if err = update.SaveStatus(s.dataDir, update.Status{
		At: time.Now().UTC(), Outcome: update.OutcomeFailed, From: version.GetVersion(), Error: reason,
	}); err != nil {
		logging.Warn("save the failed update attempt", "event", "update.status_not_saved", "error", err)
	}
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
