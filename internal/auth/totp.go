// SPDX-License-Identifier: BUSL-1.1

package auth

// The second factor. foundation's pkg/totp enrols and verifies the TOTP
// secret against the credential store and refuses a code that was already
// used; this file binds it to the Manager, renders the enrolment QR code the
// UI shows, and issues the short-lived token that carries a login from the
// password step to the code step.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pquerna/otp"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/totp"
)

// DefaultTOTPIssuer is the issuer authenticator apps display.
const DefaultTOTPIssuer = "Stem"

// totpQRSize is the side length in pixels of the rendered QR PNG, the
// smallest that scans reliably on retina displays.
const totpQRSize = 256

var (
	// ErrMFATokenInvalid indicates the `mfa_token` presented to the
	// TOTP login finisher was not a valid pending-MFA JWT.
	ErrMFATokenInvalid = errors.New("invalid MFA token")
	// ErrMFATokenExpired indicates the pending-MFA JWT exceeded its
	// short TTL.
	ErrMFATokenExpired = errors.New("MFA token expired")
)

// MFAPendingTokenDuration is the lifetime of the short-lived JWT
// issued when a password check succeeds but a second factor is still
// required. Five minutes is enough for a user to fish their phone out
// of their pocket and short enough that a stolen token is useless in
// practice.
const MFAPendingTokenDuration = 5 * time.Minute

// mfaPendingClaimKey is the custom claim name on the pending-MFA JWT.
const mfaPendingClaimKey = "mfa_pending"

// managerStore is the credential store as pkg/totp sees it. Writes go through
// [Manager.commit], so the working copy follows every change the
// authenticator makes.
type managerStore struct{ m *Manager }

func (s managerStore) Account() (credstore.Account, error) {
	if s.m.store == nil {
		return credstore.Account{}, ErrNoCredentialStore
	}
	acct, err := s.m.store.Account()
	if err != nil {
		return credstore.Account{}, fmt.Errorf("read the administrator account: %w", err)
	}
	return acct, nil
}

func (s managerStore) Update(fn func(*credstore.Account) error) error {
	return s.m.commit(fn)
}

// TOTPEnrolment is what the UI shows while a secret is being enrolled.
type TOTPEnrolment struct {
	totp.Enrolment

	// QRCodePNG renders Enrolment.URI.
	QRCodePNG []byte
}

// BeginTOTPEnrolment stages a new secret in memory. Nothing is stored until
// [Manager.ConfirmTOTPEnrolment] sees a valid code from it, and an enabled
// factor cannot be replaced this way (totp.ErrAlreadyEnrolled).
func (m *Manager) BeginTOTPEnrolment() (TOTPEnrolment, error) {
	enrolment, err := m.authenticator().BeginEnrolment()
	if err != nil {
		return TOTPEnrolment{}, fmt.Errorf("begin TOTP enrolment: %w", err)
	}
	key, err := otp.NewKeyFromURL(enrolment.URI)
	if err != nil {
		return TOTPEnrolment{}, fmt.Errorf("parse the provisioning URI: %w", err)
	}
	img, err := key.Image(totpQRSize, totpQRSize)
	if err != nil {
		return TOTPEnrolment{}, fmt.Errorf("render the TOTP QR code: %w", err)
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, img); err != nil {
		return TOTPEnrolment{}, fmt.Errorf("encode the TOTP QR code: %w", err)
	}
	return TOTPEnrolment{Enrolment: enrolment, QRCodePNG: buf.Bytes()}, nil
}

// ConfirmTOTPEnrolment stores the staged secret if code is valid for it.
func (m *Manager) ConfirmTOTPEnrolment(code string) error {
	if err := m.authenticator().ConfirmEnrolment(code); err != nil {
		return fmt.Errorf("confirm TOTP enrolment: %w", err)
	}
	return nil
}

// TOTPEnabled reports whether the account has a verified TOTP secret. The
// login flow consults it after a successful password check.
func (m *Manager) TOTPEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.totpEnabled
}

// VerifyTOTPCode checks a code against the stored secret. A code from a step
// already accepted is refused, so a code cannot be replayed.
func (m *Manager) VerifyTOTPCode(code string) error {
	if err := m.authenticator().Verify(code); err != nil {
		return fmt.Errorf("verify TOTP code: %w", err)
	}
	return nil
}

// DisableTOTP removes the stored secret. Step-up checks (password and current
// code) happen in the HTTP layer first. The factor stays on if the store
// refuses the change.
func (m *Manager) DisableTOTP() error {
	if err := m.authenticator().Disable(); err != nil {
		return fmt.Errorf("disable TOTP: %w", err)
	}
	return nil
}

// GenerateMFAPendingToken issues a short-lived JWT signalling that a
// password check succeeded but a second factor is still required. The
// token's `mfa_pending` custom claim is set to true and its TTL is
// [MFAPendingTokenDuration]. The token has a distinct TokenType so it
// cannot be accepted by ValidateToken-paths that expect a full access
// token.
func (m *Manager) GenerateMFAPendingToken(username string) (string, error) {
	m.mu.RLock()
	secret := m.jwtSecret
	issuer := m.issuer
	epoch := m.epoch
	m.mu.RUnlock()

	now := time.Now()
	tokenID, err := m.generateTokenID()
	if err != nil {
		return "", err
	}

	claims := jwt.MapClaims{
		"sub":              username,
		"username":         username,
		"token_type":       "mfa_pending",
		"iss":              issuer,
		"iat":              now.Unix(),
		"nbf":              now.Unix(),
		"exp":              now.Add(MFAPendingTokenDuration).Unix(),
		"jti":              tokenID,
		"epoch":            epoch,
		mfaPendingClaimKey: true,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(secret)
	if err != nil {
		return "", fmt.Errorf("sign mfa pending token: %w", err)
	}
	return signed, nil
}

// ValidateMFAPendingToken parses an mfa_token returned by the login
// endpoint and returns the username it was minted for. Returns
// ErrMFATokenExpired / ErrMFATokenInvalid for the expected failure
// modes. A token revoked by [Manager.RevokeMFAPendingToken] is invalid.
func (m *Manager) ValidateMFAPendingToken(_ context.Context, tokenString string) (string, error) {
	username, _, _, err := m.parseMFAPendingToken(tokenString)
	return username, err
}

// RevokeMFAPendingToken spends an mfa_token. The login handler calls it after
// a wrong code, so one password check buys one guess, not a window of guesses.
func (m *Manager) RevokeMFAPendingToken(tokenString string) {
	if _, id, expires, err := m.parseMFAPendingToken(tokenString); err == nil {
		m.blacklist.Add(id, expires)
	}
}

func (m *Manager) parseMFAPendingToken(tokenString string) (string, string, time.Time, error) {
	m.mu.RLock()
	secret := m.jwtSecret
	epoch := m.epoch
	m.mu.RUnlock()

	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrMFATokenInvalid
		}
		return secret, nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return "", "", time.Time{}, ErrMFATokenExpired
		}
		return "", "", time.Time{}, ErrMFATokenInvalid
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !token.Valid || !ok {
		return "", "", time.Time{}, ErrMFATokenInvalid
	}
	pending, _ := claims[mfaPendingClaimKey].(bool)
	username, _ := claims["username"].(string)
	// JSON numbers decode as float64; an epoch is small enough to be exact.
	if tokenEpoch, isNumber := claims["epoch"].(float64); !isNumber || uint64(tokenEpoch) != epoch {
		return "", "", time.Time{}, ErrMFATokenInvalid
	}
	id, _ := claims["jti"].(string)
	exp, expErr := claims.GetExpirationTime()
	if !pending || username == "" || id == "" || expErr != nil || exp == nil {
		return "", "", time.Time{}, ErrMFATokenInvalid
	}
	if m.blacklist.IsBlacklisted(id) {
		return "", "", time.Time{}, ErrMFATokenInvalid
	}
	return username, id, exp.Time, nil
}

// IssueAccessToken is the public access-token issuer used by the
// TOTP login finisher after a successful second-factor verification.
// It mirrors the Authenticate happy path (generateToken) without
// repeating the password check.
func (m *Manager) IssueAccessToken(username string) (string, error) {
	return m.generateToken(username)
}
