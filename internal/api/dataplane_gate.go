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

// requireDataplane returns a refusal (422) carrying the capability's reason when
// this binary has no dataplane. Requests that can only end
// in a dataplane failure are refused before they change any state, so a
// refused reflector start saves no configuration and no autostart.
func (s *Server) requireDataplane(action string) error {
	available, reason := s.dataplaneAvailable()
	if available {
		return nil
	}
	logging.Warn(action+" rejected: dataplane unavailable", "reason", reason)
	refusal := *errNoDataplane
	refusal.Message = reason
	return &refusal
}

// refuseWithoutDataplane answers a request with requireDataplane's refusal and
// returns true, if there is one.
func (s *Server) refuseWithoutDataplane(w http.ResponseWriter, r *http.Request, action string) bool {
	err := s.requireDataplane(action)
	if err != nil {
		writeError(w, r, err)
	}
	return err != nil
}

// lineRate is the rate, in bits per second, that a test on iface paces
// against; 0 when it is not known.
func (s *Server) lineRate(iface string) uint64 {
	if s.lineRateBps != nil {
		return s.lineRateBps(iface)
	}
	return dataplane.LineRateBps(iface)
}

// reportedLineRate is the line rate iface's driver reports, or 0 when it does not say.
func (s *Server) reportedLineRate(iface string) uint64 {
	if s.lineRateBps != nil {
		return s.lineRateBps(iface)
	}
	return dataplane.ReportedLineRateBps(iface)
}
