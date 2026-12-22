// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

type passkeyListEntry struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// send serves one signed-in request: with a step-up token when stepUp, else
// with only the CSRF header.
func (f *passkeyFixture) send(t *testing.T, method, path, body string, stepUp bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if stepUp {
		authorizeStepUp(t, f.server, req, f.token)
	} else {
		authorizeWithCSRF(t, f.server, req, f.token)
	}
	w := httptest.NewRecorder()
	f.server.ServeHTTP(w, req)
	return w
}

func (f *passkeyFixture) list(t *testing.T) []passkeyListEntry {
	t.Helper()
	w := f.send(t, http.MethodGet, "/api/v1/auth/webauthn/credentials", "", false)
	requireStatus(t, w, http.StatusOK)
	var entries []passkeyListEntry
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestPasskeyManagement(t *testing.T) {
	f := newPasskeyFixture(t)
	if got := f.list(t); len(got) != 0 {
		t.Fatalf("fresh account lists %d passkeys, want 0", len(got))
	}
	enrolPasskey(t, f)

	entries := f.list(t)
	if len(entries) != 1 || entries[0].Name != "Test key" || entries[0].CreatedAt.IsZero() ||
		entries[0].LastUsedAt != nil {
		t.Fatalf("list = %+v, want one unused passkey named Test key", entries)
	}
	id := entries[0].ID
	item := "/api/v1/auth/webauthn/credentials/" + id

	tests := []struct {
		name   string
		method string
		path   string
		body   string
		stepUp bool
		want   int
		field  string
	}{
		{"rename", http.MethodPost, item + "/rename", `{"name":"Laptop"}`, false, http.StatusNoContent, ""},
		{
			"rename to an empty name",
			http.MethodPost,
			item + "/rename",
			`{"name":""}`,
			false,
			http.StatusBadRequest,
			"name",
		},
		{
			"rename an unknown passkey", http.MethodPost, "/api/v1/auth/webauthn/credentials/AAAA/rename",
			`{"name":"x"}`, false, http.StatusNotFound, "",
		},
		{"remove without the password", http.MethodDelete, item, "", false, http.StatusForbidden, "X-Stem-Step-Up"},
		{
			"remove an unknown passkey", http.MethodDelete, "/api/v1/auth/webauthn/credentials/AAAA", "", true,
			http.StatusNotFound, "",
		},
		{"remove the last passkey", http.MethodDelete, item, "", true, http.StatusNoContent, ""},
		{"remove it again", http.MethodDelete, item, "", true, http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		w := f.send(t, tt.method, tt.path, tt.body, tt.stepUp)
		if w.Code != tt.want {
			t.Fatalf("%s: status = %d, want %d: %s", tt.name, w.Code, tt.want, w.Body.String())
		}
		if tt.field != "" {
			var refusal struct {
				Field string `json:"field"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &refusal); err != nil || refusal.Field != tt.field {
				t.Errorf("%s: field = %q (%v), want %q", tt.name, refusal.Field, err, tt.field)
			}
		}
		if tt.name == "rename" {
			if got := f.list(t); got[0].Name != "Laptop" {
				t.Errorf("name after rename = %q, want Laptop", got[0].Name)
			}
		}
	}
	if got := f.list(t); len(got) != 0 {
		t.Errorf("list after removal = %+v, want empty", got)
	}
}

func TestFactorBeginNeedsStepUp(t *testing.T) {
	f := newPasskeyFixture(t)
	for _, path := range []string{"/api/v1/auth/totp/setup", "/api/v1/auth/webauthn/register/begin"} {
		w := f.send(t, http.MethodPost, path, "", false)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"field":"X-Stem-Step-Up"`) {
			t.Errorf("%s without a step-up = %d %s, want 403 on X-Stem-Step-Up", path, w.Code, w.Body.String())
		}
	}
}

// TestTOTPConfirmFromAnotherSession: an enrolment begun in one browser
// session cannot be confirmed from another (roots v0.66.0 binding).
func TestTOTPConfirmFromAnotherSession(t *testing.T) {
	f := newPasskeyFixture(t)
	w := f.send(t, http.MethodPost, "/api/v1/auth/totp/setup", "", true)
	requireStatus(t, w, http.StatusOK)
	var enrolment struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &enrolment); err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(enrolment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	verify := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/totp/verify",
			bytes.NewBufferString(`{"code":"`+code+`"}`))
		req.Header.Set("Content-Type", "application/json")
		authorizeWithCSRF(t, f.server, req, token)
		rec := httptest.NewRecorder()
		f.server.ServeHTTP(rec, req)
		return rec.Code
	}
	other, _ := getAuthToken(t, f.server)
	if got := verify(other); got == http.StatusOK {
		t.Fatal("another session confirmed the enrolment")
	}
	if got := verify(f.token); got != http.StatusOK {
		t.Fatalf("the staging session's confirm = %d, want 200", got)
	}
}
