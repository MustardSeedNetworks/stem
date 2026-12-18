// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/hostready"
)

func TestHandleHostReadiness(t *testing.T) {
	s := newTestServer(t)

	w := httptest.NewRecorder()
	s.handleHostReadiness(w, httptest.NewRequest(http.MethodGet, "/api/v1/host/readiness", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	var report hostready.Report
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if report.Items == nil {
		t.Error("items must be a list, never null")
	}

	w = httptest.NewRecorder()
	s.handleHostReadiness(w, httptest.NewRequest(http.MethodPost, "/api/v1/host/readiness", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", w.Code)
	}
}

func TestHostReadinessNeedsASession(t *testing.T) {
	s := newTestServer(t)
	for _, r := range s.apiRoutes() {
		if r.Path == "/api/v1/host/readiness" {
			if !r.Auth {
				t.Error("host readiness discloses host details and must need a session")
			}
			return
		}
	}
	t.Fatal("host readiness route not registered")
}
