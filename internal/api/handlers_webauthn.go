// SPDX-License-Identifier: BUSL-1.1

package api

// Passkey endpoints: enrolment for the signed-in operator and passwordless
// sign-in. roots/pkg/passkey owns the ceremonies and the fleet's
// verification policy (discoverable credentials, user verification,
// single-use browser-bound challenges); this file owns stem's routes, the
// cookie that binds a ceremony to its browser, and the relying-party origin.

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/passkey"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// PublicOriginEnv names the HTTPS origin operators browse to, such as
// https://stem.example.com:8444: the host its certificate names. Passkeys
// are bound to it. Unset, it is https://localhost on the port actually bound.
const PublicOriginEnv = "STEM_PUBLIC_ORIGIN"

// publicOriginFromEnv reads PublicOriginEnv and refuses one roots would not
// accept as a relying party (not a canonical HTTPS origin, or an IP host), so
// a bad value stops the daemon at start rather than disabling passkeys later.
func publicOriginFromEnv() (string, error) {
	origin := strings.TrimSpace(os.Getenv(PublicOriginEnv))
	if origin == "" {
		return "", nil
	}
	if _, err := passkey.New(passkey.ConfigFor(origin, 0, passkeyDisplayName)); err != nil {
		return "", fmt.Errorf("%s %q: %w", PublicOriginEnv, origin, err)
	}
	return origin, nil
}

const passkeyDisplayName = "Stem"

// passkeyCeremonyTTL matches roots' ceremony timeout: the cookie lives
// no longer than the challenge it names.
const passkeyCeremonyTTL = 5 * time.Minute

// initPasskeys builds the relying party for the public origin, or for
// localhost on the port the listener serves on, with a fresh ceremony store:
// a session is valid only with the service that issued it.
func (s *Server) initPasskeys(port int) {
	cfg := passkey.ConfigFor(s.publicOrigin, port, passkeyDisplayName)
	service, err := passkey.New(cfg)
	if err != nil {
		logging.Warn("Passkeys disabled: the origin is not a valid relying party",
			"origin", cfg.Origin, "error", err.Error())
	}
	s.passkeys = service
	s.passkeyCeremonies = passkey.NewStore()
}

// passkeyCookieScope returns a ceremony cookie's name and path. Each purpose
// has its own cookie scoped to its own finish route, so it travels with no
// other request. Recovery's also reaches complete, where it binds the grant.
func passkeyCookieScope(purpose passkey.Purpose) (string, string) {
	if purpose == passkey.Registration {
		return "stem_passkey_register", "/api/v1/auth/webauthn/register/finish"
	}
	if purpose == passkey.Recovery {
		return "stem_passkey_recovery", "/api/v1/recovery/passkey/"
	}
	return "stem_passkey_login", "/api/v1/auth/webauthn/login/finish"
}

func setPasskeyCookie(w http.ResponseWriter, purpose passkey.Purpose, value string, maxAge int) {
	name, path := passkeyCookieScope(purpose)
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// startPasskeyCeremony keeps the session server-side under a random browser
// secret and hands the browser only "<ceremony id>.<secret>" in an HttpOnly
// cookie. account is the user handle for enrolment and empty for sign-in.
func (s *Server) startPasskeyCeremony(
	w http.ResponseWriter, purpose passkey.Purpose, session *passkey.Session, account string,
) error {
	const secretBytes = 32
	secret := make([]byte, secretBytes)
	_, _ = rand.Read(secret) // crypto/rand.Read never returns an error
	browser := base64.RawURLEncoding.EncodeToString(secret)
	id, err := s.passkeyCeremonies.Add(*session, passkey.Binding{
		Browser: browser, AccountID: account, Purpose: purpose,
	})
	if err != nil {
		return err
	}
	setPasskeyCookie(w, purpose, id+"."+browser, int(passkeyCeremonyTTL.Seconds()))
	return nil
}

// takePasskeyCeremony consumes the ceremony the request's cookie names. The
// cookie is spent either way: a failed finish needs a fresh challenge.
func (s *Server) takePasskeyCeremony(
	w http.ResponseWriter, r *http.Request, purpose passkey.Purpose, account string,
) (passkey.Session, bool) {
	setPasskeyCookie(w, purpose, "", -1)
	name, _ := passkeyCookieScope(purpose)
	cookie, err := r.Cookie(name)
	if err != nil {
		return passkey.Session{}, false
	}
	id, browser, ok := strings.Cut(cookie.Value, ".")
	if !ok {
		return passkey.Session{}, false
	}
	return s.passkeyCeremonies.Take(id, passkey.Binding{
		Browser: browser, AccountID: account, Purpose: purpose,
	})
}

// handleWebAuthnRegisterBegin issues a creation challenge.
func (s *Server) handleWebAuthnRegisterBegin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.passkeys == nil {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNotConfigured))
		return
	}
	account := s.authManager.PasskeyAccount()
	options, session, err := s.passkeys.BeginRegistration(account)
	if err == nil {
		err = s.startPasskeyCeremony(w, passkey.Registration, session, string(account.WebAuthnID()))
	}
	if err != nil {
		logging.AuditWebAuthnRegister(r.Context(), r, account.WebAuthnName(),
			logging.MFAResultFailure, err.Error())
		writeError(w, r, mapMFAError(err))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, options)
}

// handleWebAuthnRegisterFinish validates the attestation and stores
// the credential on success.
func (s *Server) handleWebAuthnRegisterFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.passkeys == nil {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNotConfigured))
		return
	}
	account := s.authManager.PasskeyAccount()
	username := account.WebAuthnName()
	session, ok := s.takePasskeyCeremony(w, r, passkey.Registration, string(account.WebAuthnID()))
	if !ok {
		logging.AuditWebAuthnRegister(r.Context(), r, username,
			logging.MFAResultFailure, "no matching ceremony")
		writeError(w, r, errCeremonyExpired)
		return
	}
	var req webAuthnRegisterFinishRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(req.Credential))
	credential, err := s.passkeys.FinishRegistration(account, session, r)
	if err != nil {
		logging.AuditWebAuthnRegister(r.Context(), r, username,
			logging.MFAResultFailure, err.Error())
		writeError(w, r, apierr.Wrap(err, apierr.InvalidInput,
			"The browser's passkey response could not be verified.",
			"Try registering the passkey again; if it keeps failing, use another authenticator or browser."))
		return
	}
	claims, _ := s.extractClaims(r)
	saveErr := s.authManager.AddPasskey(claims.Epoch, req.Name, *credential)
	if s.refuseEndedSession(w, r, saveErr) {
		return
	}
	if saveErr != nil {
		logging.AuditWebAuthnRegister(r.Context(), r, username,
			logging.MFAResultFailure, "store refused the passkey")
		writeError(w, r, mapPasskeyError(saveErr))
		return
	}
	logging.AuditWebAuthnRegister(r.Context(), r, username,
		logging.MFAResultSuccess, "registered")
	authlog.FactorChanged(r.Context(), logging.FromContext(r.Context()).With("name", req.Name), r,
		authlog.EventFactorEnrolled, authlog.FactorPasskey, logging.SecurityClientIP(r, s.trustedProxies), username)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, map[string]any{
		jsonFieldSuccess: true,
		"credentialId":   base64.RawURLEncoding.EncodeToString(credential.ID),
	})
}

// handleWebAuthnLoginBegin issues a username-free assertion challenge.
func (s *Server) handleWebAuthnLoginBegin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.passkeys == nil {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNotConfigured))
		return
	}
	username := s.authManager.GetUsername()
	if !s.authManager.HasWebAuthnCredentials() {
		logging.AuditWebAuthnLogin(r.Context(), r, username,
			logging.MFAResultFailure, auth.ErrWebAuthnNoCredentials.Error())
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNoCredentials))
		return
	}
	options, session, err := s.passkeys.BeginLogin()
	if err == nil {
		err = s.startPasskeyCeremony(w, passkey.Login, session, "")
	}
	if err != nil {
		logging.AuditWebAuthnLogin(r.Context(), r, username,
			logging.MFAResultFailure, err.Error())
		writeError(w, r, mapMFAError(err))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, options)
}

// handleWebAuthnLoginFinish validates an assertion. On success, the
// browser has proven possession of a registered passkey; the user
// receives a full access + refresh token pair just like the password
// path.
func (s *Server) handleWebAuthnLoginFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.passkeys == nil {
		writeError(w, r, mapMFAError(auth.ErrWebAuthnNotConfigured))
		return
	}
	username := s.authManager.GetUsername()
	session, ok := s.takePasskeyCeremony(w, r, passkey.Login, "")
	if !ok {
		logging.AuditWebAuthnLogin(r.Context(), r, username,
			logging.MFAResultFailure, "no matching ceremony")
		writeError(w, r, errCeremonyExpired)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
	_, credential, err := s.passkeys.FinishLogin(s.authManager.ResolvePasskey, session, r)
	if err != nil {
		logging.AuditWebAuthnLogin(r.Context(), r, username,
			logging.MFAResultFailure, err.Error())
		writeError(w, r, apierr.Wrap(err, apierr.Unauthenticated,
			"The passkey could not be verified.",
			"Try again with a passkey registered for this daemon, or sign in with your password."))
		return
	}
	// The updated counter must be durable before a session is issued: a
	// counter that only reached memory would let a cloned authenticator replay
	// after the next restart.
	if saveErr := s.authManager.UsePasskey(*credential); saveErr != nil {
		logging.AuditWebAuthnLogin(r.Context(), r, username,
			logging.MFAResultFailure, "store refused the passkey counter")
		writeError(w, r, mapMFAError(saveErr))
		return
	}

	if s.openSession(w, r, username) {
		logging.AuditWebAuthnLogin(r.Context(), r, username, logging.MFAResultSuccess, "login completed")
		s.auditor.LoginSuccess(r.Context(), r, username, username)
	}
}
