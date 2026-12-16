// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const testClient = "192.0.2.1"

func TestNewManager_RequiresBothCredentials(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, username, password string }{
		{"neither", "", ""},
		{"no username", "", "password"},
		{"no password", "admin", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := auth.NewManager(tc.username, tc.password); !errors.Is(err, auth.ErrMissingCredentials) {
				t.Fatalf("NewManager() error = %v, want ErrMissingCredentials", err)
			}
		})
	}
}

// mustNewManager creates a test auth manager or fails the test.
func mustNewManager(t *testing.T, username, password string) *auth.Manager {
	t.Helper()
	mgr, err := auth.NewManager(username, password)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	return mgr
}

func TestCheckPassword(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		username string
		password string
		wantErr  error
	}{
		{"correct", "admin", "s3cret-pass", nil},
		{"username ignores case", "ADMIN", "s3cret-pass", nil},
		{"wrong username", "root", "s3cret-pass", lockout.ErrInvalidCredentials},
		{"wrong password", "admin", "wrong", lockout.ErrInvalidCredentials},
		{"password is case sensitive", "admin", "S3CRET-PASS", lockout.ErrInvalidCredentials},
		{"empty username", "", "s3cret-pass", lockout.ErrInvalidCredentials},
		{"empty password", "admin", "", lockout.ErrInvalidCredentials},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mgr := mustNewManager(t, "admin", "s3cret-pass")
			err := mgr.CheckPassword(context.Background(), testClient, tc.username, tc.password)
			if tc.wantErr == nil && err != nil {
				t.Fatalf("CheckPassword() = %v, want nil", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("CheckPassword() = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestIsAccount(t *testing.T) {
	t.Parallel()
	mgr := mustNewManager(t, "Admin", "s3cret-pass")
	for name, want := range map[string]bool{"Admin": true, "admin": true, "ADMIN": true, "admin2": false, "": false} {
		if got := mgr.IsAccount(name); got != want {
			t.Errorf("IsAccount(%q) = %v, want %v", name, got, want)
		}
	}
}

// A manager without a store has no account epoch, so no session can be bound
// to it; the store supplies one (store_test.go).
func TestEpoch_ZeroWithoutAStore(t *testing.T) {
	t.Parallel()
	if got := mustNewManager(t, "admin", "s3cret-pass").Epoch("admin"); got != 0 {
		t.Fatalf("Epoch(admin) = %d, want 0", got)
	}
}
