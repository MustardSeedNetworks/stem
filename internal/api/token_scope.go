// SPDX-License-Identifier: BUSL-1.1

package api

// API tokens at the door: which routes one opens, and who a request with one
// is. A route opens to a token only by declaring a scope. Every other route
// refuses tokens, the public sign-in, setup and recovery steps included, so a
// new route is closed to them until someone decides otherwise.
//
// A token replaces the browser session and is never combined with it: when one
// is present the cookies are ignored. A browser does not send an Authorization
// header by itself, so a token request has nothing to forge and carries no
// CSRF token (ADR-0009).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// Route.Scope values.
const (
	// ScopeRead opens a route's safe methods to every token. Its other
	// methods, if it has any, stay with the browser.
	ScopeRead = string(apitoken.Read)
	// ScopeReadPost is ScopeRead for a route whose POST changes nothing, and
	// opens that POST to every token too. It is a POST because what it takes does
	// not belong in a URL.
	ScopeReadPost = "read-post"
	// ScopeRun opens a route's safe methods to every token and the rest to a
	// run token.
	ScopeRun = string(apitoken.Run)
	// ScopeBrowser refuses every token. It is what a route that declares no
	// scope gets.
	ScopeBrowser = "browser"
	// ScopePublic is for what anyone may read without signing in: a client
	// that sends its token everywhere is not refused there.
	ScopePublic = "public"
)

var (
	errTokenRefused = apierr.New(apierr.Unauthenticated, "The API token is not valid.",
		"Check that it was copied in full. If it was revoked, create a new one under Settings > Account.")
	errTokenExpired = apierr.New(apierr.Unauthenticated, "The API token has expired.",
		"Create a new one under Settings > Account.")
	errTokensUnusable = apierr.New(apierr.Unavailable, "Stem cannot read its API tokens, so every token is refused.",
		"Check the service log (`stem logs`) for event=auth.api_tokens.unusable; it names the file and the cause.")
	errTokenScope = apierr.New(apierr.PermissionDenied, "This API token may only read.",
		"Use a token with the run scope to start or stop runs.")
	errTokenNotHere = apierr.New(apierr.PermissionDenied, "API tokens cannot be used here.",
		"Sign in to the Stem web UI to do this.")
	// errTokenIsNoSession answers a handler that asks a token request for its
	// browser session.
	errTokenIsNoSession = errors.New("the request carries an API token, not a session")
)

type apiTokenKey struct{}

// apiTokenFrom is the token the request was authenticated with, if it was.
func apiTokenFrom(ctx context.Context) (apitoken.Token, bool) {
	token, ok := ctx.Value(apiTokenKey{}).(apitoken.Token)
	return token, ok
}

// presentedAPIToken is the API token r carries, valid or not, in any of its
// Authorization headers.
func presentedAPIToken(r *http.Request) (string, bool) {
	for _, header := range r.Header.Values("Authorization") {
		if value, err := extractBearerToken(header); err == nil && strings.HasPrefix(value, apitoken.Prefix) {
			return value, true
		}
	}
	return "", false
}

// withScopes closes every route that declares no scope to API tokens.
func withScopes(routes []route.Route) []route.Route {
	for i := range routes {
		if routes[i].Scope == "" {
			routes[i].Scope = ScopeBrowser
		}
	}
	return routes
}

// admitAPIToken authenticates a request that carries an API token, or answers
// it with the refusal.
func (s *Server) admitAPIToken(w http.ResponseWriter, r *http.Request, value string, next http.Handler) {
	token, err := s.apiTokens.Authenticate(value)
	if err != nil {
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
		refusal := errTokenRefused
		switch {
		case errors.Is(err, apitoken.ErrExpired):
			refusal = errTokenExpired
		case errors.Is(err, apitoken.ErrUnusable):
			refusal = errTokensUnusable
		}
		writeError(w, r, refusal.WithCause(err))
		return
	}
	if !s.hasFeature(license.FeatureAPITokens) {
		s.sendRouteFeatureGate(w, r, license.FeatureAPITokens)
		return
	}
	s.apiTokens.NoteUse(token.ID)
	next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), apiTokenKey{}, token)))
}

// scopeGate is the Route.Scope hook. A signed-in session passes: Stem has one
// account, and it is the administrator.
func (s *Server) scopeGate(scope string) route.Middleware {
	switch scope {
	case ScopePublic:
		return func(next http.Handler) http.Handler { return next }
	case ScopeRead, ScopeReadPost, ScopeRun, ScopeBrowser:
	default:
		panic(fmt.Sprintf("route scope %q is not one of read, read-post, run, browser and public", scope))
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, present := presentedAPIToken(r); !present {
				next.ServeHTTP(w, r)
				return
			}
			token, admitted := apiTokenFrom(r.Context())
			if admitted && token.Scope.Allows(scopeFor(scope, r.Method)) {
				next.ServeHTTP(w, r)
				return
			}
			logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonScope, s.authManager.GetUsername())
			if scope == ScopeRun {
				writeError(w, r, errTokenScope)
				return
			}
			writeError(w, r, errTokenNotHere)
		})
	}
}

// TokenScope is the API token scope that one method of a route with the given
// Scope needs, or "" when no token may use it or none is needed.
func TokenScope(routeScope, method string) string {
	if scope := scopeFor(routeScope, method); scope != ScopeBrowser {
		return string(scope)
	}
	return ""
}

// scopeFor is the token scope one method of a route needs. What it returns
// for a method no token may use is a scope no token allows.
func scopeFor(routeScope, method string) apitoken.Scope {
	safe := method == http.MethodGet || method == http.MethodHead
	switch {
	case routeScope == ScopeRun && !safe:
		return apitoken.Run
	case safe && (routeScope == ScopeRun || routeScope == ScopeRead || routeScope == ScopeReadPost),
		routeScope == ScopeReadPost && method == http.MethodPost:
		return apitoken.Read
	default:
		return ScopeBrowser
	}
}

// featureGate is the Route.Feature hook: a route's state-changing methods need
// the licence feature. Reading what a lapsed licence left behind does not.
func (s *Server) featureGate(feature string) route.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.hasFeature(feature) {
				s.sendRouteFeatureGate(w, r, feature)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
