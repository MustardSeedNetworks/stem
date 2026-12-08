// SPDX-License-Identifier: BUSL-1.1

package api

// middleware_license.go is Stem's entitlement boundary. Stem prices whole test
// standards rather than whole routes — every test starts at POST
// /api/v1/test/start and names its type in the body — so the check lives at the
// point the test type is resolved rather than at route registration. The
// decision itself is one predicate here so the API cannot disagree with the
// catalog in internal/license.

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// hasFeature reports whether the active license covers feature.
//
// A nil license manager is not a licence: it means licensing could not be
// wired at all, and the answer to "may this deployment run a paid standard" is
// no. The Free grants stay available, so a host whose fingerprint cannot be
// computed is still a reflector rather than a brick (#1068).
func (s *Server) hasFeature(feature string) bool {
	if s.licenseManager == nil {
		return slices.Contains(license.FreeFeatures(), feature)
	}
	return s.licenseManager.HasFeature(feature)
}

// sendFeatureGate refuses a request for a capability the active licence does
// not cover, naming the feature and the command that unlocks it, and logs the
// denial under one event so an operator can see which feature a deployment is
// being asked for. It is precondition (422): the request is well formed and
// the host is not yet entitled to it.
func (s *Server) sendFeatureGate(w http.ResponseWriter, r *http.Request, feature string) {
	logging.Warn("feature gate denied request",
		"event", "license.forbidden",
		"feature", feature,
		"tier", license.EffectiveTier(s.licenseManager).String(),
	)
	hint := "Activate a Pro key in Settings > License, or with `stem license --activate <KEY>`."
	if trialAvailable(s.licenseManager) {
		hint = "Start a 14-day Pro trial in Settings > License or with `stem license --trial`, " +
			"or activate a Pro key with `stem license --activate <KEY>`."
	}
	writeError(w, r, apierr.New(apierr.Precondition,
		fmt.Sprintf("The %s test needs a Pro license, and this install does not have one.", feature),
		hint).WithField("tests"))
}

func trialAvailable(manager *license.Manager) bool {
	if manager == nil {
		return false
	}
	state := manager.GetState()
	return state == nil || state.TrialStartedAt.IsZero()
}
