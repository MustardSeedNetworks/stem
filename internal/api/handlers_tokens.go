// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// maxTokenRequestBody caps the body that creates a token.
const maxTokenRequestBody = 4 << 10

// TokenRequest is the body of POST /api/v1/tokens.
type TokenRequest struct {
	Name  string         `json:"name"`
	Scope apitoken.Scope `json:"scope" jsonschema:"enum=read,enum=run"`
	// ExpiresAt is when the token stops working. Absent means never, which a
	// run token may not have: it expires within 365 days.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

// TokenCreated is the answer to a new token, and the only place the token
// itself ever appears.
type TokenCreated struct {
	apitoken.Token

	Secret string `json:"secret"`
}

// TokenList is the tokens in force, newest first.
type TokenList struct {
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
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, TokenList{Tokens: tokens, Limit: apitoken.MaxTokens})
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var req TokenRequest
	if !decodeJSONStrict(w, r, &req, maxTokenRequestBody) {
		return
	}
	created, err := s.makeToken(r, req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	apierr.WriteJSON(w, r, logging.Get(), http.StatusCreated, created)
}

// makeToken makes the token that r asks for. The answer is written after it: a
// client that does not read must not hold unattendedMu.
func (s *Server) makeToken(r *http.Request, req TokenRequest) (TokenCreated, error) {
	s.unattendedMu.RLock()
	defer s.unattendedMu.RUnlock()
	claims, err := s.extractClaims(r)
	if err != nil {
		return TokenCreated{}, mapAuthError(err)
	}
	secret, token, err := s.apiTokens.Create(req.Name, req.Scope, req.ExpiresAt)
	if err != nil {
		return TokenCreated{}, apiTokenError(err)
	}
	logging.Info("API token created", "event", "auth.api_token.created",
		"username", claims.Username, "tokenId", token.ID, "scope", string(token.Scope), "expires", token.ExpiresAt)
	return TokenCreated{Token: token, Secret: secret}, nil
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
	s.stopTokenRun(token.ID, i18n.RunTokenRevoked)
	// One that cannot be saved is logged, and refused at its start.
	_ = s.cancelPlanned(
		errCampaignRevoked.end,
		func(c campaign.Summary) bool { return c.APITokenID == token.ID },
	)
	w.WriteHeader(http.StatusNoContent)
}

// revokeUnattended removes every API token and ends every campaign that waits for
// its time: for a recovery always, because whoever recovers an account may be
// taking it back from the person who made or planned them, and for a password
// change when asked to. An error has to stop either: a new password beside tokens
// that still work would only look like control.
//
// The caller holds unattendedMu until the new password is stored. The session of a
// request that waited for it is over by then, so it can make neither.
func (s *Server) revokeUnattended(why i18n.PlainReason) error {
	count, err := s.apiTokens.RevokeAll()
	if errors.Is(err, apitoken.ErrUnusable) {
		return refuse(
			apierr.Unavailable,
			i18n.RefusedPasswordTokensStuck,
			apierr.Values{"path": filepath.Join(s.dataDir, apitoken.DirName)},
		).WithCause(err)
	}
	if err != nil {
		return storageError(err, "the removal of the API tokens")
	}
	s.stopTokenRun("", i18n.RunTokenRevoked)
	if count > 0 {
		logging.Info(
			"API tokens revoked",
			"event",
			"auth.api_token.revoked_all",
			"count",
			count,
			"reason",
			why.Cause().Reason,
		)
	}
	return s.cancelPlanned(why.Cause(), func(campaign.Summary) bool { return true })
}

func apiTokenError(err error) error {
	switch {
	case errors.Is(err, apitoken.ErrName):
		return refuse(apierr.InvalidInput, i18n.RefusedTokenName, nil).WithCause(err).WithField("name")
	case errors.Is(err, apitoken.ErrScope):
		return refuse(apierr.InvalidInput, i18n.RefusedTokenScope, nil).WithCause(err).WithField("scope")
	case errors.Is(err, apitoken.ErrExpiry):
		return refuse(apierr.InvalidInput, i18n.RefusedExpiryPast, nil).WithCause(err).WithField("expiresAt")
	case errors.Is(err, apitoken.ErrRunExpiry):
		return refuse(apierr.InvalidInput, i18n.RefusedExpiryTooLate, nil).WithCause(err).
			WithField("expiresAt")
	case errors.Is(err, apitoken.ErrNameTaken):
		return refuse(apierr.Conflict, i18n.RefusedTokenNameTaken, nil).WithCause(err).WithField("name")
	case errors.Is(err, apitoken.ErrFull):
		return refuse(
			apierr.Conflict,
			i18n.RefusedTokensFull,
			apierr.Values{valueLimit: apitoken.MaxTokens},
		).WithCause(err)
	case errors.Is(err, apitoken.ErrNotFound):
		return refuse(apierr.NotFound, i18n.RefusedTokenMissing, nil).WithCause(err)
	case errors.Is(err, apitoken.ErrUnusable):
		return errTokensUnusable().WithCause(err)
	default:
		return storageError(err, "the API token change")
	}
}
