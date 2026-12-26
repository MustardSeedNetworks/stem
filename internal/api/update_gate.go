// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

var errUpdateWaits = apierr.New(apierr.Conflict, "An update is waiting to be installed, so nothing new can start.",
	"It is installed once no test and no reflector is running. Try again when Stem has restarted, "+
		"or in 10 minutes. Settings > Updates shows the update.")

// initUpdates prepares the in-place update surface over dataDir (ADR-0012).
func (s *Server) initUpdates(creds credentials) error {
	s.runGuard = update.NewRunGuard(s.dataDir)
	s.stateTrust = creds.trust
	s.runsFreeSince = time.Now()
	s.linkSpeeds = linkspeed.NewStore(s.dataDir, s.stateTrust)
	s.requests = update.NewRequests(s.dataDir, version.GetVersion(),
		update.NewStarter(updatepolicy.Product(), logging.Get()), logging.Get())
	updates, err := newUpdateChecker(s.dataDir, creds.manager.Claimed)
	s.updates = updates
	return err
}

// updateWaits reports whether an update waits for the runs to end. Nothing new
// starts then, so that one run after the other cannot hold it back. A request
// that nothing takes within [pausedRequestTimeout] is dropped: a trigger that
// never runs must not keep Stem from testing.
func (s *Server) updateWaits() bool {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	request, found, err := update.PendingRequest(s.dataDir)
	if err != nil {
		logging.Warn("read the waiting update request", "event", "update.wait_unknown", "error", err)
		return false
	}
	if !found || !s.installable(request) {
		return false
	}
	s.noticeRequestLocked(request)
	if !s.nothingTakesLocked() {
		return true
	}
	if err = s.dropRequestLocked(request); err != nil {
		logging.Warn("drop the update request nothing took", "event", "update.request_drop_failed", "error", err)
	}
	return false
}

// noticedRequest is a waiting request and when Stem first saw it. The time in
// the request does not say how long it has waited: the clock may have been set
// since.
type noticedRequest struct {
	request update.Request
	at      time.Time
}

// noticeRequestLocked notes when request was first seen. One that was raised
// again counts as new. Callers hold s.updateMu.
func (s *Server) noticeRequestLocked(request update.Request) {
	seen := s.noticed.request
	if s.noticed.at.IsZero() || !seen.RequestedAt.Equal(request.RequestedAt) ||
		seen.Action != request.Action || seen.Trigger != request.Trigger {
		s.noticed = noticedRequest{request: request, at: time.Now()}
	}
}

// outcomeNotTaken is a request that nothing took, beside the outcomes of the
// attempts the update verb makes.
const outcomeNotTaken update.Outcome = "not_taken"

// dropRequestLocked removes request, which nothing took, and shows it as the
// last attempt. Callers hold s.updateMu.
func (s *Server) dropRequestLocked(request update.Request) error {
	if _, _, err := update.TakeRequest(s.dataDir); err != nil {
		return err
	}
	logging.Warn("nothing took the waiting update request; it is dropped",
		"event", "update.request_dropped", "action", request.Action, "trigger", request.Trigger,
		"version", request.Version, "requested_at", request.RequestedAt)
	// An update that was cut off still has to be finished, and says so.
	last, _, err := update.LoadStatus(s.dataDir)
	if err == nil && last.Outcome == update.OutcomeUnsettled {
		return nil
	}
	if err = update.SaveStatus(s.dataDir, update.Status{
		At: time.Now().UTC(), Outcome: outcomeNotTaken, From: version.GetVersion(), To: request.Version,
	}); err != nil {
		logging.Warn("save the dropped update request as the last attempt",
			"event", "update.request_drop_unsaved", "error", err)
	}
	return nil
}

// raiseRequestLeftAtStart raises an install that waited when Stem last stopped,
// for a run that a crash or a power failure ended: nothing else would. A
// rollback left there is dropped. Not
// while a run is active, whose end raises it, nor while an update is installing.
func (s *Server) raiseRequestLeftAtStart() {
	if s.runActive() {
		return
	}
	release, err := s.runGuard.Acquire()
	if errors.Is(err, update.ErrRunLockHeld) {
		return
	}
	if err != nil {
		logging.Warn("take the run lock for the waiting update request", "event", "update.reraise_failed", "error", err)
		return
	}
	release()
	s.reraiseUpdateRequest()
}

// installable reports whether the update verb would act on request rather than
// only drop it: an install needs updates on, and an automatic one also the
// automatic mode and a release newer than this one. A rollback calls out
// nowhere, so it needs neither.
func (s *Server) installable(request update.Request) bool {
	if request.Action != update.ActionInstall {
		return true
	}
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		logging.Warn("read the update settings", "event", "update.wait_unknown", "error", err)
		return false
	}
	if request.Trigger == update.TriggerAutomatic {
		return settings.Automatic() && update.Newer(request.Version, version.GetVersion())
	}
	return settings.CallsOut()
}

// nothingTakesLocked reports whether the noticed request has had
// [pausedRequestTimeout] without a run in its way. The end of the last run
// counts too: the request is raised again only a moment after it. Both times are
// this process's own, so setting the clock changes neither. Callers hold
// s.updateMu.
func (s *Server) nothingTakesLocked() bool {
	s.runHoldsMu.Lock()
	defer s.runHoldsMu.Unlock()
	return s.runHolds == 0 && time.Since(s.runsFreeSince) >= pausedRequestTimeout &&
		time.Since(s.noticed.at) >= pausedRequestTimeout
}
