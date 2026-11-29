// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/authlog"
	"github.com/MustardSeedNetworks/foundation/pkg/recovery"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// RecoveryStatusResponse represents the recovery mode status.
type RecoveryStatusResponse struct {
	Active        bool   `json:"active"`
	RemainingTime int    `json:"remainingTime,omitempty"` // Seconds remaining until token expires
	Instructions  string `json:"instructions,omitempty"`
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

// RecoveryInstructionsResponse provides instructions for starting recovery.
type RecoveryInstructionsResponse struct {
	TriggerFile string   `json:"triggerFile"`
	TokenFile   string   `json:"tokenFile"`
	ExpiryTime  string   `json:"expiryTime"`
	Steps       []string `json:"steps"`
}

// handleRecoveryStatus reports whether a recovery token is outstanding. It is
// public, so the login page can offer recovery, and it is where a trigger file
// the operator created is noticed and turned into a token.
func (s *Server) handleRecoveryStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		WriteMethodNotAllowed(w)
		return
	}

	if issued, requested, err := s.recovery.Poll(); err != nil {
		logging.Warn("recovery request refused", "event", "auth.recovery.trigger_refused", "error", err)
	} else if requested {
		logging.Info("Recovery token written; read it on this host",
			"event", "auth.recovery.token_issued", "path", issued.Path,
			"expires", issued.ExpiresAt.UTC().Format(time.RFC3339))
	}

	resp := RecoveryStatusResponse{Active: false, RemainingTime: 0, Instructions: ""}
	if issued, ok := s.recovery.Outstanding(); ok {
		resp.Active = true
		resp.RemainingTime = int(time.Until(issued.ExpiresAt).Seconds())
		resp.Instructions = "Enter the recovery token from " + issued.Path
	}
	writeJSON(w, resp)
}

// handleRecoveryComplete resets a forgotten password with the token the
// operator read from the recovery directory, and clears every second factor
// in the same write.
//
// foundation's recovery takes the password already hashed, so the hash
// cannot wait for the token check. Two things bound what an unauthenticated
// caller can make the daemon hash: nothing is hashed unless an operator has
// opened a recovery window on the host, and recovery hashes one password at a
// time, refusing the rest with 429.
func (s *Server) handleRecoveryComplete(w http.ResponseWriter, r *http.Request) {
	clientIP := logging.SecurityClientIP(r, s.trustedProxies)

	if r.Method != http.MethodPost {
		WriteMethodNotAllowed(w)
		return
	}

	var req RecoveryCompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if !validateStruct(w, &req) {
		return
	}

	if _, ok := s.recovery.Outstanding(); !ok {
		s.refuseRecoveryToken(w, r, clientIP)
		return
	}

	username := s.authManager.GetUsername()
	prevAlgorithm := detectHashAlgorithm(s.authManager.GetPasswordHash())
	// The policy runs before the token is spent, so a rejected password can be
	// retried with the same token.
	if !validatePasswordOrReject(w, r, req.Password, username, prevAlgorithm) {
		logging.Warn("Recovery failed - password rejected", "client_ip", clientIP,
			"event", "auth.recovery.weak_password")
		return
	}

	select {
	case s.recoveryHashSlot <- struct{}{}:
		defer func() { <-s.recoveryHashSlot }()
	default:
		w.Header().Set("Retry-After", "1")
		WriteError(w, &Error{
			HTTPStatus: http.StatusTooManyRequests, Code: ErrCodeRateLimited,
			Message: "Too many requests", InternalErr: nil,
		})
		return
	}
	hash, err := s.hashPassword(req.Password)
	if err != nil {
		logging.Error("Failed to hash password during recovery", "error", err)
		WriteError(w, ErrInternalError)
		return
	}

	err = s.recovery.Recover(r.Context(), req.Token, hash, func(_ context.Context, passwordHash string) error {
		return s.authManager.ReplaceCredential(passwordHash, true)
	})
	switch {
	case err == nil, errors.Is(err, recovery.ErrLeftover):
		if err != nil {
			logging.Warn("Recovery completed but the token file was not removed", "error", err)
		}
	case errors.Is(err, recovery.ErrMismatch), errors.Is(err, recovery.ErrNoToken),
		errors.Is(err, recovery.ErrExpired):
		s.refuseRecoveryToken(w, r, clientIP)
		return
	default:
		logging.Error("Failed to store the recovered password", "error", err)
		logging.AuditPasswordChange(r.Context(), r, username,
			logging.PasswordChangeRejected, "store_failed", prevAlgorithm, err.Error())
		WriteError(w, ErrInternalError)
		return
	}
	s.removeLegacyCredential()
	logging.AuditPasswordChange(r.Context(), r, username,
		logging.PasswordChangeSuccess, "", prevAlgorithm, "recovery")

	// A ceremony begun before the reset must not complete after it.
	s.passkeyCeremonies.Clear()
	// Recovery moved the account epoch on, which ended every token issued
	// before it, the published CLI credential included; publish a new one.
	s.republishConnection()

	logging.Info("Password recovery completed successfully", "client_ip", clientIP,
		"event", "auth.recovery.success")

	writeJSON(w, RecoveryCompleteResponse{
		Success: true,
		Message: "Password has been reset. Any authenticator app and passkeys were removed; enrol them again after " +
			"signing in. All existing sessions have been invalidated.",
	})
}

func (s *Server) refuseRecoveryToken(w http.ResponseWriter, r *http.Request, clientIP string) {
	logging.Warn("Recovery failed - invalid or expired token", "client_ip", clientIP,
		"event", "auth.recovery.invalid_token")
	logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
	http.Error(w, "Invalid or expired recovery token", http.StatusUnauthorized)
}

// handleRecoveryInstructions returns instructions for password recovery.
// This is a public endpoint that provides information without exposing secrets.
func (s *Server) handleRecoveryInstructions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		WriteMethodNotAllowed(w)
		return
	}

	trigger := s.recovery.TriggerPath()
	tokenFile := filepath.Join(filepath.Dir(trigger), recovery.TokenName)
	expiry := recovery.DefaultTTL.String()
	writeJSON(w, RecoveryInstructionsResponse{
		TriggerFile: trigger,
		TokenFile:   tokenFile,
		ExpiryTime:  expiry,
		Steps: []string{
			"1. SSH into the server",
			"2. Create the trigger file: sudo touch " + trigger,
			"3. Reload this page, then read the token: sudo cat " + tokenFile,
			"4. Enter the token here with your new password",
			"5. The token expires after " + expiry,
		},
	})
}
