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
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	"github.com/MustardSeedNetworks/roots/pkg/passkey"
	"github.com/MustardSeedNetworks/roots/pkg/recovery"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// Passkey recovery is "Forgot password" for an account with a passkey (roots
// pkg/recovery). begin and finish are a discoverable sign-in ceremony whose
// proof earns a grant, not a session; complete spends the grant on a new
// password. The ceremony cookie is scoped to /api/v1/recovery/passkey/, and
// finish leaves its browser secret in it, so the grant can be spent only from
// the browser that proved the passkey.

// errRecoveryPasskeyRefused answers a failed proof and a locked account alike,
// as sign-in does, so the answer does not say which.
var errRecoveryPasskeyRefused = apierr.New(apierr.Unauthenticated,
	"The passkey could not be verified.",
	fmt.Sprintf("Use a passkey registered for this daemon. After %d failed attempts recovery pauses for %d minutes; "+
		"without a passkey, reset the password with the recovery file.",
		auth.MaxFailedLogins, int(auth.LockoutDuration/time.Minute)))

// handleRecoveryPasskeyBegin issues a discoverable assertion challenge.
func (s *Server) handleRecoveryPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.passkeys == nil {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNotConfigured))
		return
	}
	if s.needsInitialSetup() || !s.authManager.HasWebAuthnCredentials() {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNoCredentials))
		return
	}
	options, session, err := s.passkeys.BeginLogin()
	if err == nil {
		err = s.startPasskeyCeremony(w, passkey.Recovery, session, "")
	}
	if err != nil {
		writeError(w, r, mapMFAError(err))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, options)
}

// handleRecoveryPasskeyFinish verifies the assertion and answers a grant for
// the account the passkey belongs to. A passkey no account holds is a 401, and
// so is a locked account.
func (s *Server) handleRecoveryPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.passkeys == nil {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNotConfigured))
		return
	}
	browser := recoveryBrowser(r)
	session, ok := s.takePasskeyCeremony(w, r, passkey.Recovery, "")
	if !ok {
		writeError(w, r, errCeremonyExpired)
		return
	}
	// A failed proof counts toward the sign-in lockout, and a locked account
	// earns no grant: recovery must not be a way around the lock.
	release, allowed := s.authManager.BeginLoginAttempt()
	if !allowed {
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonLocked, "")
		writeError(w, r, errRecoveryPasskeyRefused.WithCause(lockout.ErrLocked))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
	_, credential, err := s.passkeys.FinishLogin(s.authManager.ResolvePasskey, session, r)
	release(err == nil)
	if err != nil {
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
		writeError(w, r, errRecoveryPasskeyRefused.WithCause(err))
		return
	}
	// As at sign-in, the updated counter is durable before the proof counts.
	if saveErr := s.authManager.SavePasskey(*credential); saveErr != nil {
		writeError(w, r, mapMFAError(saveErr))
		return
	}
	grant, err := s.passkeyGrants.Issue(s.authManager.GetUsername(), browser)
	if err != nil {
		writeError(w, r, apierr.Wrap(err, apierr.RateLimited,
			"Too many password resets are in progress.",
			"Wait a few minutes, then start again."))
		return
	}
	setPasskeyCookie(w, passkey.Recovery, browser, int(recovery.GrantTTL/time.Second))
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, grant)
}

// handleRecoveryPasskeyComplete sets the new password for the account the
// grant was issued to. The account keeps its TOTP and passkeys, since the user
// has just proved one; the hash change moves the account epoch on, which ends
// every session. A refused password leaves the grant and its cookie usable
// until the grant expires.
func (s *Server) handleRecoveryPasskeyComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var req recovery.PasskeyCompleteRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	prevAlgorithm := detectHashAlgorithm(s.authManager.GetPasswordHash())
	var username string
	err := s.passkeyGrants.Redeem(r.Context(), strings.TrimSpace(req.Grant), recoveryBrowser(r),
		func(_ context.Context, account string) error {
			username = account
			hash, prepErr := s.preparePassword(r, account, req.Password)
			if prepErr != nil {
				return prepErr
			}
			return s.authManager.ReplaceCredential(hash, false)
		})
	switch {
	case err == nil:
	case errors.Is(err, recovery.ErrNoGrant):
		setPasskeyCookie(w, passkey.Recovery, "", -1)
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
		writeError(w, r, apierr.Wrap(err, apierr.Unauthenticated,
			"The passkey proof is missing or has expired.",
			"Start again and sign in with your passkey."))
		return
	case s.writePasswordStepError(w, r, username, err):
		return
	default:
		logging.AuditPasswordChange(r.Context(), r, username,
			logging.PasswordChangeRejected, "store_failed", prevAlgorithm, err.Error())
		writeError(w, r, storageError(err, "The new password"))
		return
	}
	setPasskeyCookie(w, passkey.Recovery, "", -1)
	s.removeLegacyCredential()
	logging.AuditPasswordChange(r.Context(), r, username,
		logging.PasswordChangeSuccess, "", prevAlgorithm, "passkey recovery")

	// A ceremony begun before the reset must not complete after it.
	s.passkeyCeremonies.Clear()
	// The epoch already refuses every earlier session; ending them here also
	// retires their CSRF tokens. Then publish a fresh CLI credential.
	s.sessions.RevokeAll()
	s.republishConnection()
	authlog.Succeeded(r.Context(), logging.FromContext(r.Context()), r, authlog.EventRecovery,
		logging.SecurityClientIP(r, s.trustedProxies), username)

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, RecoveryCompleteResponse{
		Success: true,
		Message: "Password has been reset. Your authenticator app and passkeys are kept. " +
			"All existing sessions have been invalidated.",
	})
}

// recoveryBrowser is the browser secret in the recovery ceremony cookie:
// "<ceremony id>.<secret>" while the ceremony is pending, the secret alone
// once finish has issued a grant.
func recoveryBrowser(r *http.Request) string {
	name, _ := passkeyCookieScope(passkey.Recovery)
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	if _, secret, ok := strings.Cut(cookie.Value, "."); ok {
		return secret
	}
	return cookie.Value
}
