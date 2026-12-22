// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// maxTokenRequestBody caps the body that creates a token.
const maxTokenRequestBody = 4 << 10

// APITokenRequest is the body of POST /api/v1/tokens.
type APITokenRequest struct {
	Name  string         `json:"name"`
	Scope apitoken.Scope `json:"scope" jsonschema:"enum=read,enum=run"`
	// ExpiresAt is when the token stops working; absent means never.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

// APITokenCreated is the answer to a new token, and the only place the token
// itself ever appears.
type APITokenCreated struct {
	apitoken.Token

	Secret string `json:"secret"`
}

// APITokenList is the tokens in force, newest first.
type APITokenList struct {
	Tokens []apitoken.Token `json:"tokens"`
	// Limit is how many tokens there can be at once.
	Limit int `json:"limit"`
}

// tokenRoutes manage API tokens, from the browser only. Creating one asks for
// the password again: a token outlives the session that made it. Revoking one
// only takes access away, so it does not, and works without a licence.
func (s *Server) tokenRoutes() []route.Route {
	return []route.Route{
		{
			Path:    "/api/v1/tokens",
			Handler: s.requireStepUp(s.handleTokens),
			Methods: []string{http.MethodGet, http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Feature: license.FeatureAPITokens,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/tokens/{id}",
			Handler: s.handleTokenRevoke,
			Methods: []string{http.MethodDelete},
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
	}
}

// openAPITokens opens the tokens under dataDir. A file Stem cannot use refuses
// every token and stops nothing else.
func openAPITokens(dataDir string, trust securedir.Options) (*apitoken.Store, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	store, err := apitoken.Open(abs, trust)
	if err != nil {
		logging.Error("every API token is refused; recovering the password removes them all, or stop Stem, "+
			"delete the directory and start it again",
			"event", "auth.api_tokens.unusable", "path", filepath.Join(abs, apitoken.DirName), "error", err)
	}
	return store, nil
}

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.createToken(w, r)
		return
	}
	tokens, err := s.apiTokens.List()
	if err != nil {
		writeError(w, r, apiTokenError(err))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, APITokenList{Tokens: tokens, Limit: apitoken.MaxTokens})
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	claims, err := s.extractClaims(r)
	if err != nil {
		writeError(w, r, mapAuthError(err))
		return
	}
	var req APITokenRequest
	if !decodeJSONStrict(w, r, &req, maxTokenRequestBody) {
		return
	}
	secret, token, err := s.apiTokens.Create(req.Name, req.Scope, req.ExpiresAt)
	if err != nil {
		writeError(w, r, apiTokenError(err))
		return
	}
	logging.Info("API token created", "event", "auth.api_token.created",
		"username", claims.Username, "tokenId", token.ID, "scope", string(token.Scope), "expires", token.ExpiresAt)
	w.Header().Set("Cache-Control", "no-store")
	apierr.WriteJSON(w, r, logging.Get(), http.StatusCreated, APITokenCreated{Token: token, Secret: secret})
}

func (s *Server) handleTokenRevoke(w http.ResponseWriter, r *http.Request) {
	claims, err := s.extractClaims(r)
	if err != nil {
		writeError(w, r, mapAuthError(err))
		return
	}
	token, err := s.apiTokens.Revoke(r.PathValue("id"))
	if err != nil {
		writeError(w, r, apiTokenError(err))
		return
	}
	logging.Info("API token revoked", "event", "auth.api_token.revoked",
		"username", claims.Username, "tokenId", token.ID)
	w.WriteHeader(http.StatusNoContent)
}

// revokeAllTokens removes every API token before a new password is stored: for a
// recovery always, because whoever recovers an account may be taking it back
// from the person who made them, and for a password change when asked to. An
// error has to stop either: a new password beside tokens that still work would
// only look like control.
func (s *Server) revokeAllTokens(why string) error {
	count, err := s.apiTokens.RevokeAll()
	if err != nil {
		return fmt.Errorf("revoke the API tokens: %w", err)
	}
	if count > 0 {
		logging.Info("API tokens revoked", "event", "auth.api_token.revoked_all", "count", count, "reason", why)
	}
	return nil
}

func apiTokenError(err error) error {
	switch {
	case errors.Is(err, apitoken.ErrName):
		return apierr.Wrap(err, apierr.InvalidInput, "The token needs a name of 1 to 64 printable characters.",
			"Name it after what will use it, such as `ci`, then create it again.").WithField("name")
	case errors.Is(err, apitoken.ErrScope):
		return apierr.Wrap(err, apierr.InvalidInput, "The scope must be read or run.",
			"Choose read to fetch results, or run to start and stop runs too.").WithField("scope")
	case errors.Is(err, apitoken.ErrExpiry):
		return apierr.Wrap(err, apierr.InvalidInput, "The expiry is not in the future.",
			"Choose a later date, or leave it out for a token that does not expire.").WithField("expiresAt")
	case errors.Is(err, apitoken.ErrFull):
		return apierr.Wrap(err, apierr.Conflict,
			fmt.Sprintf("There are already %d API tokens, the most Stem keeps.", apitoken.MaxTokens),
			"Revoke one that is no longer used, then create this one again.")
	case errors.Is(err, apitoken.ErrNotFound):
		return apierr.Wrap(err, apierr.NotFound, "There is no API token with that ID.",
			"It may already be revoked. Refresh the list to see the tokens in force.")
	case errors.Is(err, apitoken.ErrUnusable):
		return errTokensUnusable.WithCause(err)
	default:
		return storageError(err, "The API token change")
	}
}
