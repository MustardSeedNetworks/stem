// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// handleInterfaces returns the list of network interfaces.
func (s *Server) handleInterfaces(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	ifaces, err := netif.DetectInterfaces()
	if err != nil {
		writeError(w, r, mapStartError(err))
		return
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, ifaces)
}
