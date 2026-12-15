// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/buildinfo"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// ServiceRestartResponse answers an accepted restart. StartedAt is when the
// running daemon started; the UI polls /__version until its startedAt
// differs, which is the restarted daemon answering.
type ServiceRestartResponse struct {
	StartedAt string `json:"startedAt"`
}

// handleServiceRestart restarts Stem for a signed-in administrator who has
// re-entered the password (requireStepUp, ADR-0013). It answers before the
// restart begins: the graceful shutdown waits for this response to finish,
// then the daemon re-executes itself (foundation pkg/reexec), so the service
// manager sees no failed exit. Every session ends, and a running test stops.
func (s *Server) handleServiceRestart(w http.ResponseWriter, r *http.Request) {
	claims, _ := s.extractClaims(r)
	logging.Info("Restart requested by an administrator",
		"event", "service.restart_requested", "user", claims.Username,
		"client_ip", logging.SecurityClientIP(r, s.trustedProxies))
	apierr.WriteJSON(w, r, logging.Get(), http.StatusAccepted,
		ServiceRestartResponse{StartedAt: buildinfo.StartedAt(s.startTime)})
	select {
	case s.restartRequests <- struct{}{}:
	default: // a restart is already on its way
	}
}
