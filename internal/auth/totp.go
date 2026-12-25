// SPDX-License-Identifier: BUSL-1.1

package auth

// The second factor. roots' pkg/totp enrols and verifies the TOTP
// secret against the credential store and refuses a code that was already
// used; this file binds it to the Manager and renders the enrolment QR code the
// UI shows. The step between the password and the code is roots
// pkg/session's pending second-factor token.

import (
	"bytes"
	"fmt"
	"image/png"

	"github.com/pquerna/otp"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/totp"
)

// DefaultTOTPIssuer is the issuer authenticator apps display.
const DefaultTOTPIssuer = "Stem"

// totpQRSize is the side length in pixels of the rendered QR PNG, the
// smallest that scans reliably on retina displays.
const totpQRSize = 256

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

// BeginTOTPEnrolment stages a new secret in memory for session. Nothing is
// stored until [Manager.ConfirmTOTPEnrolment] from the same session sees a
// valid code from it, and an enabled factor cannot be replaced this way
// (totp.ErrAlreadyEnrolled).
func (m *Manager) BeginTOTPEnrolment(session string) (TOTPEnrolment, error) {
	enrolment, err := m.authenticator().BeginEnrolment(session)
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

// ConfirmTOTPEnrolment stores the staged secret if session began it and code
// is valid for it.
func (m *Manager) ConfirmTOTPEnrolment(session string, epoch uint64, code string) error {
	if err := m.authenticator().ConfirmEnrolment(session, epoch, code); err != nil {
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
func (m *Manager) DisableTOTP(epoch uint64) error {
	if err := m.authenticator().Disable(epoch); err != nil {
		return fmt.Errorf("disable TOTP: %w", err)
	}
	return nil
}
