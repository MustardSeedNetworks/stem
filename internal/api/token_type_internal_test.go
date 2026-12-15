// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The exposure in #1169 was at the HTTP edge, not in the token library: a
// refresh token presented as a Bearer credential authenticated every API
// request. This pins the edge, since that is what an attacker reaches.
func TestRequireAuthRejectsARefreshToken(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	SeedAdminForTest(t, "tokentypetest", "tokentypepass123")
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })

	tokens, err := s.sessions.Start("tokentypetest")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	refresh := tokens.Refresh

	req := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
	req.Header.Set("Authorization", "Bearer "+refresh)
	if authErr := s.requireAuth(req); authErr == nil {
		t.Error("requireAuth accepted a refresh token as an API credential")
	}

	// The credentials that should still work, so the fix is not a blanket
	// refusal: a browser session and the local CLI.
	cli, err := s.sessions.IssueLocal("tokentypetest")
	if err != nil {
		t.Fatalf("IssueLocal: %v", err)
	}
	pending, err := s.sessions.BeginSecondFactor("tokentypetest")
	if err != nil {
		t.Fatalf("BeginSecondFactor: %v", err)
	}
	for name, token := range map[string]string{"browser": tokens.Access, "cli": cli.Token} {
		okReq := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
		okReq.Header.Set("Authorization", "Bearer "+token)
		if authErr := s.requireAuth(okReq); authErr != nil {
			t.Errorf("requireAuth rejected the %s credential: %v", name, authErr)
		}
	}

	// A pending second-factor token proves only the password stage.
	pendingReq := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
	pendingReq.Header.Set("Authorization", "Bearer "+pending.Token)
	if authErr := s.requireAuth(pendingReq); authErr == nil {
		t.Error("requireAuth accepted a pending second-factor token")
	}
}
