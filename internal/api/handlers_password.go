// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	fdnpassword "github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/passwordpolicy"

	"github.com/MustardSeedNetworks/stem/internal/auth"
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
