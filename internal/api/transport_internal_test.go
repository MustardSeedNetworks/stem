// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/csrf"
)

// TestWrapTransport covers stem's policy over foundation's middleware: its
// CSP, the step-up header a preflight admits, the headers a page may read, and
// private-network pages gated on STEM_CORS_ALLOW_PRIVATE.
func TestWrapTransport(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	tests := []struct {
		name         string
		allowPrivate bool
		method       string
		origin       string
		wantStatus   int
		wantACAO     string
	}{
		{"same origin", false, http.MethodGet, "https://stem.test", http.StatusOK, ""},
		{"no origin", false, http.MethodGet, "", http.StatusOK, ""},
		{"private refused by default", false, http.MethodGet, "https://192.168.1.10:3000", http.StatusForbidden, ""},
		{"loopback refused by default", false, http.MethodGet, "http://localhost:3000", http.StatusForbidden, ""},
		{
			"private admitted when opted in",
			true,
			http.MethodGet,
			"https://192.168.1.10:3000",
			http.StatusOK,
			"https://192.168.1.10:3000",
		},
		{"public refused when opted in", true, http.MethodGet, "https://evil.example", http.StatusForbidden, ""},
		{
			"preflight admits step-up",
			true,
			http.MethodOptions,
			"http://localhost:3000",
			http.StatusNoContent,
			"http://localhost:3000",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, err := (&Server{corsAllowPrivate: tt.allowPrivate}).wrapTransport(ok)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tt.method, "https://stem.test/api/v1/status", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.method == http.MethodOptions {
				req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantStatus, w.Body.String())
			}
			checkTransportHeaders(t, w.Header(), tt.method, tt.wantACAO)
		})
	}
}

func checkTransportHeaders(t *testing.T, h http.Header, method, wantACAO string) {
	t.Helper()
	if got := h.Get("Access-Control-Allow-Origin"); got != wantACAO {
		t.Errorf("Allow-Origin = %q, want %q", got, wantACAO)
	}
	if got := h.Get("Content-Security-Policy"); got != contentSecurityPolicy {
		t.Errorf("CSP = %q", got)
	}
	if wantACAO == "" {
		return
	}
	if got := h.Get("Access-Control-Expose-Headers"); !strings.Contains(got, csrf.HeaderName) ||
		!strings.Contains(got, APIVersionHeader) {
		t.Errorf("Expose-Headers = %q", got)
	}
	if method == http.MethodOptions && !strings.Contains(h.Get("Access-Control-Allow-Headers"), StepUpHeader) {
		t.Errorf("Allow-Headers = %q, want %s", h.Get("Access-Control-Allow-Headers"), StepUpHeader)
	}
}
