// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/buildinfo"
	"github.com/MustardSeedNetworks/foundation/pkg/session"
)

const (
	stepUpAdmin    = "stepupadmin"
	stepUpPassword = "step-up-admin-pass-123"
)

// stepUpServer is a claimed daemon and one signed-in browser session on it.
func stepUpServer(t *testing.T) (*Server, string) {
	t.Helper()
	SeedAdminForTest(t, stepUpAdmin, stepUpPassword)
	s := newTestServer(t)
	tokens, err := s.sessions.Start(stepUpAdmin)
	if err != nil {
		t.Fatalf("start a browser session: %v", err)
	}
	return s, tokens.Access
}

// post serves one POST as the bearer, with a CSRF token for its session and
// any extra headers.
func post(
	t *testing.T,
	s *Server,
	path, bearer, body string,
	headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	if key, ok := s.csrfSessionKey(req); ok {
		token, err := s.csrfManager.GetOrCreate(key)
		if err != nil {
			t.Fatalf("CSRF token: %v", err)
		}
		req.Header.Set(csrfHeaderName, token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func stepUp(t *testing.T, s *Server, bearer, password string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(StepUpRequest{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return post(t, s, "/api/v1/auth/step-up", bearer, string(body), nil)
}

func grantedToken(t *testing.T, s *Server, bearer string) string {
	t.Helper()
	w := stepUp(t, s, bearer, stepUpPassword)
	if w.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", w.Code, w.Body.String())
	}
	var resp StepUpResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Token == "" {
		t.Fatalf("step-up response %q: %v", w.Body.String(), err)
	}
	return resp.Token
}

func restartRequested(s *Server) bool {
	select {
	case <-s.restartRequests:
		return true
	default:
		return false
	}
}

func TestStepUpWrongPasswordIsAFieldRefusalNotASignOut(t *testing.T) {
	s, bearer := stepUpServer(t)
	w := stepUp(t, s, bearer, "not-the-password")
	body := requireActionable(t, w, http.StatusForbidden, apierr.PermissionDenied)
	if body.Field != "password" {
		t.Fatalf("field = %q, want password", body.Field)
	}
	if strings.Contains(w.Body.String(), "not-the-password") {
		t.Fatal("the refusal echoes the password")
	}
}

func TestStepUpRefusesTheLocalCredential(t *testing.T) {
	s, _ := stepUpServer(t)
	local, err := s.sessions.IssueLocal(stepUpAdmin)
	if err != nil {
		t.Fatalf("IssueLocal: %v", err)
	}
	w := stepUp(t, s, local.Token, stepUpPassword)
	requireActionable(t, w, http.StatusForbidden, apierr.PermissionDenied)
}

func TestServiceRestartNeedsAFreshStepUp(t *testing.T) {
	records := captureLogs(t)
	s, bearer := stepUpServer(t)

	tests := []struct {
		name   string
		header func() string
	}{
		{"no step-up token", func() string { return "" }},
		{"unknown token", func() string { return "not-a-token" }},
		{"spent token", func() string {
			token := grantedToken(t, s, bearer)
			if err := s.authManager.StepUps().Redeem(mustClaims(t, s, bearer), token); err != nil {
				t.Fatalf("spend: %v", err)
			}
			return token
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := post(t, s, "/api/v1/service/restart", bearer, "{}",
				map[string]string{StepUpHeader: tc.header()})
			body := requireActionable(t, w, http.StatusForbidden, apierr.PermissionDenied)
			if body.Field != StepUpHeader {
				t.Fatalf("field = %q, want %s so the UI asks for the password", body.Field, StepUpHeader)
			}
			if restartRequested(s) {
				t.Fatal("a refused request asked for a restart")
			}
		})
	}

	token := grantedToken(t, s, bearer)
	w := post(t, s, "/api/v1/service/restart", bearer, "{}", map[string]string{StepUpHeader: token})
	if w.Code != http.StatusAccepted {
		t.Fatalf("restart: %d %s", w.Code, w.Body.String())
	}
	var resp ServiceRestartResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if want := buildinfo.StartedAt(s.startTime); resp.StartedAt != want {
		t.Fatalf("startedAt = %q, want %q", resp.StartedAt, want)
	}
	if !restartRequested(s) {
		t.Fatal("an accepted restart did not reach the run loop")
	}

	var sawStepUp, sawRestart bool
	for _, rec := range records() {
		switch rec["event"] {
		case "auth.step_up":
			sawStepUp = true
		case "service.restart_requested":
			sawRestart = true
		}
	}
	if !sawStepUp || !sawRestart {
		t.Fatalf("audit: step_up=%v restart_requested=%v, want both", sawStepUp, sawRestart)
	}

	again := post(
		t,
		s,
		"/api/v1/service/restart",
		bearer,
		"{}",
		map[string]string{StepUpHeader: token},
	)
	if again.Code != http.StatusForbidden {
		t.Fatalf("a token used once: %d, want 403", again.Code)
	}
}

// The local CLI credential needs no step-up: reading it already takes the
// daemon's account or root on the host.
func TestServiceRestartAcceptsTheLocalCredentialWithoutStepUp(t *testing.T) {
	s, _ := stepUpServer(t)
	local, err := s.sessions.IssueLocal(stepUpAdmin)
	if err != nil {
		t.Fatalf("IssueLocal: %v", err)
	}
	w := post(t, s, "/api/v1/service/restart", local.Token, "{}", nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("restart with the local credential: %d %s", w.Code, w.Body.String())
	}
}

func TestVersionReportsStartedAt(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/__version", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var doc map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if got, want := doc[buildinfo.StartedAtKey], buildinfo.StartedAt(s.startTime); got != want {
		t.Fatalf("startedAt = %q, want %q", got, want)
	}
}

func TestCORSAllowsTheStepUpHeader(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/service/restart", nil)
	req.Header.Set("Origin", "https://localhost:8444")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), StepUpHeader) {
		t.Fatalf("Allow-Headers = %q, want %s", w.Header().Get("Access-Control-Allow-Headers"), StepUpHeader)
	}
}

func mustClaims(t *testing.T, s *Server, bearer string) session.Claims {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+bearer)
	c, err := s.extractClaims(req)
	if err != nil {
		t.Fatalf("claims: %v", err)
	}
	return c
}
