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
	"github.com/MustardSeedNetworks/foundation/pkg/recovery"
	"github.com/MustardSeedNetworks/foundation/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// RecoveryStatusResponse represents the recovery mode status.
type RecoveryStatusResponse struct {
	Active        bool `json:"active"`
	RemainingTime int  `json:"remainingTime,omitempty"` // Seconds remaining until token expires
	// TriggerStep creates the file that asks for a token: the file and the
	// exact command for this host.
	TriggerStep *securedir.HostStep `json:"triggerStep"`
	// TokenStep prints the outstanding token, while one is.
	TokenStep *securedir.HostStep `json:"tokenStep,omitempty"`
}

// RecoveryCompleteRequest represents a password recovery request.
type RecoveryCompleteRequest struct {
	Token    string `json:"token"    validate:"required"`
	Password string `json:"password" validate:"required"`
}

// RecoveryCompleteResponse represents a recovery completion response.
type RecoveryCompleteResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// handleRecoveryStatus reports whether a recovery token is outstanding. It is
// public, so the login page can offer recovery, and it is where a trigger file
// the operator created is noticed and turned into a token.
func (s *Server) handleRecoveryStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	if issued, requested, err := s.recovery.Poll(); err != nil {
		logging.Warn("recovery request refused", "event", "auth.recovery.trigger_refused", "error", err)
	} else if requested {
		logging.Info("Recovery token written; read it on this host",
			"event", "auth.recovery.token_issued", "path", issued.Path,
			"expires", issued.ExpiresAt.UTC().Format(time.RFC3339))
	}

	trigger := securedir.CreateStep(s.recovery.TriggerPath())
	resp := RecoveryStatusResponse{Active: false, RemainingTime: 0, TriggerStep: &trigger, TokenStep: nil}
	if issued, ok := s.recovery.Outstanding(); ok {
		token := securedir.ReadStep(issued.Path)
		resp.Active = true
		resp.RemainingTime = int(time.Until(issued.ExpiresAt).Seconds())
		resp.TokenStep = &token
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, resp)
}

// handleRecoveryComplete resets a forgotten password with the token the
// operator read from the recovery directory, and clears every second factor
// and every session in the same write. The token is checked first, in constant
// time: the password policy and the hash run only once it has matched, so a
// caller without it never reaches either, and a rejected password leaves the
// token valid.
func (s *Server) handleRecoveryComplete(w http.ResponseWriter, r *http.Request) {
	clientIP := logging.SecurityClientIP(r, s.trustedProxies)

	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	var req RecoveryCompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if !validateStruct(w, r, &req) {
		return
	}

	username := s.authManager.GetUsername()
	prevAlgorithm := detectHashAlgorithm(s.authManager.GetPasswordHash())
	err := s.recovery.Recover(r.Context(), strings.TrimSpace(req.Token), func(context.Context) error {
		hash, prepErr := s.preparePassword(r, username, req.Password)
		if prepErr != nil {
			return prepErr
		}
		return s.authManager.ReplaceCredential(hash, true)
	})
	switch {
	case err == nil, errors.Is(err, recovery.ErrLeftover):
		if err != nil {
			logging.Warn("Recovery completed but the token file was not removed", "error", err)
		}
	case errors.Is(err, recovery.ErrMismatch), errors.Is(err, recovery.ErrNoToken),
		errors.Is(err, recovery.ErrExpired):
		logging.Warn("Recovery failed - invalid or expired token", "client_ip", clientIP,
			"event", "auth.recovery.invalid_token")
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
		writeError(w, r, apierr.Wrap(
			err,
			apierr.Unauthenticated,
			"The recovery token is wrong or has expired.",
			"Run the command on the recovery page again to read the current token; if it has expired, create the trigger file again for a new one.",
		).WithField("token"))
		return
	case s.writePasswordStepError(w, r, username, err):
		return
	default:
		logging.AuditPasswordChange(r.Context(), r, username,
			logging.PasswordChangeRejected, "store_failed", prevAlgorithm, err.Error())
		writeError(w, r, storageError(err, "The new password"))
		return
	}
	s.removeLegacyCredential()
	logging.AuditPasswordChange(r.Context(), r, username,
		logging.PasswordChangeSuccess, "", prevAlgorithm, "recovery")

	// A ceremony begun before the reset must not complete after it.
	s.passkeyCeremonies.Clear()
	// Recovery moved the account epoch on, which already refuses every
	// session, pending sign-in and CLI credential issued before it; ending
	// them here also retires their CSRF tokens. Then publish a fresh CLI
	// credential.
	s.sessions.RevokeAll()
	s.republishConnection()

	logging.Info("Password recovery completed successfully", "client_ip", clientIP,
		"event", "auth.recovery.success")

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, RecoveryCompleteResponse{
		Success: true,
		Message: "Password has been reset. Any authenticator app and passkeys were removed; enrol them again after " +
			"signing in. All existing sessions have been invalidated.",
	})
}
