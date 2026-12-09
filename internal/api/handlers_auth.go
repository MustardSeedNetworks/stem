// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/csrf"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// refreshMultiplier sets how much longer the refresh-token cookie lives than
// the access token: the refresh cookie expires after sessionDuration *
// refreshMultiplier. Shared by the login, refresh, and MFA auth handlers.
const refreshMultiplier = 24 // Refresh token lasts 24x longer than access token

// sessionIDFromJWT derives the CSRF session key from a raw access-token
// string, using the same sha256(bearer) keying as auth.GetSessionIDFromRequest
// so a token minted for a request (keyed off the cookie) can be revoked here by
// its access token. Returns "" for an empty token. This is the raw-token
// equivalent of auth.GetSessionIDFromRequest, which expects an [http.Request].
func sessionIDFromJWT(token string) string {
	if token == "" {
		return ""
	}
	return csrf.SessionKey(token)
}

// handleAuthLogout ends the session: it revokes the access token and the
// refresh token, whichever of them the request carries valid, and expires both
// cookies either way. An access token that has already expired must not leave
// the refresh token alive: that token would keep minting access tokens after
// the operator was told they had signed out.
func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	auth.ClearAuthCookies(w, s.cookieConfig)

	accessClaims, accessErr := s.extractClaims(r)
	if accessErr == nil {
		s.authManager.RevokeToken(accessClaims)
	}
	var refreshClaims *auth.Claims
	if token, err := auth.GetRefreshTokenFromCookie(r); err == nil && token != "" {
		if claims, validErr := s.authManager.ValidateRefreshToken(r.Context(), token); validErr == nil {
			refreshClaims = claims
			s.authManager.RevokeToken(claims)
		}
	}

	switch {
	case accessClaims != nil:
		logging.AuditLogout(r.Context(), r, accessClaims.Username)
	case refreshClaims != nil:
		logging.AuditLogout(r.Context(), r, refreshClaims.Username)
	default:
		// Nothing live to end; the cookies are expired all the same.
		writeError(w, r, mapAuthError(accessErr))
		return
	}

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

	// Get session ID from the access token.
	sessionID := auth.GetSessionIDFromRequest(r)
	if sessionID == "" {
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

// handleAuthRefresh exchanges a refresh token for a new access token.
// Supports both cookie-based and request body refresh tokens.
func (s *Server) handleAuthRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	// Try to get refresh token from cookie first (most secure), then request body.
	var refreshToken string

	// Try cookie first.
	token, cookieErr := auth.GetRefreshTokenFromCookie(r)
	if cookieErr == nil && token != "" {
		refreshToken = token
	} else {
		// Fallback to request body for API clients.
		var req AuthRefreshRequest
		if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
			return // Error already written.
		}
		if !validateStruct(w, r, &req) {
			return
		}
		refreshToken = req.RefreshToken
	}

	accessToken, err := s.authManager.RefreshAccessToken(r.Context(), refreshToken)
	if err != nil {
		// Audit log the token refresh failure.
		logging.AuditTokenInvalid(r.Context(), r, "refresh token: "+err.Error())
		writeError(w, r, mapAuthError(err))
		return
	}

	// Set new access token cookie.
	sessionDuration := s.authManager.SessionDuration()
	auth.SetAccessTokenCookie(w, accessToken, sessionDuration, s.cookieConfig)

	// Audit log the successful token refresh.
	logging.AuditTokenRefresh(r.Context(), r, "")

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, AuthLoginResponse{
		Token:        accessToken,
		RefreshToken: "",
		ExpiresAt:    time.Now().Add(sessionDuration).Unix(),
	})
}
