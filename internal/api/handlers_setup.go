// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/authlog"
	"github.com/MustardSeedNetworks/foundation/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// SetupStatusResponse is the response from the setup status endpoint.
type SetupStatusResponse struct {
	NeedsSetup        bool   `json:"needsSetup"`
	Username          string `json:"username,omitempty"`
	SuggestedPassword string `json:"suggestedPassword,omitempty"`
	// SetupTokenFile is where the operator reads the one-time setup code
	// setup/complete requires. The code itself is never returned here.
	SetupTokenFile string `json:"setupTokenFile,omitempty"`
}

// SetupCompleteRequest is the request body for completing setup.
type SetupCompleteRequest struct {
	Password   string `json:"password"`
	SetupToken string `json:"setupToken"`
}

// handleSetupStatus reports whether initial setup is required and, while it
// is, where the operator finds the setup code. A code lives fifteen minutes,
// and a daemon can sit unclaimed for longer, so asking again is what renews
// it; an outstanding code is never replaced.
func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		WriteMethodNotAllowed(w)
		return
	}

	resp := SetupStatusResponse{
		NeedsSetup:        s.needsInitialSetup(),
		Username:          s.authManager.GetUsername(),
		SuggestedPassword: "",
		SetupTokenFile:    "",
	}
	if resp.NeedsSetup {
		if suggestedPassword, err := setupcode.GeneratePassword(); err == nil {
			resp.SuggestedPassword = suggestedPassword
		}
		if issued, err := s.setupCode(); err == nil {
			resp.SetupTokenFile = issued.Path
		}
	}

	writeJSON(w, resp)
}

// setupCode returns the outstanding setup code, writing a new one when there
// is none, and logs where the operator finds a new one.
func (s *Server) setupCode() (setupcode.Issued, error) {
	if issued, ok := s.setupCodes.Outstanding(); ok {
		return issued, nil
	}
	issued, err := s.setupCodes.Issue()
	if err != nil {
		logging.Error("Failed to write the setup code; setup cannot complete",
			"event", "auth.setup.token_failed", "error", err)
		return setupcode.Issued{}, err
	}
	logging.Info("Setup pending: enter the setup code from this file in the setup wizard",
		"event", "auth.setup.token_issued", "path", issued.Path,
		"expires", issued.ExpiresAt.UTC().Format(time.RFC3339))
	return issued, nil
}

// handleSetupComplete claims an unclaimed daemon. The setup code proves the
// caller can read the host's data directory, so neither a network peer nor a
// cross-site form can claim it. The code is checked first, in constant time:
// a wrong or absent code never reaches the password policy or the hash.
func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		WriteMethodNotAllowed(w)
		return
	}
	if !s.needsInitialSetup() {
		writeSetupForbidden(w, "Setup has already been completed.")
		return
	}

	var req SetupCompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	username := s.authManager.GetUsername()
	err := s.setupCodes.Redeem(r.Context(), strings.TrimSpace(req.SetupToken), func(context.Context) error {
		hash, prepErr := s.preparePassword(r, username, req.Password)
		if prepErr != nil {
			return prepErr
		}
		return s.authManager.Claim(username, hash)
	})
	switch {
	case err == nil, errors.Is(err, setupcode.ErrLeftover):
		if err != nil {
			logging.Warn("Setup completed but the setup code file was not removed", "error", err)
		}
	case errors.Is(err, setupcode.ErrMismatch), errors.Is(err, setupcode.ErrNoCode):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
		s.writeSetupCodeError(w, "Invalid setup code.")
		return
	case errors.Is(err, setupcode.ErrExpired):
		s.writeSetupCodeError(w, "The setup code has expired; a new one has been written.")
		return
	case errors.Is(err, auth.ErrAlreadyClaimed):
		writeSetupForbidden(w, "Setup has already been completed.")
		return
	case s.writePasswordStepError(w, r, username, err):
		return
	default:
		logging.Error("Failed to store the administrator credential", "error", err)
		logging.AuditPasswordChange(r.Context(), r, username,
			logging.PasswordChangeRejected, "store_failed", "none", err.Error())
		WriteError(w, ErrInternalError)
		return
	}
	s.removeLegacyCredential()
	// The claim moved the account epoch on, which ended the CLI credential
	// published while the daemon was unclaimed.
	s.republishConnection()

	logging.Info("Initial setup completed - admin password configured",
		"event", "auth.setup.complete", "username", username)
	logging.AuditPasswordChange(r.Context(), r, username,
		logging.PasswordChangeSuccess, "", "none", "initial setup")

	writeJSON(w, map[string]string{
		"status":  "success",
		"message": "Setup completed successfully",
	})
}

// writeSetupCodeError refuses a setup request whose code did not work and
// names the file to read a code from, issuing a new code when none is left.
func (s *Server) writeSetupCodeError(w http.ResponseWriter, msg string) {
	if issued, err := s.setupCode(); err == nil {
		msg += " Copy the code from " + issued.Path + " and try again."
	}
	writeSetupForbidden(w, msg)
}

// writeSetupForbidden refuses a setup request with a JSON body the setup page
// can show.
func writeSetupForbidden(w http.ResponseWriter, msg string) {
	WriteError(w, NewError(http.StatusForbidden, ErrCodePermissionDenied, msg))
}

// needsInitialSetup reports whether the daemon is still unclaimed: no
// administrator password has been stored.
func (s *Server) needsInitialSetup() bool {
	return s.authManager.GetPasswordHash() == ""
}
