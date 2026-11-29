// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	fdnpassword "github.com/MustardSeedNetworks/foundation/pkg/password"
	"github.com/MustardSeedNetworks/foundation/pkg/passwordpolicy"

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

// validatePasswordOrReject applies the password policy
// ([auth.CheckNewPassword]: length, a zxcvbn score floor and, only when the
// operator set STEM_ENABLE_HIBP=1, the HIBP breach corpus) for the setup and
// recovery endpoints.
//
// On rejection it writes an HTTP 400 with a short operator-friendly message,
// emits an audit log, and returns false. The caller must stop processing. A
// breach lookup that could not answer never rejects; it is logged.
func validatePasswordOrReject(
	w http.ResponseWriter,
	r *http.Request,
	password, username, prevAlgorithm string,
) bool {
	res, err := auth.CheckNewPassword(r.Context(), password, username)
	if res.BreachErr != nil {
		logging.Warn("HIBP lookup failed; the password was not checked against the breach corpus",
			"error", res.BreachErr, "event", "auth.hibp.soft_failure")
	}
	if err == nil {
		return true
	}
	reason, msg, rejected := passwordRejection(err)
	if !rejected {
		reason, msg = "policy_failed", "The password could not be checked."
	}
	logging.AuditPasswordChange(r.Context(), r, username,
		logging.PasswordChangeRejected, reason, prevAlgorithm, msg)
	http.Error(w, msg, http.StatusBadRequest)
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
