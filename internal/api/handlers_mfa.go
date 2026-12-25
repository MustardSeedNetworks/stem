// SPDX-License-Identifier: BUSL-1.1

package api

// Multi-factor authentication endpoints. Wave 3 (#85) adds TOTP and
// WebAuthn (passkeys) as second factors on top of the existing
// password login. The handlers integrate with the CSRF middleware via
// setupRoutes — every state-changing POST is registered behind
// s.handleAuthRateLimited (which is itself behind the CSRF middleware
// installed in Run()).
//
// CSRF: setup/verify/disable/login POSTs require a CSRF token in
// X-Csrf-Token. The login-finisher (POST /api/v1/auth/login/totp) is
// exempt because it carries the mfa_token, which acts as the
// pre-session credential proof of intent — the same role
// /api/v1/auth/login already plays. Its route therefore declares no
// CSRF (routes.go) for this reason.

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	"github.com/MustardSeedNetworks/roots/pkg/session"
	"github.com/MustardSeedNetworks/roots/pkg/totp"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// MFA constants and request / response shapes. Kept private to api/
// so the public API surface remains documented via types.go.

// jsonFieldSuccess is the JSON key for the boolean success flag
// returned by every MFA mutation endpoint.
const jsonFieldSuccess = "success"

// totpSetupResponse is returned by POST /api/v1/auth/totp/setup. The
// QR PNG is base64-encoded for transport in JSON.
type totpSetupResponse struct {
	Secret          string `json:"secret"`
	ProvisioningURI string `json:"provisioningUri"`
	QRCodePNGBase64 string `json:"qrCodePngBase64"`
}

// totpVerifyRequest enables MFA after the user has scanned the QR and
// can produce a current code.
type totpVerifyRequest struct {
	Code string `json:"code"`
}

// totpDisableRequest re-authenticates with password + current code
// before tearing down MFA.
type totpDisableRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// loginMFARequest finishes a two-step login: caller presents the
// mfa_token they got from /api/v1/auth/login and the current TOTP
// code.
type loginMFARequest struct {
	MFAToken string `json:"mfaToken"`
	Code     string `json:"code"`
}

// mfaRequiredResponse is the body returned by /api/v1/auth/login when
// MFA is enrolled. The caller must POST to /api/v1/auth/login/totp
// (or /api/v1/auth/login/webauthn) with the embedded mfa_token to
// complete the flow.
type mfaRequiredResponse struct {
	MFARequired bool   `json:"mfaRequired"`
	MFAToken    string `json:"mfaToken"`
	Factor      string `json:"factor"`
}

// mfaStatusResponse is returned by GET /api/v1/auth/mfa/status. The
// UI uses this on the account/security page to decide whether to show
// the enroll or disable button.
type mfaStatusResponse struct {
	TOTPEnabled             bool `json:"totpEnabled"`
	WebAuthnRegistered      bool `json:"webauthnRegistered"`
	WebAuthnCredentialCount int  `json:"webauthnCredentialCount"`
}

// handleTOTPSetup mints a fresh TOTP secret and returns the
// provisioning artefacts (URI + QR PNG). The secret is staged on the
// auth manager but MFA is NOT enabled until handleTOTPVerify confirms
// the user can produce a valid code.
func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	username := s.authManager.GetUsername()
	if username == "" {
		writeError(w, r, apierr.New(apierr.Precondition,
			"No administrator account exists yet, so there is nothing to enrol.",
			"Finish first-run setup, sign in, then set up the authenticator."))
		return
	}

	claims, _ := s.extractClaims(r)
	enrolment, err := s.authManager.BeginTOTPEnrolment(claims.SessionID)
	if err != nil {
		writeError(w, r, mapMFAError(err))
		return
	}
	logging.AuditMFASetup(r.Context(), r, username, logging.MFAFactorTOTP)

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, totpSetupResponse{
		Secret:          enrolment.Secret,
		ProvisioningURI: enrolment.URI,
		QRCodePNGBase64: base64.StdEncoding.EncodeToString(enrolment.QRCodePNG),
	})
}

// handleTOTPVerify finishes TOTP enrolment. Verifies the supplied
// code against the staged secret; on success, MFA is enabled.
func (s *Server) handleTOTPVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	var req totpVerifyRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	username := s.authManager.GetUsername()
	claims, _ := s.extractClaims(r)
	err := s.authManager.ConfirmTOTPEnrolment(claims.SessionID, claims.Epoch, req.Code)
	if s.refuseEndedSession(w, r, err) {
		return
	}
	if err != nil {
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultFailure, err.Error())
		writeError(w, r, mapMFAError(err))
		return
	}
	logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
		logging.MFAResultSuccess, "enrolled")
	authlog.FactorChanged(r.Context(), logging.FromContext(r.Context()), r,
		authlog.EventFactorEnrolled, authlog.FactorTOTP, logging.SecurityClientIP(r, s.trustedProxies), username)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]any{
		jsonFieldSuccess: true,
		"totpEnabled":    true,
	})
}

// handleTOTPDisable tears down MFA. Step-up: the caller must present
// both the current password AND a valid TOTP code. The password goes
// through the same guard as login.
func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	var req totpDisableRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	username := s.authManager.GetUsername()

	// Step-up #1: password, through the same guard as login.
	passwordErr := s.authManager.CheckPassword(r.Context(), logging.SecurityClientIP(r, s.trustedProxies),
		username, req.Password)
	if passwordErr != nil {
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultFailure, "password rejected")
		writeError(w, r, mapAuthError(passwordErr))
		return
	}

	// Step-up #2: current TOTP code.
	if codeErr := s.authManager.VerifyTOTPCode(req.Code); codeErr != nil {
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultFailure, "totp rejected")
		writeError(w, r, mapMFAError(codeErr))
		return
	}

	claims, _ := s.extractClaims(r)
	disableErr := s.authManager.DisableTOTP(claims.Epoch)
	if s.refuseEndedSession(w, r, disableErr) {
		return
	}
	if disableErr != nil {
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultFailure, "store refused the change")
		writeError(w, r, mapMFAError(disableErr))
		return
	}
	logging.AuditMFADisable(r.Context(), r, username, logging.MFAFactorTOTP)
	authlog.FactorChanged(r.Context(), logging.FromContext(r.Context()), r,
		authlog.EventFactorRemoved, authlog.FactorTOTP, logging.SecurityClientIP(r, s.trustedProxies), username)

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]any{
		jsonFieldSuccess: true,
		"totpEnabled":    false,
	})
}

// handleLoginTOTP finishes the two-step login. It redeems the pending token
// the password stage issued and checks the TOTP code inside that redemption:
// the token is claimed before the code is checked, so concurrent requests on
// one token get one guess between them, and it is spent whatever the code
// was. A correct code opens the session.
//
// This route declares no CSRF (routes.go): the
// mfa_token is a server-issued proof of the password stage, which is
// equivalent to /api/v1/auth/login's "credential is the intent". The
// rate limiter applied at registration time still caps brute-force.
func (s *Server) handleLoginTOTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	var req loginMFARequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	var username string
	tokens, err := s.sessions.FinishSecondFactor(req.MFAToken, func(account string) error {
		username = account
		release, allowed := s.authManager.BeginLoginAttempt()
		if !allowed {
			return lockout.ErrLocked
		}
		codeErr := s.authManager.VerifyTOTPCode(req.Code)
		// A wrong, malformed or reused code is a failed guess; an account
		// with no factor to check is not.
		release(codeErr == nil || !errors.Is(codeErr, totp.ErrInvalidCode))
		return codeErr
	})
	switch {
	case err == nil:
	case errors.Is(err, session.ErrInvalidToken):
		logging.AuditMFAAttempt(r.Context(), r, "", logging.MFAFactorTOTP,
			logging.MFAResultFailure, "invalid mfa_token")
		writeError(w, r, mapMFAError(err))
		return
	case errors.Is(err, lockout.ErrLocked):
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonLocked, username)
		writeError(w, r, mapAuthError(err))
		return
	case errors.Is(err, session.ErrNoEpoch):
		writeError(w, r, err)
		return
	case errors.Is(err, totp.ErrInvalidCode):
		// A sign-in refusal, not a form error: the pending token is spent, so
		// the caller starts over from the password with a new code.
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultFailure, "wrong code")
		writeError(w, r, apierr.Wrap(err, apierr.Unauthenticated, "The authenticator code is not correct.",
			"Sign in with your password again, then enter a new code.").WithField("code"))
		return
	default:
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultFailure, "wrong code")
		writeError(w, r, mapMFAError(err))
		return
	}
	s.authManager.ResetLoginFailures()
	s.sessions.SetCookies(w, tokens)

	logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
		logging.MFAResultSuccess, "login completed")
	s.auditor.LoginSuccess(r.Context(), r, username, username)

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, loginResponse(tokens))
}

// handleMFAStatus returns the current MFA enrolment state. The UI
// uses this on the account/security page to decide which buttons to
// show.
func (s *Server) handleMFAStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, mfaStatusResponse{
		TOTPEnabled:             s.authManager.TOTPEnabled(),
		WebAuthnRegistered:      s.authManager.HasWebAuthnCredentials(),
		WebAuthnCredentialCount: s.authManager.WebAuthnCredentialCount(),
	})
}

// mapMFAError is what the operator is shown for a failed second factor.
func mapMFAError(err error) error {
	switch {
	case errors.Is(err, totp.ErrInvalidCode):
		return apierr.Wrap(
			err,
			apierr.InvalidInput,
			"The authenticator code is not correct.",
			"Enter the current 6-digit code from your authenticator app; check that the device's clock is right.",
		).WithField("code")
	case errors.Is(err, totp.ErrNotEnrolled), errors.Is(err, totp.ErrNoEnrolment):
		return apierr.Wrap(err, apierr.Precondition, "No authenticator setup is in progress.",
			"Start the authenticator setup again from Settings, then enter the code it shows.")
	case errors.Is(err, totp.ErrAlreadyEnrolled):
		return apierr.Wrap(err, apierr.Conflict, "An authenticator is already set up.",
			"Turn the current authenticator off in Settings first if you want to replace it.")
	case errors.Is(err, session.ErrInvalidToken):
		// Expired, already used, ended by a wrong code or by recovery: the
		// pending step cannot tell them apart once it is gone.
		return apierr.Wrap(err, apierr.Unauthenticated, "This sign-in is no longer valid or took too long.",
			"Sign in with your password again, then enter the code.")
	case errors.Is(err, auth.ErrWebAuthnNoCredentials):
		return apierr.Wrap(err, apierr.Precondition, "No passkey is registered for this account.",
			"Sign in with your password, then register a passkey in Settings.")
	case errors.Is(err, auth.ErrWebAuthnNotConfigured):
		return apierr.Wrap(err, apierr.Unavailable, "Passkeys are not available on this daemon.",
			"Open the UI through the host name the daemon's certificate names, over HTTPS, then retry.")
	}
	return err
}

// loginWithMFAGate is the MFA-aware shim called from setupRoutes for
// the regular /api/v1/auth/login endpoint. It runs the existing
// password verification and, if MFA is enrolled for the account, intercepts the
// happy path to return a 200 with `mfa_required=true` instead of
// minting the full token pair.
func (s *Server) loginWithMFAGate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}

	var req AuthLoginRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	// Empty credentials are a malformed request, not a failed login. Without
	// this they reached AuthenticateWithRefresh, failed, and were recorded as
	// an audit event and a failed-login attempt — so an unauthenticated
	// caller could fill the suspicious-activity tracker with requests that
	// were never credentials.
	if !validateStruct(w, r, &req) {
		return
	}

	// Step 1: verify the password, behind the login guard. Its hashing cap
	// runs before the username is examined, so its answer is the same for any
	// name.
	if err := s.authManager.CheckPassword(r.Context(),
		logging.SecurityClientIP(r, s.trustedProxies), req.Username, req.Password); err != nil {
		s.auditLoginRefusal(r, req.Username, err)
		writeError(w, r, mapAuthError(err))
		return
	}
	username := s.authManager.GetUsername()

	// Step 2: with a second factor enrolled, no session yet: a pending token
	// the caller redeems at /api/v1/auth/login/totp with the code.
	if s.authManager.TOTPEnabled() {
		pending, err := s.sessions.BeginSecondFactor(username)
		if err != nil {
			writeError(w, r, err)
			return
		}
		logging.AuditMFAAttempt(r.Context(), r, username, logging.MFAFactorTOTP,
			logging.MFAResultSuccess, "password verified, mfa pending")
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, mfaRequiredResponse{
			MFARequired: true,
			MFAToken:    pending.Token,
			Factor:      string(logging.MFAFactorTOTP),
		})
		return
	}

	s.authManager.ResetLoginFailures()
	if s.openSession(w, r, username) {
		s.auditor.LoginSuccess(r.Context(), r, username, username)
	}
}

// auditLoginRefusal records a refused password login. A locked account is a
// distinct auth.forbidden reason so a SIEM rule can tell a lockout from a
// wrong password; the client sees the same answer for both.
//
// The submitted username is recorded only when it names the account: an
// operator who typed the password into the username field must not find it
// in the log.
func (s *Server) auditLoginRefusal(r *http.Request, username string, err error) {
	if !s.authManager.IsAccount(username) {
		username = ""
	}
	if errors.Is(err, lockout.ErrLocked) {
		logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonLocked, username)
		return
	}
	if errors.Is(err, lockout.ErrBusy) {
		logging.Warn("login refused: too many concurrent attempts", "event", "auth.busy")
		return
	}
	s.auditor.LoginFailure(r.Context(), r, username, err.Error())
}
