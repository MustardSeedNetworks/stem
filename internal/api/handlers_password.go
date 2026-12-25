// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	fdnpassword "github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/passwordchange"
	"github.com/MustardSeedNetworks/roots/pkg/passwordpolicy"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// detectHashAlgorithm returns a short tag identifying the hashing
// algorithm of an existing password hash, for inclusion in audit logs
// (`previous_algorithm`). The function never errors — anything we
// don't recognise (including empty) is reported as "none".
func detectHashAlgorithm(hash string) string {
	if strings.HasPrefix(hash, "$argon2id$") {
		return "argon2id"
	}
	return "none"
}

// preparePassword applies the password policy ([auth.CheckNewPassword]:
// length, a zxcvbn score floor and, only with STEM_ENABLE_HIBP=1, the HIBP
// breach corpus) and, only if it passes, hashes the password under the login's
// hashing caps. Setup and recovery call it once their one-time code has
// matched, so a caller without the code never reaches either. A breach lookup
// that could not answer never rejects; it is logged.
func (s *Server) preparePassword(r *http.Request, username, plaintext string) (string, error) {
	res, err := auth.CheckNewPassword(r.Context(), plaintext, username, s.authManager.Claimed)
	if res.BreachErr != nil {
		logging.Warn("HIBP lookup failed; the password was not checked against the breach corpus",
			"error", res.BreachErr, "event", "auth.hibp.soft_failure")
	}
	if err != nil {
		return "", err
	}
	var hash string
	err = s.authManager.HashGuarded(r.Context(), logging.SecurityClientIP(r, s.trustedProxies), func() error {
		var hashErr error
		hash, hashErr = s.hashPassword(plaintext)
		return hashErr
	})
	return hash, err
}

// writePasswordStepError answers a setup or recovery request whose password
// step failed: a policy rejection is a 400 the operator can act on, a full
// hashing slot is a 429, anything else is internal. It reports whether err was
// one of those, so the caller can fall through for its own errors.
func (s *Server) writePasswordStepError(w http.ResponseWriter, r *http.Request, username string, err error) bool {
	if reason, msg, rejected := passwordRejection(err); rejected {
		logging.AuditPasswordChange(r.Context(), r, username, logging.PasswordChangeRejected, reason, "none", msg)
		writeError(w, r, apierr.Wrap(err, apierr.InvalidInput, msg,
			"Choose a password that meets the rule, then submit again.").WithField("password"))
		return true
	}
	if errors.Is(err, lockout.ErrBusy) {
		writeError(w, r, mapAuthError(err))
		return true
	}
	return false
}

// passwordRejection is the audit reason and the operator message for a
// password the policy refused; rejected is false for any other error.
func passwordRejection(err error) (string, string, bool) {
	if _, ok := errors.AsType[*passwordpolicy.Rejection](err); !ok {
		return "", "", false
	}
	switch {
	case errors.Is(err, passwordpolicy.ErrTooShort):
		return "too_short", fmt.Sprintf("Password must be at least %d characters.", passwordpolicy.MinLength), true
	case errors.Is(err, passwordpolicy.ErrTooLong):
		return "too_long", fmt.Sprintf("Password must be at most %d bytes.", fdnpassword.MaxBytes), true
	case errors.Is(err, passwordpolicy.ErrBreached):
		return "breached", "This password has appeared in known data breaches. Choose a different password.", true
	default:
		return "weak_score", "This password is too easy to guess. Use a longer passphrase of several " +
			"unrelated words, and avoid the username and the product name.", true
	}
}

// maxPasswordChangeBodySize caps the password-change body: two passwords.
const maxPasswordChangeBodySize = 4 << 10

// PasswordChangeRequest is the body of POST /api/v1/auth/password.
type PasswordChangeRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	RevokeAPITokens bool   `json:"revokeApiTokens"`
}

// PasswordChangeResponse answers a password change. SignedIn is false when
// the password changed but no new session could be opened: the cookies are
// cleared and the operator signs in with the new password.
type PasswordChangeResponse struct {
	SignedIn bool `json:"signedIn"`
}

var (
	errPasswordChangeBrowserOnly = apierr.New(apierr.PermissionDenied,
		"Only an administrator signed in to the Stem web UI can change the password here.",
		"Sign in to the web UI and change it under Settings, or use password recovery on the daemon's host.")
	errPasswordUnchanged = apierr.New(apierr.InvalidInput, "The new password is the current password.",
		"Choose a password you have not used for this account.").WithField("newPassword")
	errPasswordChangedMeanwhile = apierr.New(apierr.Conflict,
		"The password was changed by another request while this one was being checked.",
		"Sign in with the password now in effect, then change it again if needed.")
)

// handleChangePassword replaces the signed-in administrator's password
// (roots passwordchange). Every other session ends; the caller's browser gets
// a new session in the response cookies. Neither password is ever logged.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	claims, err := s.extractClaims(r)
	if err != nil {
		writeError(w, r, mapAuthError(err))
		return
	}
	var req PasswordChangeRequest
	if !decodeJSONStrict(w, r, &req, maxPasswordChangeBodySize) {
		return
	}
	client := logging.SecurityClientIP(r, s.trustedProxies)
	var beforeStore func() error
	if req.RevokeAPITokens {
		release := func() {}
		defer func() { release() }()
		beforeStore = func() error {
			s.unattendedMu.Lock()
			release = s.unattendedMu.Unlock
			return s.revokeUnattended(i18n.CampaignSignInChanged)
		}
	}
	tokens, err := s.authManager.ChangePassword(r.Context(), client, s.sessions, claims,
		req.CurrentPassword, req.NewPassword, beforeStore)
	if err == nil || errors.Is(err, passwordchange.ErrSignInAgain) {
		// A passkey recovery proof earned before the change must not set a
		// password over it.
		s.passkeyGrants.Clear()
	}
	switch {
	case err == nil:
		s.sessions.SetCookies(w, tokens)
		logging.AuditPasswordChange(r.Context(), r, claims.Username,
			logging.PasswordChangeSuccess, "", "argon2id", "user_change")
		authlog.Succeeded(r.Context(), logging.FromContext(r.Context()), r, authlog.EventPasswordChanged,
			client, claims.Username)
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, PasswordChangeResponse{SignedIn: true})
	case errors.Is(err, passwordchange.ErrSignInAgain):
		// The change stands; only the caller's new session failed to open.
		s.sessions.ClearCookies(w)
		logging.AuditPasswordChange(r.Context(), r, claims.Username,
			logging.PasswordChangeSuccess, "", "argon2id", "user_change: "+err.Error())
		authlog.Succeeded(r.Context(), logging.FromContext(r.Context()), r, authlog.EventPasswordChanged,
			client, claims.Username)
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, PasswordChangeResponse{SignedIn: false})
	default:
		s.writePasswordChangeError(w, r, claims.Username, err)
	}
}

// writePasswordChangeError answers a refused password change. The new
// password's faults are 400s on newPassword; a wrong current password is a 403
// on password, so the UI keeps the session and asks again.
func (s *Server) writePasswordChangeError(w http.ResponseWriter, r *http.Request, username string, err error) {
	switch {
	case errors.Is(err, passwordchange.ErrBrowserOnly):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonScope, username)
		writeError(w, r, errPasswordChangeBrowserOnly.WithCause(err))
	case errors.Is(err, passwordchange.ErrWrongPassword):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, username)
		writeError(w, r, errStepUpPassword.WithCause(err))
	case errors.Is(err, passwordchange.ErrLocked):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonLocked, username)
		writeError(w, r, mapAuthError(err))
	case errors.Is(err, passwordchange.ErrBusy):
		writeError(w, r, mapAuthError(err))
	case errors.Is(err, passwordchange.ErrSamePassword):
		logging.AuditPasswordChange(r.Context(), r, username, logging.PasswordChangeRejected,
			"unchanged", "argon2id", errPasswordUnchanged.Message)
		writeError(w, r, errPasswordUnchanged.WithCause(err))
	case errors.Is(err, passwordchange.ErrPolicy):
		reason, msg, _ := passwordRejection(err)
		logging.AuditPasswordChange(r.Context(), r, username, logging.PasswordChangeRejected, reason, "argon2id", msg)
		writeError(w, r, apierr.Wrap(err, apierr.InvalidInput, msg,
			"Choose a password that meets the rule, then submit again.").WithField("newPassword"))
	case errors.Is(err, passwordchange.ErrConcurrent):
		writeError(w, r, errPasswordChangedMeanwhile.WithCause(err))
	default:
		logging.AuditPasswordChange(r.Context(), r, username,
			logging.PasswordChangeRejected, "store_failed", "argon2id", err.Error())
		writeError(w, r, storageError(err, "The new password"))
	}
}
