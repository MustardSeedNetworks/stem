// SPDX-License-Identifier: BUSL-1.1

package api

// The account's passkeys, as the account settings page manages them: list,
// rename and remove by the credential's stable ID (credstore.Passkey.ID).
// Removal changes how the account signs in, so it is step-up gated; a rename
// changes only a label.

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// webAuthnRegisterFinishRequest is the browser's attestation with the name
// the operator gave the passkey.
type webAuthnRegisterFinishRequest struct {
	Name       string          `json:"name"`
	Credential json.RawMessage `json:"credential"`
}

// passkeyEntry is one passkey on the account settings page.
type passkeyEntry struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

type passkeyRenameRequest struct {
	Name string `json:"name"`
}

var (
	errPasskeyNotFound = apierr.New(apierr.NotFound, "That passkey is not registered on this account.",
		"Reload the page: it may already have been removed.")
	errPasskeyName = apierr.New(apierr.InvalidInput, "That passkey name cannot be used.",
		"Use a name of up to 64 characters, without control characters.").WithField("name")
)

// mapPasskeyError maps a credential-store refusal of a passkey change.
func mapPasskeyError(err error) error {
	switch {
	case errors.Is(err, credstore.ErrPasskeyUnknown):
		return errPasskeyNotFound.WithCause(err)
	case errors.Is(err, credstore.ErrInvalid):
		return errPasskeyName.WithCause(err)
	default:
		return mapMFAError(err)
	}
}

// handlePasskeyList lists the account's passkeys.
func (s *Server) handlePasskeyList(w http.ResponseWriter, r *http.Request) {
	passkeys, err := s.authManager.Passkeys()
	if err != nil {
		writeError(w, r, mapMFAError(err))
		return
	}
	entries := make([]passkeyEntry, len(passkeys))
	for i, p := range passkeys {
		entries[i] = passkeyEntry{ID: p.ID(), Name: p.Name, CreatedAt: p.CreatedAt}
		if !p.LastUsedAt.IsZero() {
			entries[i].LastUsedAt = &passkeys[i].LastUsedAt
		}
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, entries)
}

// handlePasskeyRename renames one passkey.
func (s *Server) handlePasskeyRename(w http.ResponseWriter, r *http.Request) {
	var req passkeyRenameRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	claims, _ := s.extractClaims(r)
	err := s.authManager.RenamePasskey(claims.Epoch, r.PathValue("id"), req.Name)
	if s.refuseEndedSession(w, r, err) {
		return
	}
	if err != nil {
		writeError(w, r, mapPasskeyError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePasskeyRemove removes one passkey; requireStepUp has confirmed the
// password.
func (s *Server) handlePasskeyRemove(w http.ResponseWriter, r *http.Request) {
	username := s.authManager.GetUsername()
	claims, _ := s.extractClaims(r)
	err := s.authManager.RemovePasskey(claims.Epoch, r.PathValue("id"))
	if s.refuseEndedSession(w, r, err) {
		return
	}
	if err != nil {
		writeError(w, r, mapPasskeyError(err))
		return
	}
	logging.AuditMFADisable(r.Context(), r, username, logging.MFAFactorWebAuthn)
	authlog.FactorChanged(r.Context(), logging.FromContext(r.Context()), r,
		authlog.EventFactorRemoved, authlog.FactorPasskey, logging.SecurityClientIP(r, s.trustedProxies), username)
	w.WriteHeader(http.StatusNoContent)
}
