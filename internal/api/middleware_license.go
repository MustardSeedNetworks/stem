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
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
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
	return s.needsPro(proRefusals{
		none: i18n.RefusedTestNeedsPro, trial: i18n.RefusedTestNeedsProTrial, expired: i18n.RefusedTestNeedsProExpired,
	}, apierr.Values{"test": feature}).WithField("tests")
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
	writeError(w, r, s.needsPro(routeNeedsPro(feature), apierr.Values{}))
}

// routeNeedsPro is how a route that needs feature is refused. Every feature that a route asks
// for has its own words, so a new one does not register until it is here.
func routeNeedsPro(feature string) proRefusals {
	switch feature {
	case license.FeatureAPITokens:
		return proRefusals{
			none:    i18n.RefusedAPIAccessNeedsPro,
			trial:   i18n.RefusedAPIAccessNeedsProTrial,
			expired: i18n.RefusedAPIAccessNeedsProExpired,
		}
	case license.FeatureCampaigns:
		return proRefusals{
			none:    i18n.RefusedCampaignsNeedPro,
			trial:   i18n.RefusedCampaignsNeedProTrial,
			expired: i18n.RefusedCampaignsNeedProExpired,
		}
	case license.FeatureReports:
		return proRefusals{
			none:    i18n.RefusedReportsNeedPro,
			trial:   i18n.RefusedReportsNeedProTrial,
			expired: i18n.RefusedReportsNeedProExpired,
		}
	default:
		panic(fmt.Sprintf("no refusal for a route that needs the feature %q", feature))
	}
}

// proRefusals are the refusals of one thing for want of a Pro license, by what this
// install has instead.
type proRefusals struct {
	none, trial, expired i18n.Refusal // trial is that one can still be started
}

// needsPro picks the refusal of why that fits this install.
func (s *Server) needsPro(why proRefusals, values apierr.Values) *apierr.Error {
	if s.licenseManager == nil {
		return refuse(apierr.Precondition, why.none, values)
	}
	if s.licenseManager.TrialAvailable() {
		return refuse(apierr.Precondition, why.trial, values)
	}
	term := s.licenseManager.Term()
	if term.State != fndlicense.TermExpired {
		return refuse(apierr.Precondition, why.none, values)
	}
	values["date"] = term.ExpiresAt.UTC().Format(time.DateOnly)
	return refuse(apierr.Precondition, why.expired, values)
}
