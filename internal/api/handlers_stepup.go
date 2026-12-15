// SPDX-License-Identifier: BUSL-1.1

package api

// Password step-up for actions that change the host (ADR-0013). A browser
// session sends the administrator's password to POST /api/v1/auth/step-up and
// puts the token it gets back in StepUpHeader on the one guarded request it
// confirms. requireStepUp guards those routes; the mechanism is foundation's
// pkg/stepup.

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/authlog"
	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
	"github.com/MustardSeedNetworks/foundation/pkg/stepup"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// StepUpHeader carries a step-up token on the guarded request it confirms.
const StepUpHeader = "X-Stem-Step-Up"

// maxStepUpBodySize caps the step-up body: one password.
const maxStepUpBodySize = 4 << 10

// StepUpRequest is the body of POST /api/v1/auth/step-up.
type StepUpRequest struct {
	Password string `json:"password"`
}

// StepUpResponse is the single-use token and when it stops being accepted.
type StepUpResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// errStepUpBrowserOnly refuses a caller that is not a signed-in browser: an
// API client has no password to re-enter, and the local CLI credential needs
// none.
var errStepUpBrowserOnly = apierr.New(apierr.PermissionDenied,
	"Only an administrator signed in to the Stem web UI can confirm this action with a password.",
	"Sign in to the web UI and run the action there, or run the matching `stem` command on the daemon's host.")

// errStepUpRequired asks for the password again. Its field names the header,
// so the UI tells this refusal from any other 403 and prompts instead of
// failing.
var errStepUpRequired = apierr.New(apierr.PermissionDenied,
	"This action changes the host, so Stem needs your password again.",
	fmt.Sprintf("Enter your Stem password to confirm; the confirmation is good for one action within %d minutes.",
		int(stepup.Lifetime.Minutes()))).
	WithField(StepUpHeader)

// errStepUpPassword is a wrong password at the prompt. It is a 403 on the
// password field, not a 401: the session is still valid, so the UI must not
// refresh or end it.
var errStepUpPassword = apierr.New(apierr.PermissionDenied, "That password is not correct.",
	fmt.Sprintf("Re-enter your Stem password. After %d wrong passwords in a row, sign-in and confirmation "+
		"are refused for %d minutes.", auth.MaxFailedLogins, int(auth.LockoutDuration.Minutes()))).
	WithField("password")

// handleStepUp re-checks the administrator's password for the caller's
// browser session and returns a step-up token. The password is never logged.
func (s *Server) handleStepUp(w http.ResponseWriter, r *http.Request) {
	claims, err := s.extractClaims(r)
	if err != nil {
		writeError(w, r, mapAuthError(err))
		return
	}
	var req StepUpRequest
	if !decodeJSONStrict(w, r, &req, maxStepUpBodySize) {
		return
	}
	client := logging.SecurityClientIP(r, s.trustedProxies)
	token, expires, err := s.authManager.StepUp(r.Context(), client, claims, req.Password)
	switch {
	case err == nil:
		logging.Info("Password re-entered to confirm an action that changes the host",
			"event", "auth.step_up", "user", claims.Username, "client_ip", client)
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, StepUpResponse{Token: token, ExpiresAt: expires})
	case errors.Is(err, stepup.ErrBrowserOnly):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonScope, claims.Username)
		writeError(w, r, errStepUpBrowserOnly.WithCause(err))
	case errors.Is(err, lockout.ErrInvalidCredentials):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, claims.Username)
		writeError(w, r, errStepUpPassword.WithCause(err))
	case errors.Is(err, lockout.ErrLocked):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonLocked, claims.Username)
		writeError(w, r, mapAuthError(err))
	default:
		writeError(w, r, mapAuthError(err))
	}
}

// requireStepUp guards a handler whose mutating methods change the host
// (foundation stepup.Store.Require). Safe methods pass. A browser session must
// present a token minted for it, spent whether or not the action succeeds; the
// local CLI credential passes without one; anything else is refused.
func (s *Server) requireStepUp(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.authManager.StepUps().Require(StepUpHeader, s.extractClaims, s.refuseStepUp)(next).ServeHTTP(w, r)
	}
}

// refuseStepUp writes a step-up refusal. A caller without a browser session is
// audited as a scope denial; a missing or spent token only asks for the
// password again.
func (s *Server) refuseStepUp(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, stepup.ErrBrowserOnly) {
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonScope, "")
		writeError(w, r, errStepUpBrowserOnly.WithCause(err))
		return
	}
	writeError(w, r, errStepUpRequired.WithCause(err))
}
