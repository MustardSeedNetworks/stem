// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// A run lasts no longer than the API token that started it: revoking a token,
// or its expiry, is how an operator stops what a leaked one is doing.

const (
	whyRevoked = "The API token that started this run was revoked"
	whyExpired = "The API token that started this run has expired"

	// tokenRecheck is how often a run is held against its token's expiry. The
	// wait is not one long timer, which would not follow a clock that is set.
	tokenRecheck = time.Minute
)

// stopTokenRun stops the run in progress if the token with the given ID started
// it, or any token when id is empty.
func (s *Server) stopTokenRun(id, why string) {
	stopped := s.stopRun(why, func(origin runOrigin) bool {
		by := origin.startedBy.token.ID
		return by != "" && (id == "" || by == id)
	})
	if stopped {
		logging.Info("run stopped with its API token", "event", "run.token_ended", "tokenId", id, "reason", why)
	}
}

// holdRunToToken stops the run in progress when the token that started it is no
// longer accepted: now, if it was revoked while the run was starting, or later.
func (s *Server) holdRunToToken() {
	s.statsMu.RLock()
	origin := s.runOrigin
	s.statsMu.RUnlock()
	if origin.startedBy.token.ID != "" {
		s.checkRunToken(origin.id, origin.startedBy.token.ID)
	}
}

// checkRunToken looks after one run until it ends.
func (s *Server) checkRunToken(runID, tokenID string) {
	s.statsMu.RLock()
	current := s.runOrigin.id == runID
	s.statsMu.RUnlock()
	if !current {
		return
	}
	switch left, err := s.apiTokens.Left(tokenID); {
	case errors.Is(err, apitoken.ErrExpired):
		s.stopTokenRun(tokenID, whyExpired)
	case err != nil:
		s.stopTokenRun(tokenID, whyRevoked)
	case left > 0:
		time.AfterFunc(min(left, tokenRecheck), func() { s.checkRunToken(runID, tokenID) })
	}
}
