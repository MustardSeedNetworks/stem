// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

// Auth test constants.
const (
	authTestUsername = "testadmin"
	authTestPassword = "testpass123"
)

// setupAuthTestServer creates a server with test credentials configured.
func setupAuthTestServer(t testing.TB) *api.Server {
	t.Helper()
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	api.SeedAdminForTest(t, authTestUsername, authTestPassword)

	s, err := api.NewServer(api.ListenAddr{Port: 8444}, api.InterfacesForTest(t))
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	// Entitlement is a test input: install a Professional trial so these
	// tests exercise handler behaviour rather than whatever activation
	// state the developer's ~/.config/stem happens to hold.
	s.UseLicenseForTest(proLicense(t))
	return s
}

// authorizeWithCSRF stamps both the Authorization: Bearer header and the
// X-Csrf-Token header on a test request that targets a CSRF-protected
// endpoint. The CSRF token is minted directly against the server's
// CSRFManager for the session ID embedded in jwt (the JWT payload
// segment). Tests covering state-changing endpoints under
// /api/v1/* must use this helper after the Wave 1 fail-closed change
// (#87) — naked Bearer requests now 403.
func authorizeWithCSRF(t testing.TB, s *api.Server, req *http.Request, jwt string) {
	t.Helper()
	req.Header.Set("Authorization", "Bearer "+jwt)
	sessionID := api.SessionIDFromJWTForTest(jwt)
	if sessionID == "" {
		t.Fatalf("authorizeWithCSRF: empty session ID from JWT")
	}
	csrfToken, err := s.CSRFManagerForTest().GetOrCreate(sessionID)
	if err != nil {
		t.Fatalf("authorizeWithCSRF: GetOrCreateToken: %v", err)
	}
	req.Header.Set("X-Csrf-Token", csrfToken)
}

// authorizeStepUp is authorizeWithCSRF plus a step-up token minted for the
// same session, for a route that asks for the password again.
func authorizeStepUp(t testing.TB, s *api.Server, req *http.Request, jwt string) {
	t.Helper()
	stepUp := httptest.NewRequest(http.MethodPost, "/api/v1/auth/step-up",
		bytes.NewBufferString(fmt.Sprintf(`{"password":%q}`, authTestPassword)))
	stepUp.Header.Set("Content-Type", "application/json")
	authorizeWithCSRF(t, s, stepUp, jwt)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, stepUp)
	if w.Code != http.StatusOK {
		t.Fatalf("step-up: %d %s", w.Code, w.Body.String())
	}
	var grant struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &grant); err != nil || grant.Token == "" {
		t.Fatalf("step-up grant %s: %v", w.Body.String(), err)
	}
	authorizeWithCSRF(t, s, req, jwt)
	req.Header.Set(api.StepUpHeader, grant.Token)
}

// getAuthToken performs login and returns both access and refresh tokens.
func getAuthToken(t *testing.T, s *api.Server) (string, string) {
	t.Helper()
	body := bytes.NewBufferString(
		fmt.Sprintf(`{"username":"%s","password":"%s"}`, authTestUsername, authTestPassword),
	)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("Expected login status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	if err != nil {
		t.Fatalf("Failed to decode login response: %v", err)
	}

	token, ok := resp["token"].(string)
	if !ok || token == "" {
		t.Fatalf("Login response missing token: %v", resp)
	}

	refreshToken, _ := resp["refreshToken"].(string)
	return token, refreshToken
}

// TestHandleAuthLogout tests the POST /api/v1/auth/logout endpoint.
func TestHandleAuthLogout(t *testing.T) {
	// Each subtest gets a fresh server to avoid rate limit interference.

	t.Run("successful logout", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		authorizeWithCSRF(t, s, req, token)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		err := json.Unmarshal(w.Body.Bytes(), &resp)
		if err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		if resp["success"] != true {
			t.Errorf("Expected success: true, got %v", resp["success"])
		}
		if resp["message"] == "" {
			t.Error("Expected message in response")
		}
	})

	t.Run("logout without token", func(t *testing.T) {
		s := setupAuthTestServer(t)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("Expected status 401, got %d", w.Code)
		}
	})

	t.Run("logout with invalid token", func(t *testing.T) {
		s := setupAuthTestServer(t)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		req.Header.Set("Authorization", "Bearer invalid-token-string")
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("Expected status 401, got %d", w.Code)
		}
	})

	t.Run("logout method not allowed", func(t *testing.T) {
		s := setupAuthTestServer(t)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/logout", nil)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status 405, got %d", w.Code)
		}
	})

	t.Run("token revoked after logout", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		// Logout.
		logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		authorizeWithCSRF(t, s, logoutReq, token)
		logoutW := httptest.NewRecorder()
		s.ServeHTTP(logoutW, logoutReq)

		if logoutW.Code != http.StatusOK {
			t.Fatalf("Logout failed: %d", logoutW.Code)
		}

		// Try to use revoked token. CSRF token for this session is
		// still in the map (logout does not revoke CSRF — it revokes
		// the JWT), so we attach it and expect 401 from the auth layer
		// downstream of CSRF validation.
		testReq := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/test/start",
			bytes.NewBufferString(`{"tests":[{"testType":"throughput"}]}`),
		)
		authorizeWithCSRF(t, s, testReq, token)
		testW := httptest.NewRecorder()
		s.ServeHTTP(testW, testReq)

		if testW.Code != http.StatusUnauthorized {
			t.Errorf("Expected revoked token to return 401, got %d", testW.Code)
		}
	})
}

// TestHandleAuthRefresh_Success tests successful refresh token flow.
func TestHandleAuthRefresh_Success(t *testing.T) {
	s := setupAuthTestServer(t)
	_, refreshToken := getAuthToken(t, s)
	if refreshToken == "" {
		t.Skip("Refresh token not provided by login")
	}

	body := bytes.NewBufferString(fmt.Sprintf(`{"refreshToken":"%s"}`, refreshToken))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", body)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	if err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	newToken, ok := resp["token"].(string)
	if !ok || newToken == "" {
		t.Error("Expected new token in response")
	}
}

// TestHandleAuthRefresh_InvalidCases tests various invalid refresh scenarios.
func TestHandleAuthRefresh_InvalidCases(t *testing.T) {
	tests := []struct {
		name           string
		body           string
		expectedStatus int
	}{
		{"invalid token", `{"refreshToken":"invalid-refresh-token"}`, http.StatusUnauthorized},
		{"empty token", `{"refreshToken":""}`, http.StatusBadRequest}, // Empty token is a bad request
		{"invalid JSON", `{invalid json}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := setupAuthTestServer(t)
			body := bytes.NewBufferString(tt.body)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", body)
			w := httptest.NewRecorder()

			s.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, w.Code)
			}
		})
	}
}

// TestHandleAuthRefresh_AccessTokenMisuse tests using access token for refresh.
func TestHandleAuthRefresh_AccessTokenMisuse(t *testing.T) {
	s := setupAuthTestServer(t)
	accessToken, _ := getAuthToken(t, s)

	body := bytes.NewBufferString(fmt.Sprintf(`{"refreshToken":"%s"}`, accessToken))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", body)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	// Should fail because access tokens can't be used for refresh.
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 when using access token for refresh, got %d", w.Code)
	}
}

// TestHandleAuthRefresh_MethodNotAllowed tests that GET is not allowed.
func TestHandleAuthRefresh_MethodNotAllowed(t *testing.T) {
	s := setupAuthTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/refresh", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("Expected status 405, got %d", w.Code)
	}
}

// A browser with no cookies has no session to renew; 401 is what makes the page
// show sign-in.
func TestHandleAuthRefresh_NoToken(t *testing.T) {
	s := setupAuthTestServer(t)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil))

	if w.Code != http.StatusUnauthorized {
		t.Errorf("refresh with no token = %d, want 401: %s", w.Code, w.Body.String())
	}
}

// The browser keeps the cookies of a session the daemon ended. The refresh must
// say the session is over, or the page never shows sign-in.
func TestHandleAuthRefresh_BothCookiesOfADeadSession(t *testing.T) {
	s := setupAuthTestServer(t)
	access, refresh := getAuthToken(t, s)
	send := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.AddCookie(&http.Cookie{Name: "stem_refresh", Value: refresh})
		if path == "/api/v1/auth/refresh" {
			req.AddCookie(&http.Cookie{Name: "stem_access", Value: access})
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}

	// While the session lives, a page on another origin must not renew it.
	if w := send("/api/v1/auth/refresh"); w.Code != http.StatusForbidden {
		t.Fatalf("refresh of a live session without its CSRF token = %d, want 403", w.Code)
	}
	if w := send("/api/v1/auth/logout"); w.Code != http.StatusOK {
		t.Fatalf("logout = %d: %s", w.Code, w.Body.String())
	}
	if w := send("/api/v1/auth/refresh"); w.Code != http.StatusUnauthorized {
		t.Errorf("refresh of an ended session = %d, want 401: %s", w.Code, w.Body.String())
	}
}

// A tab that presents the token another tab has just spent gets no session, and
// must not delete the one the other tab was given.
func TestHandleAuthRefresh_JustRotatedByAnotherTab(t *testing.T) {
	s := setupAuthTestServer(t)
	_, token := getAuthToken(t, s)
	refresh := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		req.AddCookie(&http.Cookie{Name: "stem_refresh", Value: token})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}

	if w := refresh(); w.Code != http.StatusOK {
		t.Fatalf("first refresh = %d, want 200: %s", w.Code, w.Body.String())
	}
	w := refresh()
	if w.Code != http.StatusConflict {
		t.Fatalf("refresh with the token just spent = %d, want 409: %s", w.Code, w.Body.String())
	}
	if set := w.Result().Cookies(); len(set) != 0 {
		t.Errorf("the refused refresh set cookies: %v", set)
	}
}

// TestAuthLoginResponse tests the login response structure.
func TestAuthLoginResponse(t *testing.T) {
	s := setupAuthTestServer(t)

	body := bytes.NewBufferString(
		fmt.Sprintf(`{"username":"%s","password":"%s"}`, authTestUsername, authTestPassword),
	)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", w.Code)
	}

	var resp map[string]any
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	if err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Check required fields.
	if _, ok := resp["token"]; !ok {
		t.Error("Response missing 'token' field")
	}
	if _, ok := resp["expiresAt"]; !ok {
		t.Error("Response missing 'expiresAt' field")
	}
}

// TestHandleAuthCSRF tests the GET /api/v1/auth/csrf-token endpoint.
func TestHandleAuthCSRF(t *testing.T) {
	t.Run("requires authentication", func(t *testing.T) {
		s := setupAuthTestServer(t)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		// CSRF endpoint requires authentication.
		if w.Code != http.StatusUnauthorized {
			t.Errorf("Expected status 401 without auth, got %d", w.Code)
		}
	})

	t.Run("success with valid token", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]any
		err := json.Unmarshal(w.Body.Bytes(), &resp)
		if err != nil {
			t.Fatalf("Failed to decode response: %v", err)
		}

		// Should have token field.
		csrfToken, ok := resp["token"].(string)
		if !ok || csrfToken == "" {
			t.Error("Expected 'token' field in response")
		}
	})

	t.Run("method not allowed for POST", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/csrf-token", nil)
		authorizeWithCSRF(t, s, req, token)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status 405 for POST, got %d", w.Code)
		}
	})

	t.Run("method not allowed for PUT", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		req := httptest.NewRequest(http.MethodPut, "/api/v1/auth/csrf-token", nil)
		authorizeWithCSRF(t, s, req, token)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status 405 for PUT, got %d", w.Code)
		}
	})

	t.Run("method not allowed for DELETE", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		req := httptest.NewRequest(http.MethodDelete, "/api/v1/auth/csrf-token", nil)
		authorizeWithCSRF(t, s, req, token)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("Expected status 405 for DELETE, got %d", w.Code)
		}
	})

	t.Run("invalid token", func(t *testing.T) {
		s := setupAuthTestServer(t)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
		req.Header.Set("Authorization", "Bearer invalid-token-string")
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("Expected status 401 for invalid token, got %d", w.Code)
		}
	})

	t.Run("content type is JSON", func(t *testing.T) {
		s := setupAuthTestServer(t)
		token, _ := getAuthToken(t, s)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()

		s.ServeHTTP(w, req)

		contentType := w.Header().Get("Content-Type")
		if !strings.HasPrefix(contentType, "application/json") {
			t.Errorf("Expected Content-Type 'application/json', got '%s'", contentType)
		}
	})
}

// fetchCSRFToken issues a GET to the canonical Wave 1 endpoint
// /api/v1/auth/csrf-token and returns the token string from the JSON
// response body. Fails the test if the call doesn't return 200.
func fetchCSRFToken(t *testing.T, s *api.Server, jwt string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
	req.Header.Set("Authorization", "Bearer "+jwt)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("fetch csrf-token: %d %s", w.Code, w.Body.String())
	}
	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode csrf-token: %v", err)
	}
	return resp["token"]
}

// TestHandleAuthCSRFToken_Unauthenticated asserts that the canonical
// Wave 1 endpoint (#87) returns 401 when called without a session.
func TestHandleAuthCSRFToken_Unauthenticated(t *testing.T) {
	s := setupAuthTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 without auth, got %d", w.Code)
	}
}

// TestHandleAuthCSRFToken_Authenticated asserts that the canonical Wave
// 1 endpoint (#87) returns a non-empty token for an authenticated
// session.
func TestHandleAuthCSRFToken_Authenticated(t *testing.T) {
	s := setupAuthTestServer(t)
	token, _ := getAuthToken(t, s)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	csrfToken, ok := resp["token"].(string)
	if !ok || csrfToken == "" {
		t.Errorf("expected non-empty 'token' field, got %v", resp)
	}
}

// TestHandleAuthCSRFToken_RepeatedCallsReturnSameToken asserts that the
// canonical Wave 1 endpoint (#87) returns the same CSRF token across
// multiple GETs within the same session — the UI is allowed to cache
// the token and reuse it until next login or expiry.
func TestHandleAuthCSRFToken_RepeatedCallsReturnSameToken(t *testing.T) {
	s := setupAuthTestServer(t)
	token, _ := getAuthToken(t, s)

	first := fetchCSRFToken(t, s, token)
	second := fetchCSRFToken(t, s, token)
	if first == "" {
		t.Fatal("expected non-empty token")
	}
	if first != second {
		t.Errorf(
			"expected same CSRF token across calls for the same session; got %q then %q",
			first, second,
		)
	}
}

// TestHandleAuthCSRFToken_LoginRotatesToken asserts that a fresh login
// revokes the CSRF token bound to whatever session ID the new JWT
// payload decodes to (#87). The new session must start without a CSRF
// token; the UI is expected to call /api/v1/auth/csrf-token after
// logging in.
func TestHandleAuthCSRFToken_LoginRotatesToken(t *testing.T) {
	s := setupAuthTestServer(t)

	first, _ := getAuthToken(t, s)
	firstToken := fetchCSRFToken(t, s, first)

	firstSessionID := api.SessionIDFromJWTForTest(first)
	if firstSessionID == "" {
		t.Fatal("expected non-empty session ID from JWT")
	}
	// After fetching, the first session has a usable CSRF token.
	if err := s.CSRFManagerForTest().Validate(firstSessionID, firstToken); err != nil {
		t.Fatalf("first session should have a valid CSRF token after fetch: %v", err)
	}

	// Log in a second time. handleAuthLogin revokes the CSRF token for the
	// new session ID, so the new session must start without a usable token:
	// distinct from the first session, and rejecting the first session's
	// token (per-session isolation).
	second, _ := getAuthToken(t, s)
	secondSessionID := api.SessionIDFromJWTForTest(second)
	if secondSessionID == "" {
		t.Fatal("expected non-empty session ID from second JWT")
	}
	if secondSessionID == firstSessionID {
		t.Fatal("two logins must yield distinct session IDs")
	}
	if err := s.CSRFManagerForTest().Validate(secondSessionID, firstToken); err == nil {
		t.Error("second session must not accept the first session's CSRF token")
	}
}

// TestAuthRoutesRegistered verifies auth endpoint routes are registered.
func TestAuthRoutesRegistered(t *testing.T) {
	s := setupAuthTestServer(t)

	routes := []struct {
		path   string
		method string
	}{
		{"/api/v1/auth/login", http.MethodPost},
		{"/api/v1/auth/logout", http.MethodPost},
		{"/api/v1/auth/refresh", http.MethodPost},
		{"/api/v1/auth/csrf-token", http.MethodGet},
		{"/api/v1/auth/csrf-token", http.MethodGet},
	}

	for _, route := range routes {
		t.Run(fmt.Sprintf("%s %s", route.method, route.path), func(t *testing.T) {
			req := httptest.NewRequest(route.method, route.path, nil)
			w := httptest.NewRecorder()

			s.ServeHTTP(w, req)

			// Should not be 404.
			if w.Code == http.StatusNotFound {
				t.Errorf("Route %s %s returned 404", route.method, route.path)
			}
		})
	}
}

// BenchmarkHandleAuthCSRF benchmarks the CSRF token endpoint.
func BenchmarkHandleAuthCSRF(b *testing.B) {
	api.SeedAdminForTest(b, "benchuser", "benchpass123")

	s, err := api.NewServer(api.ListenAddr{Port: 8444}, api.InterfacesForTest(b))
	if err != nil {
		b.Fatalf("NewServer() error: %v", err)
	}
	b.Cleanup(func() { _ = s.Shutdown() })

	// Get token once.
	body := bytes.NewBufferString(`{"username":"benchuser","password":"benchpass123"}`)
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
	loginW := httptest.NewRecorder()
	s.ServeHTTP(loginW, loginReq)

	var resp map[string]any
	_ = json.Unmarshal(loginW.Body.Bytes(), &resp)
	token, _ := resp["token"].(string)

	b.ResetTimer()

	for b.Loop() {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/csrf-token", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
	}
}

// TestLogoutRevokesTheRefreshToken: signing out must end the session even
// when the access token has already expired and only the refresh cookie is
// left. Afterwards that refresh token mints nothing.
func TestLogoutRevokesTheRefreshToken(t *testing.T) {
	s := setupAuthTestServer(t)
	_, refresh := getAuthToken(t, s)
	refreshCookie := &http.Cookie{Name: "stem_refresh", Value: refresh}

	logout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logout.AddCookie(refreshCookie)
	lw := httptest.NewRecorder()
	s.ServeHTTP(lw, logout)
	if lw.Code != http.StatusOK {
		t.Fatalf("logout with only a refresh cookie = %d: %s", lw.Code, lw.Body.String())
	}
	cleared := map[string]bool{}
	for _, c := range lw.Result().Cookies() {
		if c.MaxAge < 0 {
			cleared[c.Name] = true
		}
	}
	if !cleared["stem_access"] || !cleared["stem_refresh"] {
		t.Errorf("logout did not expire both cookies: %v", cleared)
	}

	again := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	again.AddCookie(refreshCookie)
	rw := httptest.NewRecorder()
	s.ServeHTTP(rw, again)
	if rw.Code != http.StatusUnauthorized {
		t.Errorf("refresh after logout = %d, want 401: the refresh token outlived the sign-out", rw.Code)
	}
	// The browser would otherwise present the dead cookies on every load.
	cleared = map[string]bool{}
	for _, c := range rw.Result().Cookies() {
		if c.MaxAge < 0 {
			cleared[c.Name] = true
		}
	}
	if !cleared["stem_access"] || !cleared["stem_refresh"] {
		t.Errorf("the refusal did not expire both cookies: %v", cleared)
	}
}

// A refresh hands back a new refresh token and the old one stops working: an
// API client that refreshes from the body must keep the rotated token.
func TestHandleAuthRefresh_RotatesTheRefreshToken(t *testing.T) {
	s := setupAuthTestServer(t)
	_, first := getAuthToken(t, s)

	refresh := func(token string) (int, api.AuthLoginResponse) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh",
			bytes.NewBufferString(fmt.Sprintf(`{"refreshToken":%q}`, token)))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		var resp api.AuthLoginResponse
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return w.Code, resp
	}

	code, resp := refresh(first)
	if code != http.StatusOK || resp.RefreshToken == "" || resp.RefreshToken == first {
		t.Fatalf("refresh = %d %+v, want 200 with a new refresh token", code, resp)
	}
	if code, _ = refresh(first); code != http.StatusConflict {
		t.Errorf("the rotated-away refresh token: status %d, want 409", code)
	}
	if code, _ = refresh(resp.RefreshToken); code != http.StatusOK {
		t.Errorf("the rotated refresh token: status %d, want 200", code)
	}
}
