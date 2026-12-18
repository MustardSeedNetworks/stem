// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/hostready"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// handleHostReadiness reports what about the host limits latency (ADR-0014
// §1, §5): power saving, a container's real-time priority and memory-lock
// limits, and the approved interfaces' interrupt coalescing. It reads the
// host and changes nothing. It discloses host details, so it needs a
// session.
func (s *Server) handleHostReadiness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	approved, err := s.interfaces.Approved()
	if err != nil {
		writeError(w, r, s.approvalsUnreadable(err))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, hostready.Check(approved))
}
