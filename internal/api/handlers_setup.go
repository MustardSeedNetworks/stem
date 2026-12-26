// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// handleSetupStatus reports whether initial setup is required and, while it
// is, where the operator finds the setup code. A code lives fifteen minutes,
// and a daemon can sit unclaimed for longer, so asking again is what renews
// it; an outstanding code is never replaced.
func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	// A claimed daemon answers only needsSetup: the administrator's name is
	// not for an unauthenticated caller.
	resp := setupcode.Status{
		NeedsSetup: false, DefaultUsername: "", SetupCodeStep: nil, ExpiresAt: nil, DefaultUpdates: "",
	}
	if s.needsInitialSetup() {
		issued, err := s.setupCode()
		if err != nil {
			writeError(w, r, setupcode.Unavailable("stem", err))
			return
		}
		resp = setupcode.PendingStatus(issued)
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
// operator names, with the operator's update choice. The setup code proves
// the caller can read the host's data directory, so neither a network peer
// nor a cross-site form can claim it. The code is checked first, in constant
// time: a wrong or absent code never reaches the update choice, the username
// rule, the password policy or the hash, and a refused choice, name or
// password leaves the code valid. The update choice is saved before the
// claim: a missing choice reads as on, so saving after the claim would leave
// a moment in which an Off install could call out.
func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if !s.needsInitialSetup() {
		writeError(w, r, errSetupDone)
		return
	}

	var req setupcode.CompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if _, err := s.setupCode(); err != nil {
		writeError(w, r, setupcode.Unavailable("stem", err))
		return
	}

	username := req.Username
	err := s.setupCodes.Redeem(r.Context(), strings.TrimSpace(req.Code), func(context.Context) error {
		if updatesErr := req.Updates.Validate(); updatesErr != nil {
			return updatesErr
		}
		if nameErr := credstore.ValidateUsername(username); nameErr != nil {
			return nameErr
		}
		hash, prepErr := s.preparePassword(r, username, req.Password)
		if prepErr != nil {
			return prepErr
		}
		s.updateMu.Lock()
		defer s.updateMu.Unlock()
		if saveErr := update.SaveSetupChoice(s.dataDir, req.Updates); saveErr != nil {
			return fmt.Errorf("save the update choice: %w", saveErr)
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
	case errors.Is(err, credstore.ErrClaimed):
		writeError(w, r, errSetupDone)
		return
	case errors.Is(err, setupcode.ErrUpdates):
		writeError(w, r, apierr.Invalid("updates", "Choose whether stem checks for updates.",
			`Send "on" or "off" as updates, then submit again.`))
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
	// An unclaimed daemon publishes no CLI credential; the claim gives it an
	// account to speak for.
	s.republishConnection()

	logging.Info("Initial setup completed - administrator account created",
		"event", "auth.setup.complete", "username", username, "updates", req.Updates)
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
		step := securedir.ReadStep(issued.Path)
		where := "a terminal"
		if step.Shell == securedir.ShellPowerShellAdmin {
			where = "PowerShell run as administrator"
		}
		hint = "Copy the code from " + step.File + " on the daemon's host (`" + step.Command + "` in " + where +
			"), then try again."
	}
	writeError(w, r, apierr.New(apierr.PermissionDenied, msg, hint).WithField("code"))
}

// needsInitialSetup reports whether the daemon is still unclaimed: no
// administrator password has been stored.
func (s *Server) needsInitialSetup() bool {
	return s.authManager.GetPasswordHash() == ""
}
