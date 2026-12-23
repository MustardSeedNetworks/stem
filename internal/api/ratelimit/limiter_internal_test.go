// SPDX-License-Identifier: BUSL-1.1

package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	fndratelimit "github.com/MustardSeedNetworks/roots/pkg/ratelimit"
)

// TestAPIRateLimitFromEnv locks the override's one-directional contract: it may
// raise the standard API limit and may never lower or disable it, so no value
// of APIRateLimitEnv can leave the binary less rate-limited than its default.
func TestAPIRateLimitFromEnv(t *testing.T) {
	tests := []struct {
		name     string
		set      bool
		envValue string
		want     int
	}{
		{name: "unset uses the compiled-in default", set: false, want: APIRateLimit},
		{name: "a higher value is honoured", set: true, envValue: "1000", want: 1000},
		{name: "surrounding whitespace is tolerated", set: true, envValue: "  1000\t", want: 1000},
		{
			name: "one above the default is honoured",
			set:  true, envValue: strconv.Itoa(APIRateLimit + 1), want: APIRateLimit + 1,
		},
		{name: "the default itself is a no-op", set: true, envValue: strconv.Itoa(APIRateLimit), want: APIRateLimit},
		{name: "a lower value cannot weaken the limiter", set: true, envValue: "1", want: APIRateLimit},
		{name: "zero cannot disable the limiter", set: true, envValue: "0", want: APIRateLimit},
		{name: "a negative value cannot disable the limiter", set: true, envValue: "-1", want: APIRateLimit},
		{name: "a non-numeric value falls back", set: true, envValue: "lots", want: APIRateLimit},
		{name: "an empty value falls back", set: true, envValue: "", want: APIRateLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set {
				t.Setenv(APIRateLimitEnv, tt.envValue)
			}

			if got := apiRateLimitFromEnv(); got != tt.want {
				t.Errorf("apiRateLimitFromEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAuthRateLimitFromEnv(t *testing.T) {
	tests := []struct {
		name     string
		envValue string
		want     int
	}{
		{name: "higher value raises the limit", envValue: "200", want: 200},
		{name: "default cannot be lowered", envValue: "4", want: AuthRateLimit},
		{name: "malformed value falls back", envValue: "many", want: AuthRateLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(AuthRateLimitEnv, tt.envValue)
			if got := authRateLimitFromEnv(); got != tt.want {
				t.Errorf("authRateLimitFromEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}

// served runs one request from remoteAddr through the middleware and reports
// whether it reached the handler.
func served(h http.Handler, remoteAddr string) bool {
	r := httptest.NewRequest(http.MethodGet, "/test", nil)
	r.RemoteAddr = remoteAddr
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code == http.StatusOK
}

func okHandler(limiter *RateLimiter) http.Handler {
	reject := func(w http.ResponseWriter, _ *http.Request, _ time.Duration) {
		w.WriteHeader(http.StatusTooManyRequests)
	}
	return limiter.Middleware(reject)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

// TestNewAuthRateLimiterHonoursOverride proves the override reaches the
// constructed limiter's burst, not merely the helper.
func TestNewAuthRateLimiterHonoursOverride(t *testing.T) {
	t.Setenv(AuthRateLimitEnv, strconv.Itoa(AuthRateLimit*4))
	synctest.Test(t, func(t *testing.T) {
		h := okHandler(NewAuthRateLimiter(fndratelimit.TrustedProxies{}))

		for i := range AuthRateLimit * 4 {
			if !served(h, "10.0.0.202:1") {
				t.Fatalf("request %d denied; raised burst should allow %d", i+1, AuthRateLimit*4)
			}
		}
		if served(h, "10.0.0.202:1") {
			t.Error("request beyond the raised burst should be denied; the limiter must stay on")
		}
	})
}

// Renewal keeps its own default, and an operator who raises sign-in past it
// raises renewal too.
func TestRefreshRateLimiter(t *testing.T) {
	tests := []struct {
		name     string
		envValue string
		want     int
	}{
		{name: "default", want: RefreshRateLimit},
		{name: "a small raise of sign-in leaves it alone", envValue: "10", want: RefreshRateLimit},
		{name: "a larger raise carries over", envValue: "200", want: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envValue != "" {
				t.Setenv(AuthRateLimitEnv, tt.envValue)
			}
			synctest.Test(t, func(t *testing.T) {
				h := okHandler(NewRefreshRateLimiter(fndratelimit.TrustedProxies{}))
				allowed := 0
				for served(h, "10.0.0.203:1") {
					allowed++
				}
				if allowed != tt.want {
					t.Errorf("allowed %d renewals at once, want %d", allowed, tt.want)
				}
			})
		})
	}
}

// TestNewAPIRateLimiterHonoursOverride is the same proof for the API limiter:
// the regression it guards is a bucket that still runs dry at the default
// after the env is set. At 400 per minute a token refills every 150ms, so on
// the wall clock a loaded machine could earn one back mid-loop; the synctest
// bubble's clock stands still unless the test advances it.
func TestNewAPIRateLimiterHonoursOverride(t *testing.T) {
	t.Setenv(APIRateLimitEnv, strconv.Itoa(APIRateLimit*4))
	synctest.Test(t, func(t *testing.T) {
		h := okHandler(NewAPIRateLimiter(fndratelimit.TrustedProxies{}))

		for i := range APIRateLimit * 4 {
			if !served(h, "10.0.0.201:1") {
				t.Fatalf("request %d denied; the raised burst should allow %d", i+1, APIRateLimit*4)
			}
		}
		if served(h, "10.0.0.201:1") {
			t.Error("request beyond the raised burst should be denied; the limiter must stay on")
		}
	})
}

// The bucket key is derived by roots' TrustedProxies, which is tested
// there. What is exercised here is that the limiter keys on the configured
// trust list: two clients behind a trusted proxy get separate buckets, and a
// client behind an untrusted peer does not escape the peer's bucket.
func TestAuthRateLimiterHonoursTrustedProxies(t *testing.T) {
	trusted, err := fndratelimit.ParseTrustedProxies("10.0.0.0/24")
	if err != nil {
		t.Fatalf("ParseTrustedProxies() = %v", err)
	}
	synctest.Test(t, func(t *testing.T) {
		h := okHandler(NewAuthRateLimiter(trusted))

		forwarded := func(remoteAddr, xff string) bool {
			r := httptest.NewRequest(http.MethodGet, "/test", nil)
			r.RemoteAddr = remoteAddr
			r.Header.Set("X-Forwarded-For", xff)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code == http.StatusOK
		}

		for range AuthRateLimit {
			if !forwarded("10.0.0.5:1", "198.51.100.7") {
				t.Fatal("client behind the trusted proxy was refused within its burst")
			}
		}
		if forwarded("10.0.0.5:1", "198.51.100.7") {
			t.Error("client behind the trusted proxy exceeded its burst")
		}
		if !forwarded("10.0.0.5:1", "198.51.100.8") {
			t.Error("a second client behind the trusted proxy shared the first's bucket")
		}

		for i := range AuthRateLimit {
			if !forwarded("203.0.113.9:1", "198.51.100."+strconv.Itoa(i)) {
				t.Fatalf("request %d from the untrusted peer was refused within its burst", i+1)
			}
		}
		if forwarded("203.0.113.9:1", "198.51.100.99") {
			t.Error("an untrusted peer escaped its bucket by varying X-Forwarded-For")
		}
	})
}
