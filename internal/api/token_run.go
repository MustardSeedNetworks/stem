// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// A run lasts no longer than the API token that started it: revoking a token,
// or its expiry, is how an operator stops what a leaked one is doing.

// tokenRecheck is how often a run is held against its token's expiry. The wait is not one
// long timer, which would not follow a clock that is set.
const tokenRecheck = time.Minute

// stopTokenRun stops the run in progress if the token with the given ID started
// it, or any token when id is empty.
func (s *Server) stopTokenRun(id string, why i18n.PlainReason) {
	stopped := s.stopRun(endedBy(why), func(origin runOrigin) bool {
		by := origin.startedBy.token.ID
		return by != "" && (id == "" || by == id)
	})
	if stopped {
		logging.Info(
			"run stopped with its API token",
			"event",
			"run.token_ended",
			"tokenId",
			id,
			"reason",
			why.Why().String(),
		)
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
		s.stopTokenRun(tokenID, i18n.RunTokenExpired)
	case err != nil:
		s.stopTokenRun(tokenID, i18n.RunTokenRevoked)
	case left > 0:
		time.AfterFunc(min(left, tokenRecheck), func() { s.checkRunToken(runID, tokenID) })
	}
}
