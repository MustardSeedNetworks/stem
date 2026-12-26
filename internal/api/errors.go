// SPDX-License-Identifier: BUSL-1.1

package api

// errors.go is stem's policy over roots' one error shape (pkg/apierr,
// ADR-0006): every failure an operator sees says what happened, why, and the
// next step, and carries the request ID of the log line that holds the cause.
// apierr.Write is the only place a failure is logged and written.

import (
	"errors"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

// writeError logs err's cause under the request ID and writes the fleet error
// body. An err that is not an *apierr.Error is an internal fault: the client
// gets a generic message and the request ID, never the raw text.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	apierr.Write(w, r, logging.Get(), err)
}

// writeMethodNotAllowed refuses a method the handler does not serve, with the
// 405 status the registrar's own method gate uses.
func writeMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	apierr.ErrorFunc(logging.Get())(w, r, http.StatusMethodNotAllowed, "method_not_allowed",
		"This endpoint does not accept "+r.Method+" requests.")
}

func errRunInProgress() *apierr.Error {
	return refuse(apierr.SessionConflict, i18n.RefusedRunInProgress, nil)
}

func errUpdateInstalling() *apierr.Error {
	return refuse(apierr.Conflict, i18n.RefusedUpdateInstalling, nil)
}

func errFarEndGoesOn() *apierr.Error {
	return refuse(apierr.Conflict, i18n.RefusedFarEndGoesOn, nil)
}

func errNoDataplane() *apierr.Error {
	return refuse(apierr.Precondition, i18n.RefusedNoDataplane, nil)
}

func errMissingCredential() *apierr.Error {
	return refuse(apierr.Unauthenticated, i18n.RefusedNoSession, nil)
}

func errSessionRenewed() *apierr.Error {
	return refuse(apierr.Conflict, i18n.RefusedSessionRenewed, nil)
}

// errSignInRefused answers a wrong username, a wrong password and a
// locked account alike. Only the real account can lock (roots
// lockout), so a distinct lockout answer would tell a caller the name they
// guessed exists; the hint carries the lockout rule instead, and the log
// and auth.forbidden audit keep which it was.
func errSignInRefused() *apierr.Error {
	return refuse(
		apierr.Unauthenticated,
		i18n.RefusedSignInRefused,
		apierr.Values{"attempts": auth.MaxFailedLogins, "minutes": int(auth.LockoutDuration / time.Minute)},
	)
}

// errCeremonyExpired is a passkey response with no ceremony waiting for
// it: the ceremony timed out, or the page was reloaded part way.
func errCeremonyExpired() *apierr.Error {
	return refuse(apierr.InvalidInput, i18n.RefusedPasskeyRequestExpired, nil)
}

// mapAuthError turns an authentication failure into what the operator is
// shown.
func mapAuthError(err error) *apierr.Error {
	switch {
	case errors.Is(err, lockout.ErrInvalidCredentials), errors.Is(err, lockout.ErrLocked):
		return errSignInRefused().WithCause(err)
	case errors.Is(err, lockout.ErrBusy):
		return refuse(apierr.RateLimited, i18n.RefusedSignInBusy, nil).WithCause(err).WithRetryAfter(time.Second)
	case errors.Is(err, errMissingAuthToken):
		return errMissingCredential().WithCause(err)
	case errors.Is(err, errInvalidAuthHeader):
		return apierr.Wrap(err, apierr.Unauthenticated,
			"The Authorization header is not in the form \"Bearer <token>\".",
			"Send the token as `Authorization: Bearer <token>`.")
	default:
		// session.ErrInvalidToken: expired, signed out, ended by a restart
		// or a password change, or never valid.
		return refuse(apierr.Unauthenticated, i18n.RefusedSessionEnded, nil).WithCause(err)
	}
}

// mapStartError turns a failure to start a test or the reflector into what
// the operator is shown: stem's own conditions first, then the operating
// system's (roots classify), and only an unrecognised fault is internal.
func mapStartError(err error) error {
	switch {
	case errors.Is(err, errTestAlreadyRunning):
		return errRunInProgress().WithCause(err)
	case errors.Is(err, errCampaignHoldsRuns):
		return errCampaignRunning().WithCause(err)
	case errors.Is(err, update.ErrRunLockHeld):
		return errUpdateInstalling().WithCause(err)
	case errors.Is(err, dataplane.ErrNotSupported):
		return errNoDataplane().WithCause(err)
	}
	if known, ok := errors.AsType[*failureError](err); ok {
		text := failed(known.failure)
		return apierr.Wrap(err, apierr.Precondition, text.Message, text.Hint)
	}
	if e := classify.Cause(err); e != nil {
		return e
	}
	return err
}

// storageError is a failure to persist something the operator asked to save:
// the operating system's cause when roots recognises it (permission, a
// read-only file system), else an internal fault that says what was lost.
func storageError(err error, what string) error {
	// Whoever failed may already have said what and what to do.
	if e, ok := errors.AsType[*apierr.Error](err); ok {
		return e
	}
	if storedfile.Later(err) {
		return apierr.Wrap(err, apierr.Precondition,
			what+" could not be saved: a later version of Stem wrote the file, so it stays as it is.",
			"Install that version again, or see `stem logs` for the file. Stem makes a new one once it is moved away.")
	}
	if storedfile.Damaged(err) {
		return apierr.Wrap(err, apierr.Precondition,
			what+" could not be saved: the file is damaged, so it stays as it is.",
			"See `stem logs` for the file. Stem makes a new one once it is moved away.")
	}
	if storedfile.Denied(err) {
		return apierr.Wrap(err, apierr.Precondition,
			what+" could not be saved: Stem's account may not use the file, or others can change it.",
			"See `stem logs` for the file, make the account Stem runs as its owner again, then retry.")
	}
	if e := classify.Cause(err); e != nil {
		return e
	}
	return apierr.Wrap(
		err,
		apierr.Internal,
		what+" could not be saved.",
		"Check that the service's data directory is writable, and the service log (`stem logs`) for the cause, then retry.",
	)
}

// interfaceMissing refuses an interface name this host does not have.
func interfaceMissing(name string) *apierr.Error {
	return refuse(
		apierr.InterfaceNotFound,
		i18n.RefusedInterfaceMissing,
		apierr.Values{"interface": name},
	).WithField("interface")
}
