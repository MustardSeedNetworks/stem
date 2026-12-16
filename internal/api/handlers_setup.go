// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/authlog"
	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/securedir"
	"github.com/MustardSeedNetworks/foundation/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// SetupStatusResponse is the response from the setup status endpoint.
type SetupStatusResponse struct {
	NeedsSetup bool `json:"needsSetup"`
	// Username is the wizard's default while setup is pending and the
	// administrator's name afterwards.
	Username          string `json:"username,omitempty"`
	SuggestedPassword string `json:"suggestedPassword,omitempty"`
	// SetupCodeStep is how an administrator on the host reads the one-time
	// setup code setup/complete requires: the file and the exact command for
	// this host. The code itself is never returned here.
	SetupCodeStep *securedir.HostStep `json:"setupCodeStep,omitempty"`
}

// SetupCompleteRequest is the request body for completing setup.
type SetupCompleteRequest struct {
	// Username names the administrator; credstore.ValidateUsername is the rule.
	Username   string `json:"username"`
	Password   string `json:"password"`
	SetupToken string `json:"setupToken"`
}

// handleSetupStatus reports whether initial setup is required and, while it
// is, where the operator finds the setup code. A code lives fifteen minutes,
// and a daemon can sit unclaimed for longer, so asking again is what renews
// it; an outstanding code is never replaced.
func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	resp := SetupStatusResponse{
		NeedsSetup:        s.needsInitialSetup(),
		Username:          s.authManager.GetUsername(),
		SuggestedPassword: "",
		SetupCodeStep:     nil,
	}
	if resp.NeedsSetup {
		if suggestedPassword, err := setupcode.GeneratePassword(); err == nil {
			resp.SuggestedPassword = suggestedPassword
		}
		if issued, err := s.setupCode(); err == nil {
			step := securedir.ReadStep(issued.Path)
			resp.SetupCodeStep = &step
		}
	}

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, resp)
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

// handleSetupComplete claims an unclaimed daemon for the administrator the
// operator names. The setup code proves the caller can read the host's data
// directory, so neither a network peer nor a cross-site form can claim it. The
// code is checked first, in constant time: a wrong or absent code never
// reaches the username rule, the password policy or the hash, and a refused
// name or password leaves the code valid.
func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if !s.needsInitialSetup() {
		writeError(w, r, errSetupDone)
		return
	}

	var req SetupCompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	username := req.Username
	err := s.setupCodes.Redeem(r.Context(), strings.TrimSpace(req.SetupToken), func(context.Context) error {
		if nameErr := credstore.ValidateUsername(username); nameErr != nil {
			return nameErr
		}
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
		s.writeSetupCodeError(w, r, "The setup code is not correct.")
		return
	case errors.Is(err, setupcode.ErrExpired):
		s.writeSetupCodeError(w, r, "The setup code has expired; a new one has been written.")
		return
	case errors.Is(err, auth.ErrAlreadyClaimed):
		writeError(w, r, errSetupDone)
		return
	case errors.Is(err, credstore.ErrUsername):
		writeError(w, r, apierr.Invalid("username", "The username is not valid.",
			"Use 1 to 64 characters without spaces, then submit again."))
		return
	case s.writePasswordStepError(w, r, username, err):
		return
	default:
		logging.AuditPasswordChange(r.Context(), r, username,
			logging.PasswordChangeRejected, "store_failed", "none", err.Error())
		writeError(w, r, storageError(err, "The administrator account"))
		return
	}
	s.removeLegacyCredential()
	// An unclaimed daemon publishes no CLI credential; the claim gives it an
	// account to speak for.
	s.republishConnection()

	logging.Info("Initial setup completed - administrator account created",
		"event", "auth.setup.complete", "username", username)
	logging.AuditPasswordChange(r.Context(), r, username,
		logging.PasswordChangeSuccess, "", "none", "initial setup")

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]string{
		"status":  "success",
		"message": "Setup completed successfully",
	})
}

// errSetupDone refuses a second claim of a daemon that already has its
// administrator.
var errSetupDone = apierr.New(apierr.Conflict, "Setup has already been completed.",
	"Sign in with the administrator account. If the password is lost, choose Reset password on the sign-in page.")

// writeSetupCodeError refuses a setup request whose code did not work and
// names the file to read a code from, issuing a new code when none is left.
func (s *Server) writeSetupCodeError(w http.ResponseWriter, r *http.Request, msg string) {
	hint := "Read the setup code on the daemon's host, then try again."
	if issued, err := s.setupCode(); err == nil {
		hint = "Copy the code from " + issued.Path + " on the daemon's host (`sudo cat " + issued.Path + "`), then try again."
	}
	writeError(w, r, apierr.New(apierr.PermissionDenied, msg, hint).WithField("setupToken"))
}

// needsInitialSetup reports whether the daemon is still unclaimed: no
// administrator password has been stored.
func (s *Server) needsInitialSetup() bool {
	return s.authManager.GetPasswordHash() == ""
}
