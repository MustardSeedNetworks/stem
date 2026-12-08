// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/api/ratelimit"
)

// A spent budget answers in the same JSON envelope as every other refusal on a
// registered route, which is the 429 docs/openapi.yaml documents (#1438). The
// request goes through the real router, so the limiter is the one the
// Registrar wires, not one built for the test.
func TestRateLimitedRequestAnswersInTheErrorEnvelope(t *testing.T) {
	s := setupTestServer(t)

	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/modules", nil))
		return w
	}
	for i := range ratelimit.APIBurstLimit {
		if w := get(); w.Code != http.StatusOK {
			t.Fatalf("request %d = %d, want 200 inside the burst", i+1, w.Code)
		}
	}

	w := get()
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 once the burst is spent", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After = %q, want 60", got)
	}
	if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var body apierr.Body
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not the fleet error shape: %v", w.Body.String(), err)
	}
	if body.Code != apierr.RateLimited || body.RetryAfter != 60 || body.Hint == "" || body.RequestID == "" {
		t.Errorf("body = %+v, want rate_limited with retryAfter 60, a hint and a request ID", body)
	}
}
