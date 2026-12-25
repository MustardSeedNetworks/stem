// SPDX-License-Identifier: BUSL-1.1

package api

// middleware_license.go is Stem's entitlement boundary. Stem prices whole test
// standards rather than whole routes — every test starts at POST
// /api/v1/test/start and names its type in the body — so the check lives at the
// point the test type is resolved rather than at route registration. The
// decision itself is one predicate here so the API cannot disagree with the
// catalog in internal/license.

import (
	"net/http"
	"slices"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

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

// testNeedsPro is the refusal of a test for a capability the active licence does
// not cover, naming the feature and the command that unlocks it, and logs the
// denial under one event so an operator can see which feature a deployment is
// being asked for. It is precondition (422): the request is well formed and
// the host is not yet entitled to it.
func (s *Server) testNeedsPro(feature string) error {
	logging.Warn("feature gate denied request",
		"event", "license.forbidden",
		"feature", feature,
		"tier", license.EffectiveTier(s.licenseManager).String(),
	)
	return s.needsPro("The " + feature + " test").WithField("tests")
}

// sendRouteFeatureGate refuses a request for a paid part of the API itself,
// where no test is named. The refusal is logged and coded like
// testNeedsPro's.
func (s *Server) sendRouteFeatureGate(w http.ResponseWriter, r *http.Request, feature string) {
	logging.Warn("feature gate denied request",
		"event", "license.forbidden",
		"feature", feature,
		"tier", license.EffectiveTier(s.licenseManager).String(),
	)
	what := "This"
	switch feature {
	case license.FeatureAPITokens:
		what = "Using API tokens"
	case license.FeatureCampaigns:
		what = "Testing several devices"
	case license.FeatureReports:
		what = "Making a PDF report"
	}
	writeError(w, r, s.needsPro(what))
}

// needsPro is the refusal of what for want of a Pro license.
func (s *Server) needsPro(what string) *apierr.Error {
	why := "this install does not have one"
	if s.licenseManager != nil {
		if term := s.licenseManager.Term(); term.State == fndlicense.TermExpired {
			why = "this install's license expired on " + term.ExpiresAt.UTC().Format(time.DateOnly) + " (UTC)"
		}
	}
	return apierr.New(apierr.Precondition, what+" needs a Pro license, and "+why+".", s.proHint())
}

// proHint is the way to a Pro licence from here.
func (s *Server) proHint() string {
	switch {
	case s.licenseManager == nil:
	case s.licenseManager.TrialAvailable():
		return "Start a 14-day Pro trial in Settings > License or with `stem license --trial`, " +
			"or activate a Pro key with `stem license --activate <KEY>`."
	case s.licenseManager.Term().State == fndlicense.TermExpired:
		return renewHint
	}
	return activateHint
}
