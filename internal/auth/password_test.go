// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/callout"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/passwordpolicy"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// TestCheckPassword_RootsPassword pins login to the roots
// Argon2id record: the right password authenticates, and a wrong,
// oversize or non-Argon2id credential is refused the same way.
func TestCheckPassword_RootsPassword(t *testing.T) {
	t.Parallel()

	const plaintext = "Correct-Horse-Battery-9"
	record, err := password.Hash(plaintext)
	if err != nil {
		t.Fatalf("password.Hash: %v", err)
	}
	// TestMain runs the package at roots' test cost, so the record carries
	// the test profile; any other work factor must still be refused below.
	if !strings.HasPrefix(record, "$argon2id$v=19$") {
		t.Fatalf("record %q is not an Argon2id PHC record", record)
	}
	params := strings.Split(record, "$")[3]

	tests := []struct {
		name    string
		hash    string
		guess   string
		wantErr error
	}{
		{name: "right password", hash: record, guess: plaintext},
		{name: "wrong password", hash: record, guess: "Wrong-Horse-Battery-9", wantErr: lockout.ErrInvalidCredentials},
		{
			name:    "oversize password",
			hash:    record,
			guess:   strings.Repeat("a", password.MaxBytes+1),
			wantErr: lockout.ErrInvalidCredentials,
		},
		{
			name:    "bcrypt record",
			hash:    "$2a$10$N9qo8uLOickgx2ZMRZoMy.MN4fJR7M/Cq5sRmz8R0KfRqDzzXcC9a",
			guess:   plaintext,
			wantErr: lockout.ErrInvalidCredentials,
		},
		{
			name:    "weaker argon2id parameters",
			hash:    strings.Replace(record, params, "m=8192,t=1,p=1", 1),
			guess:   plaintext,
			wantErr: lockout.ErrInvalidCredentials,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mgr, mgrErr := auth.NewManagerFromHash("operator", tt.hash)
			if mgrErr != nil {
				t.Fatalf("NewManagerFromHash: %v", mgrErr)
			}

			authErr := mgr.CheckPassword(context.Background(), "192.0.2.1", "operator", tt.guess)
			if !errors.Is(authErr, tt.wantErr) {
				t.Fatalf("CheckPassword() error = %v, want %v", authErr, tt.wantErr)
			}
		})
	}
}

func TestReplaceCredential(t *testing.T) {
	t.Parallel()

	manager := newStoreManager(t, filepath.Join(t.TempDir(), "auth"), "admin", "originalPassword123")

	newHash := "$argon2id$v=19$m=8192,t=1,p=1$YWJjZGVmZ2hpamtsbW5vcA$" +
		"aGFzaC1zdHViLWZvci10ZXN0aW5nLW9ubHkAAAAAAA"
	if err := manager.ReplaceCredential(newHash, false); err != nil {
		t.Fatalf("ReplaceCredential() error: %v", err)
	}

	if got := manager.GetPasswordHash(); got != newHash {
		t.Errorf("GetPasswordHash() = %q, want %q", got, newHash)
	}
}

func TestGetUsername(t *testing.T) {
	t.Parallel()

	manager, err := auth.NewManager("testadmin", "testPassword123!")
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	if got := manager.GetUsername(); got != "testadmin" {
		t.Errorf("GetUsername() = %q, want %q", got, "testadmin")
	}
}

// TestFirstRun_UnclaimedDaemonRejectsAllPasswords locks the cross-repo
// first-run invariant (#356): an unclaimed daemon has no stored hash, and
// no password authenticates against it, so a fresh install forces the
// operator through setup. Mirrors the same guarantee seed/niac make.
func TestFirstRun_UnclaimedDaemonRejectsAllPasswords(t *testing.T) {
	t.Parallel()

	mgr, err := auth.NewManagerFromHash("admin", "")
	if err != nil {
		t.Fatalf("NewManagerFromHash: %v", err)
	}

	for _, guess := range []string{"", "admin", "password", "changeme", "default", "stem"} {
		if authErr := mgr.CheckPassword(
			context.Background(),
			"192.0.2.1",
			"admin",
			guess,
		); !errors.Is(
			authErr,
			lockout.ErrInvalidCredentials,
		) {
			t.Errorf("unclaimed daemon authenticated password %q (err=%v): usable default leaked", guess, authErr)
		}
	}
}

// TestCheckNewPassword_OfflineByDefault verifies the policy makes no breach
// lookup unless the operator opts in: unset and every value other than "1".
// A lookup that ran would report either BreachChecked or BreachErr.
func TestCheckNewPassword_OfflineByDefault(t *testing.T) {
	for _, value := range []string{"", "0", "true", "yes", " 1"} {
		t.Setenv("STEM_ENABLE_HIBP", value)
		res, err := auth.CheckNewPassword(t.Context(), "violet-harbour-lantern-73", "admin", claimed)
		if err != nil {
			t.Fatalf("STEM_ENABLE_HIBP=%q: %v", value, err)
		}
		if res.BreachChecked || res.BreachErr != nil {
			t.Errorf("STEM_ENABLE_HIBP=%q: a breach lookup ran", value)
		}
	}
}

func claimed() (bool, error) { return true, nil }

// TestCheckNewPassword_NoLookupBeforeSetup: with the operator's opt-in, the
// first administrator password still gets the local checks only. The lookup
// reports setup pending and makes no connection.
func TestCheckNewPassword_NoLookupBeforeSetup(t *testing.T) {
	t.Setenv("STEM_ENABLE_HIBP", "1")
	res, err := auth.CheckNewPassword(t.Context(), "violet-harbour-lantern-73", "admin",
		func() (bool, error) { return false, nil })
	if err != nil {
		t.Fatalf("CheckNewPassword before setup: %v", err)
	}
	if res.BreachChecked || !errors.Is(res.BreachErr, callout.ErrSetupPending) {
		t.Fatalf("breach lookup before setup: checked=%v err=%v; want not checked, setup pending",
			res.BreachChecked, res.BreachErr)
	}
}

func TestCheckNewPassword_Policy(t *testing.T) {
	t.Setenv("STEM_ENABLE_HIBP", "")
	tests := []struct {
		name     string
		password string
		wantErr  error
	}{
		{name: "strong passphrase", password: "violet-harbour-lantern-73"},
		{name: "too short", password: "Sh0rt!pw", wantErr: passwordpolicy.ErrTooShort},
		{name: "too long", password: strings.Repeat("x", 1025), wantErr: passwordpolicy.ErrTooLong},
		{name: "long but guessable", password: "passwordpassword", wantErr: passwordpolicy.ErrTooWeak},
		{name: "built from the product name", password: "stemstemstem1", wantErr: passwordpolicy.ErrTooWeak},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := auth.CheckNewPassword(t.Context(), tt.password, "admin", claimed)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("CheckNewPassword(%q) = %v, want %v", tt.password, err, tt.wantErr)
			}
		})
	}
}

func TestHIBPEnabled(t *testing.T) {
	t.Setenv("STEM_ENABLE_HIBP", "")
	if auth.HIBPEnabled() {
		t.Error("HIBP must be disabled when unset")
	}
	t.Setenv("STEM_ENABLE_HIBP", "1")
	if !auth.HIBPEnabled() {
		t.Error("HIBP must be enabled by STEM_ENABLE_HIBP=1")
	}
}
