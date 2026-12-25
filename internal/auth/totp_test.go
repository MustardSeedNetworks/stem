// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"bytes"
	"errors"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	fdntotp "github.com/MustardSeedNetworks/roots/pkg/totp"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// TestManagerTOTP_Enrolment covers what stem adds over roots'
// authenticator: a QR code the UI can show, the stem issuer and account in the
// provisioning URI, and a working copy that follows the store.
func TestManagerTOTP_Enrolment(t *testing.T) {
	t.Parallel()

	mgr := mustNewManagerForTOTPTest(t)
	if mgr.TOTPEnabled() {
		t.Fatal("expected MFA disabled on a fresh manager")
	}

	enrolment, err := mgr.BeginTOTPEnrolment(testSession)
	if err != nil {
		t.Fatalf("BeginTOTPEnrolment: %v", err)
	}
	if !strings.HasPrefix(enrolment.URI, "otpauth://totp/") ||
		!strings.Contains(enrolment.URI, "issuer="+auth.DefaultTOTPIssuer) ||
		!strings.Contains(enrolment.URI, "admin") {
		t.Errorf("provisioning URI %q lacks the issuer or the account", enrolment.URI)
	}
	if _, err = png.Decode(bytes.NewReader(enrolment.QRCodePNG)); err != nil {
		t.Errorf("QR code is not a PNG: %v", err)
	}
	if mgr.TOTPEnabled() {
		t.Error("beginning enrolment must not enable MFA")
	}

	code, err := totp.GenerateCode(enrolment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("derive code: %v", err)
	}
	if err = mgr.ConfirmTOTPEnrolment(testSession, mgr.Epoch(mgr.GetUsername()), code); err != nil {
		t.Fatalf("ConfirmTOTPEnrolment: %v", err)
	}
	if !mgr.TOTPEnabled() {
		t.Error("confirming enrolment must enable MFA")
	}
}

// testSession is the browser session these tests enrol from.
const testSession = "session-a"

// TestManagerTOTP_EnrolmentBoundToSession: another session cannot confirm a
// secret it did not begin, and the refusal leaves the enrolment usable.
func TestManagerTOTP_EnrolmentBoundToSession(t *testing.T) {
	t.Parallel()

	mgr := mustNewManagerForTOTPTest(t)
	enrolment, err := mgr.BeginTOTPEnrolment(testSession)
	if err != nil {
		t.Fatalf("BeginTOTPEnrolment: %v", err)
	}
	code, err := totp.GenerateCode(enrolment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("derive code: %v", err)
	}
	if err = mgr.ConfirmTOTPEnrolment(
		"session-b",
		mgr.Epoch(mgr.GetUsername()),
		code,
	); !errors.Is(
		err,
		fdntotp.ErrNoEnrolment,
	) {
		t.Fatalf("confirm from another session = %v, want ErrNoEnrolment", err)
	}
	if mgr.TOTPEnabled() {
		t.Fatal("another session's confirmation enabled MFA")
	}
	if err = mgr.ConfirmTOTPEnrolment(testSession, mgr.Epoch(mgr.GetUsername()), code); err != nil {
		t.Fatalf("confirm from the enrolling session: %v", err)
	}
}

// TestManagerTOTP_Verify pins the codes a login accepts.
func TestManagerTOTP_Verify(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		code    func(secret string) string
		wantErr error
	}{
		{name: "wrong code", code: func(string) string { return "000000" }, wantErr: fdntotp.ErrInvalidCode},
		{name: "malformed code", code: func(string) string { return "12ab56" }, wantErr: fdntotp.ErrInvalidCode},
		{name: "empty code", code: func(string) string { return "" }, wantErr: fdntotp.ErrInvalidCode},
		{
			name: "code from ten minutes ago",
			code: func(secret string) string {
				c, _ := totp.GenerateCode(secret, time.Now().Add(-10*time.Minute).UTC())
				return c
			},
			wantErr: fdntotp.ErrInvalidCode,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mgr := mustNewManagerForTOTPTest(t)
			enrolment, err := mgr.BeginTOTPEnrolment(testSession)
			if err != nil {
				t.Fatal(err)
			}
			// Confirm with the previous step's code, so the current one is
			// still unspent for the subtests that need it.
			code, err := totp.GenerateCode(enrolment.Secret, time.Now().Add(-30*time.Second).UTC())
			if err != nil {
				t.Fatal(err)
			}
			if err = mgr.ConfirmTOTPEnrolment(testSession, mgr.Epoch(mgr.GetUsername()), code); err != nil {
				t.Fatal(err)
			}
			if err = mgr.VerifyTOTPCode(tt.code(enrolment.Secret)); !errors.Is(err, tt.wantErr) {
				t.Errorf("VerifyTOTPCode = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// TestManagerTOTP_CodeIsSingleUse is the replay defence stem gained with
// roots' authenticator: the code that confirmed enrolment, or that
// finished a login, cannot be presented again.
func TestManagerTOTP_CodeIsSingleUse(t *testing.T) {
	t.Parallel()

	mgr := mustNewManagerForTOTPTest(t)
	code := enrolTOTP(t, mgr)
	if err := mgr.VerifyTOTPCode(code); !errors.Is(err, fdntotp.ErrInvalidCode) {
		t.Errorf("the enrolment code was accepted again: %v", err)
	}
}

func TestManagerTOTP_Disable(t *testing.T) {
	t.Parallel()

	mgr := mustNewManagerForTOTPTest(t)
	enrolTOTP(t, mgr)
	if err := mgr.DisableTOTP(mgr.Epoch(mgr.GetUsername())); err != nil {
		t.Fatalf("DisableTOTP: %v", err)
	}
	if mgr.TOTPEnabled() {
		t.Error("DisableTOTP must clear the enabled flag")
	}
	if err := mgr.VerifyTOTPCode("123456"); !errors.Is(err, fdntotp.ErrNotEnrolled) {
		t.Errorf("VerifyTOTPCode after disable = %v, want ErrNotEnrolled", err)
	}
}

// mustNewManagerForTOTPTest builds an auth.Manager over a credential store
// with deterministic test credentials, so the factors a test enrols are
// persisted the way the daemon persists them.
func mustNewManagerForTOTPTest(t *testing.T) *auth.Manager {
	t.Helper()
	return newStoreManager(t, filepath.Join(t.TempDir(), "auth"), "admin", "TestPassw0rd!123")
}
