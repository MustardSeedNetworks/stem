// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/passkey"
	"github.com/MustardSeedNetworks/roots/pkg/recovery"

	"github.com/MustardSeedNetworks/stem/internal/api/ratelimit"
	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const recoveryBrowserSecret = "browser-secret"

// passkeyRecoveryServer is a daemon whose account has a password, TOTP and a
// passkey. The passkey is a stand-in no authenticator holds, so every
// assertion against it fails.
func passkeyRecoveryServer(t *testing.T) *Server {
	t.Helper()
	adminStateEnv(t)
	t.Setenv(ratelimit.AuthRateLimitEnv, "100")
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	enrolFactors(t, s.authManager)
	return s
}

func postRecovery(s *Server, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

// failPasskeyProof runs begin, then a finish whose assertion cannot verify.
func failPasskeyProof(t *testing.T, s *Server) *httptest.ResponseRecorder {
	t.Helper()
	begin := postRecovery(s, "/api/v1/recovery/passkey/begin", `{}`)
	if begin.Code != http.StatusOK {
		t.Fatalf("begin = %d: %s", begin.Code, begin.Body.String())
	}
	return postRecovery(s, "/api/v1/recovery/passkey/finish", `{}`, begin.Result().Cookies()...)
}

func lastForbiddenReason(records []map[string]any) any {
	var reason any
	for _, rec := range records {
		if rec["event"] == "auth.forbidden" {
			reason = rec["reason"]
		}
	}
	return reason
}

// The hub's condition (a): the routes sit behind the auth limiter.
func TestPasskeyRecoveryRoutesAreAuthRateLimited(t *testing.T) {
	for _, path := range []string{
		"/api/v1/recovery/passkey/begin",
		"/api/v1/recovery/passkey/finish",
		"/api/v1/recovery/passkey/complete",
	} {
		t.Run(path, func(t *testing.T) {
			adminStateEnv(t)
			s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Shutdown() })
			var w *httptest.ResponseRecorder
			for range ratelimit.AuthRateLimit + 1 {
				w = postRecovery(s, path, `{}`)
			}
			if w.Code != http.StatusTooManyRequests {
				t.Errorf("request past the burst = %d, want 429 from the auth limiter", w.Code)
			}
		})
	}
}

// The hub's condition (a), the lockout half: a failed proof is a failed
// sign-in, and a locked account earns no grant and is told nothing new.
func TestPasskeyRecoveryFinishIsBehindTheLockout(t *testing.T) {
	s := passkeyRecoveryServer(t)
	logs := captureLogs(t)

	first := failPasskeyProof(t, s)
	if first.Code != http.StatusUnauthorized {
		t.Fatalf("failed proof = %d, want 401: %s", first.Code, first.Body.String())
	}
	if reason := lastForbiddenReason(logs()); reason != "credentials" {
		t.Errorf("failed proof logged auth.forbidden reason %v, want credentials", reason)
	}
	for range auth.MaxFailedLogins - 1 {
		failPasskeyProof(t, s)
	}
	if release, ok := s.authManager.BeginLoginAttempt(); ok {
		release(true)
		t.Fatal("repeated failed passkey proofs did not lock the account")
	}

	locked := failPasskeyProof(t, s)
	if locked.Code != http.StatusUnauthorized {
		t.Fatalf("finish while locked = %d, want 401", locked.Code)
	}
	if !strings.Contains(locked.Body.String(), "could not be verified") {
		t.Errorf("finish while locked answered %s, want the failed-proof answer", locked.Body.String())
	}
	if reason := lastForbiddenReason(logs()); reason != "locked" {
		t.Errorf("finish while locked logged auth.forbidden reason %v, want locked", reason)
	}
}

func TestPasskeyRecoveryUnknownGrantLogsForbidden(t *testing.T) {
	s := passkeyRecoveryServer(t)
	logs := captureLogs(t)
	body, err := json.Marshal(recovery.PasskeyCompleteRequest{Grant: "not-a-grant", Password: adminStateRecovered})
	if err != nil {
		t.Fatal(err)
	}
	if w := postRecovery(s, "/api/v1/recovery/passkey/complete", string(body)); w.Code != http.StatusUnauthorized {
		t.Fatalf("unknown grant = %d, want 401", w.Code)
	}
	if reason := lastForbiddenReason(logs()); reason != "credentials" {
		t.Errorf("unknown grant logged auth.forbidden reason %v, want credentials", reason)
	}
}

// The hub's conditions (c) and (d): complete pays no attention to a session
// the browser still holds, needs no CSRF token for it, and ends it along with
// every other session. Unlike file recovery, the second factors stay.
func TestPasskeyRecoveryCompleteIgnoresAndEndsSessions(t *testing.T) {
	s := passkeyRecoveryServer(t)
	held, err := s.sessions.Start("operator")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.sessions.Start("operator")
	if err != nil {
		t.Fatal(err)
	}
	cookieJar := httptest.NewRecorder()
	s.sessions.SetCookies(cookieJar, held)

	grant, err := s.passkeyGrants.Issue("operator", recoveryBrowserSecret)
	if err != nil {
		t.Fatal(err)
	}
	name, _ := passkeyCookieScope(passkey.Recovery)
	cookies := append(cookieJar.Result().Cookies(), &http.Cookie{Name: name, Value: recoveryBrowserSecret})
	body, err := json.Marshal(recovery.PasskeyCompleteRequest{Grant: grant.Grant, Password: adminStateRecovered})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/recovery/passkey/complete", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+held.Access)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("complete with a leftover session = %d: %s", w.Code, w.Body.String())
	}

	for label, tokens := range map[string]string{"held": held.Access, "other": other.Access} {
		if _, err = s.sessions.Authenticate(tokens); err == nil {
			t.Errorf("the %s session still authenticates after passkey recovery", label)
		}
	}
	if !s.authManager.TOTPEnabled() || !s.authManager.HasWebAuthnCredentials() {
		t.Error("passkey recovery dropped a second factor")
	}
	if err = s.authManager.CheckPassword(
		context.Background(),
		"192.0.2.1",
		"operator",
		adminStateRecovered,
	); err != nil {
		t.Errorf("recovered password: %v", err)
	}
}

// A file-trigger recovery voids a passkey proof earned before it.
func TestFileRecoveryVoidsAPasskeyGrant(t *testing.T) {
	s := passkeyRecoveryServer(t)
	grant, err := s.passkeyGrants.Issue("operator", recoveryBrowserSecret)
	if err != nil {
		t.Fatal(err)
	}
	token := openRecoveryWindow(t, s)
	if w := serveOn(s, http.MethodPost, "/api/v1/recovery/complete",
		recoveryBody(t, token, adminStateRecovered)); w.Code != http.StatusOK {
		t.Fatalf("recovery complete = %d: %s", w.Code, w.Body.String())
	}
	err = s.passkeyGrants.Redeem(context.Background(), grant.Grant, recoveryBrowserSecret,
		func(context.Context, string) error { return nil })
	if !errors.Is(err, recovery.ErrNoGrant) {
		t.Errorf("Redeem after file recovery = %v, want ErrNoGrant", err)
	}
}
