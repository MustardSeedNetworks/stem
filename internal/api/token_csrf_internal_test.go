// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
)

// What lifts the CSRF check is a token that was accepted, never a header that
// looks like one: a page can add a header of its own, but not a valid token.
func TestOnlyAnAcceptedTokenLiftsTheCSRFCheck(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	SeedAdminForTest(t, "admin", "a long enough passphrase")
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	tokens, err := s.sessions.Start("admin")
	if err != nil {
		t.Fatal(err)
	}
	request := func() *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/settings", nil)
		r.AddCookie(&http.Cookie{Name: "stem_access", Value: tokens.Access})
		return r
	}
	want, checked := s.csrfSessionKey(request())
	if !checked {
		t.Fatal("a live session is not checked for CSRF")
	}

	forged := request()
	forged.Header.Set("Authorization", "Bearer "+apitoken.Prefix+strings.Repeat("0", 64))
	if key, still := s.csrfSessionKey(forged); !still || key != want {
		t.Error("SECURITY: a made-up token lifts the CSRF check of the session beside it")
	}

	admitted := request()
	admitted = admitted.WithContext(context.WithValue(admitted.Context(), apiTokenKey{}, apitoken.Token{ID: "t"}))
	if _, still := s.csrfSessionKey(admitted); still {
		t.Error("an accepted token is still checked for the CSRF token of a session it replaces")
	}
}
