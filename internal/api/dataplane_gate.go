// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// defaultDataplaneAvailability reports whether this binary can put packets
// on the wire. The reflector and test dataplanes are compiled under the same
// `cgo && linux` constraint, so the reflector package's probe answers for
// both: a binary without one has neither.
func defaultDataplaneAvailability() (bool, string) {
	if reflectorDP.Available() {
		return true, ""
	}
	return false, reflectorDP.UnsupportedReason()
}

func (s *Server) dataplaneAvailable() (bool, string) {
	if s.dataplaneAvailability != nil {
		return s.dataplaneAvailability()
	}
	return defaultDataplaneAvailability()
}

// refuseWithoutDataplane writes a 422 carrying the capability's reason and
// returns true when this binary has no dataplane. Requests that can only end
// in a dataplane failure are refused before they change any state, so a
// refused reflector start saves no configuration and no autostart.
func (s *Server) refuseWithoutDataplane(w http.ResponseWriter, r *http.Request, action string) bool {
	available, reason := s.dataplaneAvailable()
	if available {
		return false
	}
	logging.Warn(action+" rejected: dataplane unavailable", "reason", reason)
	refusal := *errNoDataplane
	refusal.Message = reason
	writeError(w, r, &refusal)
	return true
}

// lineRate is the rate, in bits per second, that a test on iface paces
// against; 0 when it is not known.
func (s *Server) lineRate(iface string) uint64 {
	if s.lineRateBps != nil {
		return s.lineRateBps(iface)
	}
	return dataplane.LineRateBps(iface)
}
