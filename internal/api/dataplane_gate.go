// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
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
	refusal := *errNoDataplane()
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

// link is what the system says of iface's link.
func (s *Server) link(iface string) linkspeed.Link {
	if s.readLink != nil {
		return s.readLink(iface)
	}
	return netif.ReadLink(iface, func(name string) float64 {
		return float64(dataplane.LineRateBps(name)) / bitsPerMegabit
	})
}
