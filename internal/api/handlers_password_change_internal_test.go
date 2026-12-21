// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/session"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const changedPassword = "copper meadow thistle anchor drift"

func changePassword(t *testing.T, s *Server, bearer, current, next string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(PasswordChangeRequest{CurrentPassword: current, NewPassword: next})
	if err != nil {
		t.Fatal(err)
	}
	return post(t, s, "/api/v1/auth/password", bearer, string(body), nil)
}

// passwordIs reports whether plaintext is the account's password now. It
// checks the hash directly, so it never counts toward the sign-in lock.
func passwordIs(t *testing.T, s *Server, plaintext string) bool {
	t.Helper()
	ok, err := password.Verify(s.authManager.GetPasswordHash(), plaintext)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	return ok
}

func TestChangePasswordRefusals(t *testing.T) {
	tests := []struct {
		name      string
		bearer    func(t *testing.T, s *Server, browser string) string
		current   string
		next      string
		wantCode  int
		wantError apierr.Code
		wantField string
	}{
		{
			name:      "wrong current password",
			current:   "not the password at all",
			next:      changedPassword,
			wantCode:  http.StatusForbidden,
			wantError: apierr.PermissionDenied,
			wantField: "password",
		},
		{
			name:      "new password too short",
			current:   stepUpPassword,
			next:      "short",
			wantCode:  http.StatusBadRequest,
			wantError: apierr.InvalidInput,
			wantField: "newPassword",
		},
		{
			name:      "new password built from the product name",
			current:   stepUpPassword,
			next:      "stemstemstemstem",
			wantCode:  http.StatusBadRequest,
			wantError: apierr.InvalidInput,
			wantField: "newPassword",
		},
		{
			name:      "new password is the current one",
			current:   stepUpPassword,
			next:      stepUpPassword,
			wantCode:  http.StatusBadRequest,
			wantError: apierr.InvalidInput,
			wantField: "newPassword",
		},
		{
			name: "local command-line credential",
			bearer: func(t *testing.T, s *Server, _ string) string {
				t.Helper()
				local, err := s.sessions.IssueLocal(stepUpAdmin)
				if err != nil {
					t.Fatalf("IssueLocal: %v", err)
				}
				return local.Token
			},
			current:   stepUpPassword,
			next:      changedPassword,
			wantCode:  http.StatusForbidden,
			wantError: apierr.PermissionDenied,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, browser := stepUpServer(t)
			caller := browser
			if tc.bearer != nil {
				caller = tc.bearer(t, s, browser)
			}
			w := changePassword(t, s, caller, tc.current, tc.next)
			body := requireActionable(t, w, tc.wantCode, tc.wantError)
			if body.Field != tc.wantField {
				t.Fatalf("field = %q, want %q", body.Field, tc.wantField)
			}
			if strings.Contains(w.Body.String(), tc.current) || strings.Contains(w.Body.String(), tc.next) {
				t.Fatal("the refusal echoes a password")
			}
			if !passwordIs(t, s, stepUpPassword) {
				t.Fatal("a refused change replaced the password")
			}
			if _, err := s.sessions.Authenticate(browser); err != nil {
				t.Fatalf("a refused change ended the session: %v", err)
			}
		})
	}
}

func TestChangePasswordEndsOtherSessionsAndKeepsTheCaller(t *testing.T) {
	s, caller := stepUpServer(t)
	other, err := s.sessions.Start(stepUpAdmin)
	if err != nil {
		t.Fatalf("second session: %v", err)
	}

	w := changePassword(t, s, caller, stepUpPassword, changedPassword)
	if w.Code != http.StatusOK {
		t.Fatalf("change: %d %s", w.Code, w.Body.String())
	}
	var resp PasswordChangeResponse
	if decodeErr := json.Unmarshal(w.Body.Bytes(), &resp); decodeErr != nil || !resp.SignedIn {
		t.Fatalf("response %q: %v, want signedIn", w.Body.String(), decodeErr)
	}
	if !passwordIs(t, s, changedPassword) {
		t.Fatal("the new password is not in effect")
	}
	for name, access := range map[string]string{"other session": other.Access, "caller's old token": caller} {
		if _, authErr := s.sessions.Authenticate(access); !errors.Is(authErr, session.ErrInvalidToken) {
			t.Fatalf("%s: Authenticate = %v, want ErrInvalidToken", name, authErr)
		}
	}

	// The response cookies are the caller's new session.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
	}
	claims, err := s.sessions.AuthenticateRequest(req)
	if err != nil {
		t.Fatalf("new session cookie refused: %v", err)
	}
	if claims.Username != stepUpAdmin || claims.Epoch != s.authManager.Epoch(stepUpAdmin) {
		t.Fatalf("new session = %+v, want %s on the current epoch", claims, stepUpAdmin)
	}
}

func TestChangePasswordWrongPasswordCountsTowardTheLock(t *testing.T) {
	s, bearer := stepUpServer(t)
	for range auth.MaxFailedLogins {
		w := changePassword(t, s, bearer, "not the password at all", changedPassword)
		requireActionable(t, w, http.StatusForbidden, apierr.PermissionDenied)
	}
	err := s.authManager.CheckPassword(t.Context(), "192.0.2.1", stepUpAdmin, stepUpPassword)
	if !errors.Is(err, lockout.ErrLocked) {
		t.Fatalf("sign-in after %d wrong changes = %v, want ErrLocked", auth.MaxFailedLogins, err)
	}
}
