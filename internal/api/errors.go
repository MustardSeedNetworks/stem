// SPDX-License-Identifier: BUSL-1.1

package api

// errors.go is stem's policy over roots' one error shape (pkg/apierr,
// ADR-0006): every failure an operator sees says what happened, why, and the
// next step, and carries the request ID of the log line that holds the cause.
// apierr.Write is the only place a failure is logged and written.

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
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

const signInAgain = "Sign in again, then retry."

var (
	errRunInProgress = apierr.New(apierr.SessionConflict,
		"A test or the reflector is already running.",
		"Stop the current run on the Tests page, or wait for it to finish, then start again.")
	errUpdateInstalling = apierr.New(apierr.Conflict,
		"An update is being installed, so no run can start.",
		"Wait for the update to finish and the service to restart, then start the run again.")
	errFarEndGoesOn = apierr.New(apierr.Conflict,
		"An earlier two-way test did not end, and this computer may still be sending its frames.",
		"Restart Stem on the Settings page, under Daemon, then start the reflector again.")
	errNoDataplane = apierr.New(apierr.Precondition,
		"This build of stem cannot transmit test traffic.",
		"Install the Linux native build (stem-linux-native) on a Linux host to run tests.")
	errMissingCredential = apierr.New(apierr.Unauthenticated,
		"The request carried no session.", signInAgain)
	errSessionRenewed = apierr.New(apierr.Conflict,
		"Another tab has just renewed this session.", "Try again.")
	// errSignInRefused answers a wrong username, a wrong password and a
	// locked account alike. Only the real account can lock (roots
	// lockout), so a distinct lockout answer would tell a caller the name they
	// guessed exists; the hint carries the lockout rule instead, and the log
	// and auth.forbidden audit keep which it was.
	errSignInRefused = apierr.New(apierr.Unauthenticated,
		"The username or password was not accepted.",
		fmt.Sprintf("Check the username and password. After %d failed attempts sign-in pauses for %d minutes; "+
			"if the password is lost, choose Reset password on the sign-in page.",
			auth.MaxFailedLogins, int(auth.LockoutDuration/time.Minute)))
	// errCeremonyExpired is a passkey response with no ceremony waiting for
	// it: the ceremony timed out, or the page was reloaded part way.
	errCeremonyExpired = apierr.New(apierr.InvalidInput,
		"The passkey request expired or was already used.",
		"Start again: the browser has to begin a new passkey request.")
)

// mapAuthError turns an authentication failure into what the operator is
// shown.
func mapAuthError(err error) *apierr.Error {
	switch {
	case errors.Is(err, lockout.ErrInvalidCredentials), errors.Is(err, lockout.ErrLocked):
		return errSignInRefused.WithCause(err)
	case errors.Is(err, lockout.ErrBusy):
		return apierr.Wrap(err, apierr.RateLimited,
			"Too many sign-in attempts are being checked at once.",
			"Wait a second, then sign in again.",
		).WithRetryAfter(time.Second)
	case errors.Is(err, errMissingAuthToken):
		return errMissingCredential.WithCause(err)
	case errors.Is(err, errInvalidAuthHeader):
		return apierr.Wrap(err, apierr.Unauthenticated,
			"The Authorization header is not in the form \"Bearer <token>\".",
			"Send the token as `Authorization: Bearer <token>`.")
	default:
		// session.ErrInvalidToken: expired, signed out, ended by a restart
		// or a password change, or never valid.
		return apierr.Wrap(err, apierr.Unauthenticated, "Your session has ended or is not valid.", signInAgain)
	}
}

// mapStartError turns a failure to start a test or the reflector into what
// the operator is shown: stem's own conditions first, then the operating
// system's (roots classify), and only an unrecognised fault is internal.
func mapStartError(err error) error {
	switch {
	case errors.Is(err, errTestAlreadyRunning):
		return errRunInProgress.WithCause(err)
	case errors.Is(err, errCampaignHoldsRuns):
		return errCampaignRunning.WithCause(err)
	case errors.Is(err, update.ErrRunLockHeld):
		return errUpdateInstalling.WithCause(err)
	case errors.Is(err, dataplane.ErrNotSupported):
		return errNoDataplane.WithCause(err)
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
	return apierr.New(
		apierr.InterfaceNotFound,
		fmt.Sprintf("Interface %s does not exist on this host.", name),
		"Choose an interface from the current list (reload the page to refresh it), then try again.",
	).WithField("interface")
}
