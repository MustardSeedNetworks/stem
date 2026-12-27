// SPDX-License-Identifier: BUSL-1.1

package api

// route.go wires stem's policy into the fleet's capability registry
// (roots pkg/httpserver/route). Routes are declared as data in routes.go
// and the shared Registrar composes each one's policy — limiter,
// auth, method gate, CSRF, body cap — in its one canonical order, wrapped in
// request ID, access log and panic recovery. This file supplies only what the
// order does not decide: the fleet error shape (apierr), its auth middleware, its CSRF
// session key and its three limiters. Hand-wrapping routes is how
// POST /api/v1/reflector/config once shipped unauthenticated (#398);
// scripts/check-route-policy.sh keeps every route on the Registrar.

import (
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	fndratelimit "github.com/MustardSeedNetworks/roots/pkg/ratelimit"

	"github.com/MustardSeedNetworks/stem/internal/api/ratelimit"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// Limiter names a route.Route.Limiter can select.
const (
	limitAuth    = "auth"    // authLimiter: credential and MFA endpoints (5/min)
	limitRefresh = "refresh" // refreshLimiter: session renewal (30/min)
	limitAPI     = "api"     // apiLimiter: every other metered route (100/min)
)

// newRegistrar builds the Registrar over this server's policy.
// It reads the limiters and the CSRF manager when called, so build it after
// they are set.
func (s *Server) newRegistrar() *route.Registrar {
	return route.New(route.Config{
		Error:        apierr.ErrorFunc(logging.Get()),
		MaxBodyBytes: maxRequestBodySize,
		Logger:       logging.Get(),
		Auth:         s.authMiddleware,
		AuthAgain:    s.authMiddleware,
		CSRF:         s.csrfManager,
		SessionKey:   s.csrfSessionKey,
		Scope:        s.scopeGate,
		Feature:      s.featureGate,
		Limiters: map[string]route.Middleware{
			limitAuth:    s.authLimiter.Middleware(rateLimited),
			limitRefresh: s.refreshLimiter.Middleware(rateLimited),
			limitAPI:     s.apiLimiter.Middleware(rateLimited),
		},
	})
}

// rateLimited refuses a request over its route's limiter, with retry advice.
func rateLimited(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	writeError(w, r, errTooManyRequests().WithRetryAfter(retryAfter))
}

// errTooManyRequests is a limiter's refusal; the retry advice is the
// limiter's own, added per refusal.
func errTooManyRequests() *apierr.Error {
	return refuse(apierr.RateLimited, i18n.RefusedTooManyRequests, nil)
}

// csrfSessionKey keys CSRF tokens by sha256 of the session's access token,
// read the way the auth layer reads it (the cookie first, then a bearer), which
// is the key /api/v1/auth/csrf-token mints under and the one pkg/session
// retires on refresh and logout. A request with no live session has nothing
// ambient to forge and passes on; behind Auth it has already been refused. That
// includes one still carrying the cookie of a session a restart or a password
// change ended: the handler answers it 401, which tells the page to show
// sign-in, where a CSRF 403 would leave it asking for ever.
func (s *Server) csrfSessionKey(r *http.Request) (string, bool) {
	if _, admitted := apiTokenFrom(r.Context()); admitted {
		// An API token took the session's place, cookies included.
		return "", false
	}
	if _, err := s.sessions.AuthenticateRequest(r); err != nil {
		return "", false
	}
	token, ok := s.sessions.AccessToken(r)
	if !ok {
		return "", false
	}
	return csrf.SessionKey(token), true
}

// RouteManifest returns every route the registry declares, in registration
// order, without starting a daemon: registration only composes closures, so a
// Server carrying just its limiters and CSRF manager registers the full set.
// It is what cmd/stem-openapi documents.
func RouteManifest() []route.Policy {
	s := &Server{
		authLimiter:    ratelimit.NewAuthRateLimiter(fndratelimit.TrustedProxies{}),
		refreshLimiter: ratelimit.NewRefreshRateLimiter(fndratelimit.TrustedProxies{}),
		apiLimiter:     ratelimit.NewAPIRateLimiter(fndratelimit.TrustedProxies{}),
		csrfManager:    csrf.NewManager(),
	}
	defer s.csrfManager.Stop()
	reg := s.newRegistrar()
	reg.RegisterAll(withScopes(s.routes(reg)))
	return reg.Policies()
}
