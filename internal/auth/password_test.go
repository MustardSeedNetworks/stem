// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
	"github.com/MustardSeedNetworks/foundation/pkg/password"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// TestAuthenticate_FoundationPassword pins login to the foundation
// Argon2id record: the right password authenticates, and a wrong,
// oversize or non-Argon2id credential is refused the same way.
func TestAuthenticate_FoundationPassword(t *testing.T) {
	t.Parallel()

	const plaintext = "Correct-Horse-Battery-9"
	record, err := password.Hash(plaintext)
	if err != nil {
		t.Fatalf("password.Hash: %v", err)
	}
	// TestMain runs the package at foundation's test cost, so the record carries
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
			mgr, mgrErr := auth.NewManagerFromHash("test-secret-key-minimum-32chars!", 0, "operator", tt.hash)
			if mgrErr != nil {
				t.Fatalf("NewManagerFromHash: %v", mgrErr)
			}
			t.Cleanup(mgr.Stop)

			_, authErr := mgr.Authenticate(context.Background(), "192.0.2.1", "operator", tt.guess)
			if !errors.Is(authErr, tt.wantErr) {
				t.Fatalf("Authenticate() error = %v, want %v", authErr, tt.wantErr)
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

	manager, err := auth.NewManager(
		"test-secret-key-minimum-32chars!",
		0,
		"testadmin",
		"testPassword123!",
	)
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

	mgr, err := auth.NewManagerFromHash("test-secret-key-minimum-32chars!", 0, "admin", "")
	if err != nil {
		t.Fatalf("NewManagerFromHash: %v", err)
	}
	t.Cleanup(mgr.Stop)

	for _, guess := range []string{"", "admin", "password", "changeme", "default", "stem"} {
		if _, authErr := mgr.Authenticate(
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
