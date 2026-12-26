// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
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

const testPage = "<title>stem</title>"

// serverWithPage serves testPage, so that the test does not depend on a
// build, and returns the callers to try: signed out and signed in.
func serverWithPage(t *testing.T) (*Server, map[string]string) {
	t.Helper()
	SeedAdminForTest(t, "routeuser", "routepass123456")
	s := newTestServer(t)
	s.ui = fstest.MapFS{"index.html": {Data: []byte(testPage)}}
	if err := s.setupRoutes(); err != nil {
		t.Fatal(err)
	}
	session, err := s.sessions.Start("routeuser")
	if err != nil {
		t.Fatal(err)
	}
	return s, map[string]string{"signed out": "", "signed in": session.Access}
}

// askAs sends one request, signed in when token is set.
func askAs(t *testing.T, s *Server, token, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestUnknownAddressIsNotFound(t *testing.T) {
	s, callers := serverWithPage(t)
	paths := []string{
		"/api/v1/events", // the removed event stream
		"/api/v1/nosuchthing", "/api/v2/stats", "/api/",
		"/health/nosuchthing", "/health/",
	}
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	for who, token := range callers {
		for _, path := range paths {
			for _, method := range methods {
				w := askAs(t, s, token, method, path)
				body := decodeFailureBody(t, w)
				if w.Code != http.StatusNotFound || body.Code != apierr.NotFound || body.RequestID == "" {
					t.Errorf("%s: %s %s: status %d body %+v, want 404 not_found", who, method, path, w.Code, body)
				}
			}
		}
	}
}

// TestOnlyPagesGetThePage: a page's address falls back to the UI, and the
// addresses that have a route keep their own answer.
func TestOnlyPagesGetThePage(t *testing.T) {
	s, callers := serverWithPage(t)
	for who, token := range callers {
		for path, wantPage := range map[string]bool{
			"/": true, "/history/run-7": true, "/apiary": true,
			"/__version": false, "/__capabilities": false, "/health/live": false, "/api/v1/health": false,
		} {
			w := askAs(t, s, token, http.MethodGet, path)
			if w.Code != http.StatusOK || (w.Body.String() == testPage) != wantPage {
				t.Errorf("%s: GET %s: status %d, page wanted: %v, body %q", who, path, w.Code, wantPage, w.Body)
			}
		}
	}
}
