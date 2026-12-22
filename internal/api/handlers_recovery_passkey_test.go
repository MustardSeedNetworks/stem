// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/MustardSeedNetworks/roots/pkg/passkey/passkeytest"
	"github.com/MustardSeedNetworks/roots/pkg/recovery"
)

const (
	recoveryCookieName = "stem_passkey_recovery"
	recoveryCookiePath = "/api/v1/recovery/passkey/"
	recoveredPassword  = "correct horse battery staple recovered"
)

// lastCookie is the last Set-Cookie for name: finish clears the ceremony
// cookie and then sets the grant's, and the browser keeps the last.
func lastCookie(t *testing.T, w *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	var found *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			found = c
		}
	}
	if found == nil {
		t.Fatalf("no %s cookie in %v", name, w.Result().Cookies())
	}
	return found
}

func beginPasskeyRecovery(t *testing.T, f *passkeyFixture) (string, *http.Cookie) {
	t.Helper()
	w := f.post(t, "/api/v1/recovery/passkey/begin", []byte(`{}`), false, nil)
	requireStatus(t, w, http.StatusOK)
	cookie := ceremonyCookie(t, w, recoveryCookieName, recoveryCookiePath)
	var assertion protocol.CredentialAssertion
	if err := json.Unmarshal(w.Body.Bytes(), &assertion); err != nil {
		t.Fatal(err)
	}
	if len(assertion.Response.AllowedCredentials) != 0 {
		t.Error("recovery is username-free and must name no credentials")
	}
	return assertion.Response.Challenge.String(), cookie
}

// provePasskey runs begin and finish and returns the grant and the cookie the
// browser holds afterwards.
func provePasskey(t *testing.T, f *passkeyFixture, a *passkeytest.Authenticator) (recovery.PasskeyGrant, *http.Cookie) {
	t.Helper()
	challenge, cookie := beginPasskeyRecovery(t, f)
	w := f.post(t, "/api/v1/recovery/passkey/finish", a.Assert(t, challenge, a.Handle), false, cookie)
	requireStatus(t, w, http.StatusOK)
	var grant recovery.PasskeyGrant
	if err := json.Unmarshal(w.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	if grant.Grant == "" || grant.ExpiresAt.IsZero() {
		t.Fatalf("grant = %+v, want a token and an expiry", grant)
	}
	held := lastCookie(t, w, recoveryCookieName)
	if held.Path != recoveryCookiePath || held.MaxAge <= 0 || !held.HttpOnly || !held.Secure ||
		held.SameSite != http.SameSiteStrictMode {
		t.Errorf(
			"grant cookie = %+v, want a live HttpOnly, Secure, SameSite=Strict cookie on %s",
			held,
			recoveryCookiePath,
		)
	}
	return grant, held
}

func completeRecovery(
	t *testing.T,
	f *passkeyFixture,
	grant, password string,
	cookie *http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(recovery.PasskeyCompleteRequest{Grant: grant, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return f.post(t, "/api/v1/recovery/passkey/complete", body, false, cookie)
}

func passwordLogin(f *passkeyFixture, password string) int {
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, authTestUsername, password)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	f.server.ServeHTTP(w, req)
	return w.Code
}

func TestPasskeyRecoveryResetsThePassword(t *testing.T) {
	f := newPasskeyFixture(t)
	authenticator := enrolPasskey(t, f)

	grant, cookie := provePasskey(t, f, authenticator)
	requireStatus(t, completeRecovery(t, f, grant.Grant, recoveredPassword, cookie), http.StatusOK)

	if _, err := f.server.SessionsForTest().Authenticate(f.token); err == nil {
		t.Error("a session issued before the reset still authenticates")
	}
	if code := passwordLogin(f, authTestPassword); code != http.StatusUnauthorized {
		t.Errorf("old password login = %d, want 401", code)
	}
	if code := passwordLogin(f, recoveredPassword); code != http.StatusOK {
		t.Errorf("new password login = %d, want 200", code)
	}
	if got := f.server.AuthManagerForTest().WebAuthnCredentialCount(); got != 1 {
		t.Errorf("WebAuthnCredentialCount() = %d, want the passkey kept", got)
	}

	// The grant is spent.
	requireStatus(t, completeRecovery(t, f, grant.Grant, recoveredPassword+"!", cookie), http.StatusUnauthorized)
}

func TestPasskeyRecoveryRefusals(t *testing.T) {
	f := newPasskeyFixture(t)
	authenticator := enrolPasskey(t, f)

	t.Run("passkey no account holds", func(t *testing.T) {
		challenge, cookie := beginPasskeyRecovery(t, f)
		body := authenticator.Assert(t, challenge, bytes.Repeat([]byte{7}, len(authenticator.Handle)))
		requireStatus(t, f.post(t, "/api/v1/recovery/passkey/finish", body, false, cookie), http.StatusUnauthorized)
	})

	t.Run("sign-in ceremony cannot finish a recovery", func(t *testing.T) {
		challenge, cookie := beginPasskeyLogin(t, f)
		forged := *cookie
		forged.Name = recoveryCookieName
		body := authenticator.Assert(t, challenge, authenticator.Handle)
		requireStatus(t, f.post(t, "/api/v1/recovery/passkey/finish", body, false, &forged), http.StatusBadRequest)
	})

	t.Run("unknown grant", func(t *testing.T) {
		_, cookie := provePasskey(t, f, authenticator)
		requireStatus(t, completeRecovery(t, f, "not-a-grant", recoveredPassword, cookie), http.StatusUnauthorized)
	})

	t.Run("grant from another browser", func(t *testing.T) {
		grant, _ := provePasskey(t, f, authenticator)
		requireStatus(t, completeRecovery(t, f, grant.Grant, recoveredPassword, nil), http.StatusUnauthorized)
	})

	t.Run("refused password keeps the grant", func(t *testing.T) {
		grant, cookie := provePasskey(t, f, authenticator)
		w := completeRecovery(t, f, grant.Grant, "short", cookie)
		requireStatus(t, w, http.StatusBadRequest)
		var problem struct {
			Field string `json:"field"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		if problem.Field != "password" {
			t.Errorf("field = %q, want password: %s", problem.Field, w.Body.String())
		}
		requireStatus(t, completeRecovery(t, f, grant.Grant, recoveredPassword, cookie), http.StatusOK)
	})
}

// A browser still holding a session, which is how a forgotten password often
// meets the sign-in page, recovers without a CSRF token.
func TestPasskeyRecoveryIgnoresALeftoverSession(t *testing.T) {
	f := newPasskeyFixture(t)
	authenticator := enrolPasskey(t, f)
	post := func(path string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+f.token)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		f.server.ServeHTTP(w, req)
		return w
	}
	w := post("/api/v1/recovery/passkey/begin", []byte(`{}`), nil)
	requireStatus(t, w, http.StatusOK)
	var assertion protocol.CredentialAssertion
	if err := json.Unmarshal(w.Body.Bytes(), &assertion); err != nil {
		t.Fatal(err)
	}
	cookie := ceremonyCookie(t, w, recoveryCookieName, recoveryCookiePath)
	body := authenticator.Assert(t, assertion.Response.Challenge.String(), authenticator.Handle)
	w = post("/api/v1/recovery/passkey/finish", body, cookie)
	requireStatus(t, w, http.StatusOK)
	var grant recovery.PasskeyGrant
	if err := json.Unmarshal(w.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	complete, err := json.Marshal(recovery.PasskeyCompleteRequest{Grant: grant.Grant, Password: recoveredPassword})
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(t, post("/api/v1/recovery/passkey/complete", complete, lastCookie(t, w, recoveryCookieName)),
		http.StatusOK)
}

func TestPasskeyRecoveryNeedsAnEnrolledPasskey(t *testing.T) {
	f := newPasskeyFixture(t)
	requireStatus(t, f.post(t, "/api/v1/recovery/passkey/begin", []byte(`{}`), false, nil),
		http.StatusUnprocessableEntity)
}
