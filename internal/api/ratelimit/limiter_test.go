// SPDX-License-Identifier: BUSL-1.1

// Black-box tests for stem's rate-limit policy: the auth and API limits and
// the refusal path. The bucket mechanism is tested in roots. White-box
// tests (env overrides, trust list) live in limiter_internal_test.go.
//
// Every test that drains a bucket runs in a synctest bubble: roots' limiter
// reads [time.Now], and on the wall clock a loaded machine can earn a token back
// before the request meant to be refused.
package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	fndratelimit "github.com/MustardSeedNetworks/roots/pkg/ratelimit"

	"github.com/MustardSeedNetworks/stem/internal/api/ratelimit"
)

// refusals records what the limiter's Reject callback was given.
type refusals struct{ retryAfter []time.Duration }

func (f *refusals) reject(w http.ResponseWriter, _ *http.Request, retryAfter time.Duration) {
	f.retryAfter = append(f.retryAfter, retryAfter)
	w.WriteHeader(http.StatusTooManyRequests)
}

func do(h http.Handler, remoteAddr string) int {
	r := httptest.NewRequest(http.MethodGet, "/test", nil)
	r.RemoteAddr = remoteAddr
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func wrap(rl *ratelimit.RateLimiter, f *refusals) http.Handler {
	return rl.Middleware(f.reject)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func TestAuthRateLimiterRefusesTheSixthRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var f refusals
		h := wrap(ratelimit.NewAuthRateLimiter(fndratelimit.TrustedProxies{}), &f)

		for i := range ratelimit.AuthRateLimit {
			if code := do(h, "10.0.0.100:1"); code != http.StatusOK {
				t.Fatalf("auth request %d = %d, want 200 within the burst", i+1, code)
			}
		}
		if code := do(h, "10.0.0.100:1"); code != http.StatusTooManyRequests {
			t.Errorf("request past the burst = %d, want 429", code)
		}
		if code := do(h, "10.0.0.101:1"); code != http.StatusOK {
			t.Errorf("a different address = %d, want its own bucket", code)
		}
	})
}

func TestAPIRateLimiterRefusesTheNextRequestPastTheBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var f refusals
		h := wrap(ratelimit.NewAPIRateLimiter(fndratelimit.TrustedProxies{}), &f)

		for i := range ratelimit.APIRateLimit {
			if code := do(h, "10.0.0.200:1"); code != http.StatusOK {
				t.Fatalf("API request %d = %d, want 200 within the burst", i+1, code)
			}
		}
		if code := do(h, "10.0.0.200:1"); code != http.StatusTooManyRequests {
			t.Errorf("request past the burst = %d, want 429", code)
		}
	})
}

// The refusal carries how long until the next request would be allowed, so
// the envelope's Retry-After is the real wait rather than a constant.
func TestRefusalCarriesTheWaitUntilTheNextToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var f refusals
		h := wrap(ratelimit.NewAuthRateLimiter(fndratelimit.TrustedProxies{}), &f)

		for range ratelimit.AuthRateLimit {
			do(h, "10.0.0.1:1")
		}
		if code := do(h, "10.0.0.1:1"); code != http.StatusTooManyRequests {
			t.Fatalf("request past the burst = %d, want 429", code)
		}

		// 5 per minute refills one token every 12 seconds.
		const refill = 12 * time.Second
		if len(f.retryAfter) != 1 || f.retryAfter[0] != refill {
			t.Fatalf("retryAfter = %v, want [%v]", f.retryAfter, refill)
		}

		time.Sleep(refill)
		if code := do(h, "10.0.0.1:1"); code != http.StatusOK {
			t.Errorf("request after the advised wait = %d, want 200", code)
		}
	})
}
