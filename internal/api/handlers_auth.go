// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/session"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// handleAuthLogout ends the browser session named by the request's access or
// refresh token, whichever is present, and expires both cookies either way.
// An access token that has already expired still names its session, so the
// refresh token cannot keep minting access tokens after the operator was told
// they had signed out.
func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	_, hasAccess := s.sessions.AccessToken(r)
	_, hasRefresh := s.sessions.RefreshToken(r)
	username := s.sessions.Logout(w, r)
	if username == "" {
		// Nothing live to end; the cookies are expired all the same.
		cause := session.ErrInvalidToken
		if !hasAccess && !hasRefresh {
			cause = errMissingAuthToken
		}
		writeError(w, r, mapAuthError(cause))
		return
	}
	logging.AuditLogout(r.Context(), r, username)

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]any{
		"success": true,
		"message": "Logged out successfully",
	})
}

// handleAuthCSRF returns the current session's CSRF token, minting one
// on the first call after login. Subsequent calls for the same session
// return the same token until the session is rotated (next login) or the
// token expires. The token is required in the X-Csrf-Token header on
// every route that declares CSRF (routes.go).
//
// Authentication is required; the route declares Auth (routes.go). CSRF is not required to fetch a
// CSRF token (that would be a chicken-and-egg deadlock): a GET request
// short-circuits the CSRF middleware via the safe-method check.
//
// Route: GET /api/v1/auth/csrf-token  (also reachable at the legacy
//
//	/api/v1/auth/csrf path for backwards compatibility).
func (s *Server) handleAuthCSRF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	sessionID, ok := s.csrfSessionKey(r)
	if !ok {
		writeError(w, r, mapAuthError(errMissingAuthToken))
		return
	}

	token, err := s.csrfManager.GetOrCreate(sessionID)
	if err != nil {
		writeError(w, r, err)
		return
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]string{
		"token": token,
	})
}

// handleAuthRefresh redeems a refresh token for a new access token and a new
// refresh token: each refresh token works once, and the session keeps its
// original end. The cookie comes first; an API client sends the token in the
// body and gets the rotated one back in the body.
func (s *Server) handleAuthRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	refreshToken, ok := s.sessions.RefreshToken(r)
	if !ok {
		var req AuthRefreshRequest
		if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
			return // Error already written.
		}
		if !validateStruct(w, r, &req) {
			return
		}
		refreshToken = req.RefreshToken
	}

	tokens, err := s.sessions.Refresh(refreshToken)
	if err != nil {
		logging.AuditTokenInvalid(r.Context(), r, "refresh token: "+err.Error())
		writeError(w, r, mapAuthError(err))
		return
	}
	s.sessions.SetCookies(w, tokens)
	logging.AuditTokenRefresh(r.Context(), r, "")
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, loginResponse(tokens))
}

// openSession starts a session for username after a completed login, sets
// its cookies and answers with the token pair.
func (s *Server) openSession(w http.ResponseWriter, r *http.Request, username string) bool {
	tokens, err := s.sessions.Start(username)
	if err != nil {
		writeError(w, r, err)
		return false
	}
	s.sessions.SetCookies(w, tokens)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, loginResponse(tokens))
	return true
}

func loginResponse(t session.Tokens) AuthLoginResponse {
	return AuthLoginResponse{
		Token:        t.Access,
		RefreshToken: t.Refresh,
		ExpiresAt:    t.AccessExpires.Unix(),
	}
}
