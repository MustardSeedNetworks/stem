// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/api/ratelimit"
)

func signedOutRefresh(s *api.Server) int {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil))
	return w.Code
}

// Every page load while signed out asks for a renewal, so ten reloads in a
// minute must leave the sign-in that follows them alone.
func TestReloadsDoNotSpendTheSignInLimit(t *testing.T) {
	s := setupTestServer(t)
	for i := range 10 {
		if code := signedOutRefresh(s); code != http.StatusUnauthorized {
			t.Fatalf("reload %d: refresh = %d, want 401", i+1, code)
		}
	}
	loginToken(t, s) // fails the test unless login answers 200
}

// Renewal is still limited, and running it dry leaves sign-in its own budget.
func TestRefreshIsRateLimitedOnItsOwn(t *testing.T) {
	s := setupTestServer(t)
	for i := range ratelimit.RefreshRateLimit {
		if code := signedOutRefresh(s); code != http.StatusUnauthorized {
			t.Fatalf("refresh %d = %d, want 401", i+1, code)
		}
	}
	if code := signedOutRefresh(s); code != http.StatusTooManyRequests {
		t.Fatalf("refresh past the limit = %d, want 429", code)
	}
	loginToken(t, s)
}
