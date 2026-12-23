// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

var errUpdateWaits = apierr.New(apierr.Conflict, "An update is waiting to be installed, so nothing new can start.",
	"It is installed once no test and no reflector is running. Try again when Stem has restarted, "+
		"or in 10 minutes. Settings > Updates shows the update.")

// updateWaits reports whether an update waits for the runs to end. Nothing new
// starts then, so that one run after the other cannot hold it back. A request
// that nothing has taken [pausedRequestTimeout] after the runs ended is dropped:
// a trigger that never runs must not keep Stem from testing.
func (s *Server) updateWaits() bool {
	// Without a trigger that runs a request at once, refusing a run gains the
	// update nothing: it waits for the daily task.
	if !s.pausesReflector {
		return false
	}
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
	if !s.nothingTakes(request, time.Now()) {
		return true
	}
	if _, _, err = update.TakeRequest(s.dataDir); err != nil {
		logging.Warn("drop the update request nothing took", "event", "update.request_drop_failed", "error", err)
		return false
	}
	logging.Warn("nothing took the waiting update request; it is dropped and runs can start again",
		"event", "update.request_dropped", "action", request.Action, "trigger", request.Trigger,
		"version", request.Version, "requested_at", request.RequestedAt)
	return false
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

// nothingTakes reports whether request has had [pausedRequestTimeout] without a
// run in its way. The end of the last run counts, not only the time in the
// request, which is raised again only a moment after that. A time in the
// request that lies ahead, from a clock set back since, does not count.
func (s *Server) nothingTakes(request update.Request, now time.Time) bool {
	s.runHoldsMu.Lock()
	defer s.runHoldsMu.Unlock()
	age := now.Sub(request.RequestedAt)
	return s.runHolds == 0 && now.Sub(s.runsFreeSince) >= pausedRequestTimeout &&
		(age < 0 || age >= pausedRequestTimeout)
}
