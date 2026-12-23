// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"sync"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

// What a caller in the daemon needs to run one plan after another: it holds the
// runs for itself, starts each with startRun and waits for it with awaitRun.

var (
	errCampaignHoldsRuns = errors.New("a campaign holds the runs")

	errCampaignRunning = apierr.New(apierr.SessionConflict, "Several devices are being tested one after the other.",
		"Wait until the last one is done, or stop that test, then start again.")
)

// holdRuns keeps the runs for one campaign until release is called: only a
// requester with that campaign can start one, and an update waits, also between
// two runs. It fails while a run is active, while another campaign holds the
// runs, and while an update is installing.
func (s *Server) holdRuns(campaign string) (func(), error) {
	release, err := s.holdRunLock()
	if err != nil {
		return nil, mapStartError(err)
	}
	if err = s.reserveRuns(campaign); err != nil {
		release()
		return nil, mapStartError(err)
	}
	return sync.OnceFunc(func() {
		s.statsMu.Lock()
		s.campaign = ""
		s.statsMu.Unlock()
		release()
	}), nil
}

func (s *Server) reserveRuns(campaign string) error {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if err := s.runsFreeLocked(""); err != nil {
		return err
	}
	s.campaign = campaign
	return nil
}

// runsFreeLocked says why a run of the given campaign, or of none, cannot start
// now. Callers hold statsMu and register the run before they release it.
func (s *Server) runsFreeLocked(campaign string) error {
	if s.campaign != campaign {
		return errCampaignHoldsRuns
	}
	if s.testStatus == statusRunning || s.testStatus == statusStarting {
		return errTestAlreadyRunning
	}
	return nil
}

// awaitRun returns the record of a run that startRun started, once it has
// ended, however it ended. Its ID is the one startRun answered with.
func (s *Server) awaitRun(ctx context.Context, id string) (runstore.Record, error) {
	s.statsMu.Lock()
	if s.runOrigin.id != id {
		last := s.lastRun
		s.statsMu.Unlock()
		if last.ID == id {
			return last, nil
		}
		return s.runs.Get(id)
	}
	ended := make(chan runstore.Record, 1)
	s.runWaiters = append(s.runWaiters, ended)
	s.statsMu.Unlock()

	select {
	case record := <-ended:
		return record, nil
	case <-ctx.Done():
		return runstore.Record{}, ctx.Err()
	}
}

// runEndedLocked hands the record of the run that has just ended to whoever
// waits for it. Callers hold statsMu.
func (s *Server) runEndedLocked(record runstore.Record) {
	s.lastRun = record
	for _, waiter := range s.runWaiters {
		waiter <- record
	}
	s.runWaiters = nil
}
