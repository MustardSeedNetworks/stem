// SPDX-License-Identifier: BUSL-1.1

// Package ratelimit is stem's rate-limit policy: how fast the auth and API
// routes may be hit, the operator's raise-only overrides, and what a refusal
// logs and audits. The bucket mechanism and the client-address extraction are
// roots' pkg/ratelimit (ADR 0007). It is a leaf of internal/api
// (ADR-0003): it depends only on the standard library, roots, and
// internal/logging, never on the api package itself, so the boundary is
// enforced by depguard.
package ratelimit

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	fndratelimit "github.com/MustardSeedNetworks/roots/pkg/ratelimit"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// Rate limiting configuration constants. Both limits are per minute and the
// burst equals the limit.
const (
	// AuthRateLimit is the rate limit for authentication endpoints.
	AuthRateLimit = 5
	// AuthRateLimitEnv optionally raises the authentication rate limit.
	AuthRateLimitEnv = "STEM_AUTH_RATE_LIMIT"

	// RefreshRateLimit is the rate limit for renewing a session. Every load
	// of the page while signed out asks for one, so it has a budget of its
	// own: spent from AuthRateLimit, five reloads refused the sign-in too.
	// A refresh token is 32 random bytes, so this bounds load, not guessing.
	RefreshRateLimit = 30

	// APIRateLimit is the rate limit for standard API endpoints.
	APIRateLimit = 100

	// APIRateLimitEnv optionally RAISES APIRateLimit for a deployment whose
	// legitimate traffic arrives from one address. The E2E harness is the
	// motivating case: Playwright drives the whole suite from a single runner
	// IP against one backend, fullyParallel across two workers and two browser
	// projects, so the per-IP bucket is shared by every spec at once. It ran
	// dry in merge_group run 32174274597 and the UI faithfully rendered
	// "Could not load the test modules from this stem (HTTP 429)" — a real 429
	// from a real limiter, not a test defect.
	APIRateLimitEnv = "STEM_API_RATE_LIMIT"

	window = time.Minute
)

// RateLimiter meters requests per client address.
type RateLimiter struct {
	limiter *fndratelimit.Limiter
	trusted fndratelimit.TrustedProxies
}

func newRateLimiter(limit int, trusted fndratelimit.TrustedProxies) *RateLimiter {
	return &RateLimiter{
		limiter: fndratelimit.New(fndratelimit.Config{Limit: limit, Window: window}),
		trusted: trusted,
	}
}

// NewAuthRateLimiter creates a rate limiter configured for authentication endpoints.
// Limits to 5 requests per minute with burst of 5 by default. trusted is the
// operator's [logging.TrustedProxiesEnv] list, so clients behind a configured
// reverse proxy get their own bucket instead of sharing the proxy's.
func NewAuthRateLimiter(trusted fndratelimit.TrustedProxies) *RateLimiter {
	return newRateLimiter(authRateLimitFromEnv(), trusted)
}

// NewRefreshRateLimiter creates the rate limiter for session renewal: 30
// requests per minute with a burst of 30, or AuthRateLimitEnv's limit when
// that is higher.
func NewRefreshRateLimiter(trusted fndratelimit.TrustedProxies) *RateLimiter {
	return newRateLimiter(max(RefreshRateLimit, authRateLimitFromEnv()), trusted)
}

// NewAPIRateLimiter creates a rate limiter configured for standard API endpoints.
// Limits to 100 requests per minute with burst of 100, unless APIRateLimitEnv
// raises it.
func NewAPIRateLimiter(trusted fndratelimit.TrustedProxies) *RateLimiter {
	return newRateLimiter(apiRateLimitFromEnv(), trusted)
}

// apiRateLimitFromEnv resolves the per-minute API rate limit, honouring
// APIRateLimitEnv.
//
// The override is deliberately one-directional: a value at or below the
// compiled-in default is rejected, so the knob can relax the limiter for a
// high-volume client but can never weaken it below its baseline and can never
// switch it off. That keeps "standard API endpoints are rate limited" a
// property of the binary rather than of its environment. Authentication uses
// the same rule through AuthRateLimitEnv.
//
// A malformed or out-of-range value falls back to the default and says so
// rather than failing to start — an unparseable limit is an operator typo, and
// refusing to boot the server over it trades a small misconfiguration for an
// outage.
func apiRateLimitFromEnv() int {
	return raisedRateLimitFromEnv(APIRateLimitEnv, APIRateLimit, "API")
}

func authRateLimitFromEnv() int {
	return raisedRateLimitFromEnv(AuthRateLimitEnv, AuthRateLimit, "authentication")
}

func raisedRateLimitFromEnv(envName string, defaultLimit int, label string) int {
	raw, ok := os.LookupEnv(envName)
	if !ok {
		return defaultLimit
	}

	limit, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || limit <= defaultLimit {
		logging.Warn("Ignoring rate limit override; using the default",
			"kind", label,
			"env", envName,
			"value", raw,
			"default", defaultLimit,
		)
		return defaultLimit
	}

	logging.Info("Rate limit raised by environment override",
		"kind", label,
		"env", envName,
		"limit", limit,
		"default", defaultLimit,
	)
	return limit
}

// Reject writes the 429 for a request the limiter refused. retryAfter is when
// the client's next request would be allowed. The caller supplies it so the
// refusal is in the product's error envelope while this package stays a leaf
// (#1438).
type Reject func(w http.ResponseWriter, r *http.Request, retryAfter time.Duration)

// Middleware returns an HTTP middleware that applies rate limiting, answering
// through reject when the limit is exceeded.
func (rl *RateLimiter) Middleware(reject Reject) func(http.Handler) http.Handler {
	return rl.limiter.Middleware(
		rl.trusted.ClientIP,
		func(w http.ResponseWriter, r *http.Request, d fndratelimit.Decision) {
			logging.Warn("Rate limit exceeded",
				"ip", rl.trusted.ClientIP(r),
				"path", r.URL.Path,
				"method", r.Method,
			)
			logging.AuditRateLimited(r.Context(), r, "", r.URL.Path, "1m")
			reject(w, r, d.RetryAfter)
		},
	)
}
