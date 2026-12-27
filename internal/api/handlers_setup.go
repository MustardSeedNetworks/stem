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

	"github.com/MustardSeedNetworks/stem/internal/i18n"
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
			writeError(w, r, errSetupCodeUnwritten(err))
			return
		}
		resp = setupcode.PendingStatus(issued)
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, resp)
}

// errSetupCodeUnwritten names the two ways out: the cause that the log records, or a claim of
// the install without a code.
func errSetupCodeUnwritten(err error) *apierr.Error {
	return refuse(apierr.Unavailable, i18n.RefusedSetupCodeUnwritten, nil).WithCause(err)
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
		writeError(w, r, errSetupDone())
		return
	}

	var req setupcode.CompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if _, err := s.setupCode(); err != nil {
		writeError(w, r, errSetupCodeUnwritten(err))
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
		s.writeSetupCodeError(w, r, setupCodeRefusals{
			posix: i18n.RefusedSetupCodeWrong, powershell: i18n.RefusedSetupCodeWrongPowershell,
			unnamed: i18n.RefusedSetupCodeWrongUnnamed,
		})
		return
	case errors.Is(err, setupcode.ErrExpired):
		s.writeSetupCodeError(w, r, setupCodeRefusals{
			posix: i18n.RefusedSetupCodeExpired, powershell: i18n.RefusedSetupCodeExpiredPowershell,
			unnamed: i18n.RefusedSetupCodeExpiredUnnamed,
		})
		return
	case errors.Is(err, credstore.ErrClaimed):
		writeError(w, r, errSetupDone())
		return
	case errors.Is(err, setupcode.ErrUpdates):
		writeError(w, r, refuse(apierr.InvalidInput, i18n.RefusedSetupUpdates, nil).WithField("updates"))
		return
	case errors.Is(err, credstore.ErrUsername):
		writeError(w, r, refuse(apierr.InvalidInput, i18n.RefusedSetupUsername, nil).WithField("username"))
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
func errSetupDone() *apierr.Error {
	return refuse(apierr.Conflict, i18n.RefusedSetupDone, nil)
}

// setupCodeRefusals are the texts for a setup code that did not work: for a computer whose
// command runs in a terminal, for Windows, and for when the file cannot be named.
type setupCodeRefusals struct{ posix, powershell, unnamed i18n.Refusal }

// writeSetupCodeError refuses a setup request whose code did not work and
// names the file to read a code from, issuing a new code when none is left.
func (s *Server) writeSetupCodeError(w http.ResponseWriter, r *http.Request, why setupCodeRefusals) {
	refusal := refuse(apierr.PermissionDenied, why.unnamed, nil)
	if issued, err := s.setupCode(); err == nil {
		step := securedir.ReadStep(issued.Path)
		text := why.posix
		if step.Shell == securedir.ShellPowerShellAdmin {
			text = why.powershell
		}
		refusal = refuse(apierr.PermissionDenied, text, apierr.Values{"file": step.File, "command": step.Command})
	}
	writeError(w, r, refusal.WithField("code"))
}

// needsInitialSetup reports whether the daemon is still unclaimed: no
// administrator password has been stored.
func (s *Server) needsInitialSetup() bool {
	return s.authManager.GetPasswordHash() == ""
}
