// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
)

// TestSPAFallback: an asset is served as itself, and any other path — a
// client-side route the browser refreshed on — gets index.html so the SPA can
// route it. With no index.html there is nothing to fall back to.
func TestSPAFallback(t *testing.T) {
	ui := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>stem</title>")},
		"assets/app.js": {Data: []byte("console.info('app')")},
	}
	tests := []struct {
		name       string
		fs         fstest.MapFS
		path       string
		wantStatus int
		wantBody   string
		wantType   string
	}{
		{name: "asset", fs: ui, path: "/assets/app.js", wantStatus: http.StatusOK, wantBody: "console.info"},
		{
			name:       "client route",
			fs:         ui,
			path:       "/history/run-7",
			wantStatus: http.StatusOK,
			wantBody:   "<title>stem</title>",
			wantType:   "text/html; charset=utf-8",
		},
		{name: "root", fs: ui, path: "/", wantStatus: http.StatusOK, wantBody: "<title>stem</title>"},
		{name: "no index", fs: fstest.MapFS{}, path: "/history", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			spaFallbackHandler(tt.fs)(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, nil))
			if w.Code != tt.wantStatus {
				t.Fatalf("status %d, want %d", w.Code, tt.wantStatus)
			}
			if !strings.Contains(w.Body.String(), tt.wantBody) {
				t.Errorf("body %q, want it to contain %q", w.Body, tt.wantBody)
			}
			if tt.wantType != "" && w.Header().Get("Content-Type") != tt.wantType {
				t.Errorf("Content-Type %q, want %q", w.Header().Get("Content-Type"), tt.wantType)
			}
		})
	}
}

// TestRegistrarRefusalsUseTheFleetShape: the Registrar's own refusals (here
// its method gate) are written by apierr.ErrorFunc, keeping their status.
func TestRegistrarRefusalsUseTheFleetShape(t *testing.T) {
	SeedAdminForTest(t, "routeuser", "routepass123456")
	s := newTestServer(t)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/auth/login", nil))

	body := decodeFailureBody(t, w)
	if w.Code != http.StatusMethodNotAllowed || body.Code != apierr.InvalidInput || body.RequestID == "" {
		t.Errorf("status %d body %+v, want 405 invalid_input with a request ID", w.Code, body)
	}
}
