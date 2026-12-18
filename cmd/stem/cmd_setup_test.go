// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/instance"
	"github.com/MustardSeedNetworks/foundation/pkg/password"
	"github.com/MustardSeedNetworks/foundation/pkg/passwordpolicy"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const setupTestPassword = "kettle-orbit-granite-velvet-42"

func openTestStore(t *testing.T, dataDir string) *credstore.Store {
	t.Helper()
	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := auth.OpenStore(paths, trust)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// seedAdmin claims dataDir for username without the password policy, so tests
// that need a claimed daemon can use short passwords.
func seedAdmin(t *testing.T, dataDir, username, plaintext string) {
	t.Helper()
	hash, err := password.Hash(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if err = openTestStore(t, dataDir).Update(func(a *credstore.Account) error {
		a.Username, a.PasswordHash = username, hash
		return nil
	}); err != nil {
		t.Fatalf("seed the administrator: %v", err)
	}
}

func TestRunSetup(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		opts     setupOptions
		stdin    string
		claimed  bool
		wantErr  error
		wantUser string
	}{
		{name: "neither flag", opts: setupOptions{username: "admin"}, wantErr: errSetupFlags},
		{
			name:    "both flags",
			opts:    setupOptions{username: "admin", generate: true, fromStdin: true},
			wantErr: errSetupFlags,
		},
		{
			name:    "weak password on stdin",
			opts:    setupOptions{username: "admin", fromStdin: true},
			stdin:   "password1\n",
			wantErr: passwordpolicy.ErrTooShort,
		},
		{
			name:    "empty stdin",
			opts:    setupOptions{username: "admin", fromStdin: true},
			wantErr: errors.New("any"),
		},
		{
			name:     "password on stdin",
			opts:     setupOptions{username: "operator", fromStdin: true},
			stdin:    setupTestPassword + "\n",
			wantUser: "operator",
		},
		{name: "generated password", opts: setupOptions{username: "admin", generate: true}, wantUser: "admin"},
		{
			name:    "username with a space",
			opts:    setupOptions{username: "net ops", generate: true},
			wantErr: credstore.ErrUsername,
		},
		{
			name:    "username too long",
			opts:    setupOptions{username: strings.Repeat("a", credstore.MaxUsernameRunes+1), generate: true},
			wantErr: credstore.ErrUsername,
		},
		{
			name:    "already set up",
			opts:    setupOptions{username: "admin", generate: true},
			claimed: true,
			wantErr: auth.ErrAlreadyClaimed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dataDir := t.TempDir()
			if tt.claimed {
				seedAdmin(t, dataDir, "admin", "short")
			}
			var stdout bytes.Buffer
			err := runSetup(t.Context(), tt.opts, dataDir, strings.NewReader(tt.stdin), &stdout)
			switch {
			case tt.wantErr == nil && err != nil:
				t.Fatalf("runSetup: %v", err)
			case tt.wantErr != nil && err == nil:
				t.Fatalf("runSetup succeeded, want %v", tt.wantErr)
			case tt.wantErr != nil && tt.wantErr.Error() != "any" && !errors.Is(err, tt.wantErr):
				t.Fatalf("runSetup = %v, want %v", err, tt.wantErr)
			case tt.wantErr != nil:
				return
			}

			assertClaimed(t, dataDir, tt.wantUser, tt.opts, stdout.String())
		})
	}
}

// assertClaimed checks that runSetup stored username with the password it was
// given or printed, and printed a password only when it generated one.
func assertClaimed(t *testing.T, dataDir, username string, opts setupOptions, stdout string) {
	t.Helper()
	acct, err := openTestStore(t, dataDir).Account()
	if err != nil {
		t.Fatalf("the store is not claimed: %v", err)
	}
	if acct.Username != username {
		t.Errorf("username = %q, want %q", acct.Username, username)
	}
	plaintext := setupTestPassword
	if opts.generate {
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		plaintext = lines[len(lines)-1]
	} else if strings.Contains(stdout, setupTestPassword) {
		t.Error("a password read from stdin was printed")
	}
	if ok, verifyErr := password.Verify(acct.PasswordHash, plaintext); !ok || verifyErr != nil {
		t.Errorf("the stored hash does not match the password (%v)", verifyErr)
	}
}

// TestRunSetup_RefusesWhileTheDaemonHoldsTheDataDirectory: a headless setup
// must not race the setup page of a running daemon.
func TestRunSetup_RefusesWhileTheDaemonHoldsTheDataDirectory(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	lock, err := instance.Acquire(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })

	err = runSetup(t.Context(), setupOptions{username: "admin", generate: true}, dataDir, strings.NewReader(""),
		&bytes.Buffer{})
	if _, held := errors.AsType[*instance.HeldError](err); !held {
		t.Fatalf("runSetup = %v, want a HeldError", err)
	}
	if _, accountErr := openTestStore(t, dataDir).Account(); !errors.Is(accountErr, credstore.ErrUnclaimed) {
		t.Errorf("the store was written while the daemon held the directory: %v", accountErr)
	}
}
