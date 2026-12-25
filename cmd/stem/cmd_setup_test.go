// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/passwordpolicy"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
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
		{
			name:    "neither flag",
			opts:    setupOptions{updates: setupcode.UpdatesOn, username: "admin"},
			wantErr: errSetupFlags,
		},
		{
			name:    "both flags",
			opts:    setupOptions{updates: setupcode.UpdatesOn, username: "admin", generate: true, fromStdin: true},
			wantErr: errSetupFlags,
		},
		{
			name:    "weak password on stdin",
			opts:    setupOptions{updates: setupcode.UpdatesOn, username: "admin", fromStdin: true},
			stdin:   "password1\n",
			wantErr: passwordpolicy.ErrTooShort,
		},
		{
			name:    "empty stdin",
			opts:    setupOptions{updates: setupcode.UpdatesOn, username: "admin", fromStdin: true},
			wantErr: errors.New("any"),
		},
		{
			name:     "password on stdin",
			opts:     setupOptions{updates: setupcode.UpdatesOn, username: "operator", fromStdin: true},
			stdin:    setupTestPassword + "\n",
			wantUser: "operator",
		},
		{
			name:     "generated password",
			opts:     setupOptions{updates: setupcode.UpdatesOn, username: "admin", generate: true},
			wantUser: "admin",
		},
		{
			name:    "username with a space",
			opts:    setupOptions{updates: setupcode.UpdatesOn, username: "net ops", generate: true},
			wantErr: credstore.ErrUsername,
		},
		{
			name: "username too long",
			opts: setupOptions{
				updates:  setupcode.UpdatesOn,
				username: strings.Repeat("a", credstore.MaxUsernameRunes+1),
				generate: true,
			},
			wantErr: credstore.ErrUsername,
		},
		{
			name:    "already set up keeps its update choice",
			opts:    setupOptions{updates: setupcode.UpdatesOff, username: "admin", generate: true},
			claimed: true,
			wantErr: credstore.ErrClaimed,
		},
		{
			name:     "updates off",
			opts:     setupOptions{updates: setupcode.UpdatesOff, username: "admin", generate: true},
			wantUser: "admin",
		},
		{
			name:    "updates neither on nor off",
			opts:    setupOptions{updates: "automatic", username: "admin", generate: true},
			wantErr: setupcode.ErrUpdates,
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
				assertNoUpdateChoice(t, dataDir)
				return
			}

			assertClaimed(t, dataDir, tt.wantUser, tt.opts, stdout.String())
			assertUpdateChoice(t, dataDir, tt.opts.updates)
		})
	}
}

// assertNoUpdateChoice checks that a refused setup left the update choice as
// it was: unset.
func assertNoUpdateChoice(t *testing.T, dataDir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dataDir, update.SettingsName)); !os.IsNotExist(err) {
		t.Fatalf("a refused setup wrote the update choice: %v", err)
	}
}

// assertUpdateChoice checks that setup saved the update mode the choice
// stands for.
func assertUpdateChoice(t *testing.T, dataDir string, choice setupcode.Updates) {
	t.Helper()
	want := update.ModeCheck
	if choice == setupcode.UpdatesOff {
		want = update.ModeOff
	}
	if settings, err := update.LoadSettings(dataDir); err != nil || settings.Mode != want {
		t.Fatalf("saved update mode = %q (%v), want %q", settings.Mode, err, want)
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

func TestRunSetup_RemovesTheCodeADaemonLeft(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	code := issueSetupCode(t, dataDir)

	opts := setupOptions{updates: setupcode.UpdatesOn, username: "admin", generate: true}
	if err := runSetup(t.Context(), opts, dataDir, strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(code); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the setup code is still in %s: %v", code, err)
	}
}

// A code that cannot be removed stops setup while there is still no account:
// one created first would have a generated password nobody was shown.
func TestRunSetup_CreatesNoAccountWhenTheCodeStays(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	code := issueSetupCode(t, dataDir)
	if err := os.Remove(code); err != nil {
		t.Fatal(err)
	}
	// A directory with something in it cannot be removed as a file.
	if err := os.MkdirAll(filepath.Join(code, "kept"), 0o700); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	opts := setupOptions{updates: setupcode.UpdatesOn, username: "admin", generate: true}
	err := runSetup(t.Context(), opts, dataDir, strings.NewReader(""), &stdout)
	if err == nil || !strings.Contains(err.Error(), "clear the setup code") {
		t.Fatalf("runSetup = %v, want a failure naming the setup code", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("a refused setup printed %q", stdout.String())
	}
	if _, err = openTestStore(t, dataDir).Account(); !errors.Is(err, credstore.ErrUnclaimed) {
		t.Errorf("Account = %v, want none", err)
	}

	if err = os.RemoveAll(code); err != nil {
		t.Fatal(err)
	}
	if err = runSetup(t.Context(), opts, dataDir, strings.NewReader(""), &stdout); err != nil {
		t.Fatalf("the second try: %v", err)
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

	err = runSetup(
		t.Context(),
		setupOptions{updates: setupcode.UpdatesOn, username: "admin", generate: true},
		dataDir,
		strings.NewReader(""),
		&bytes.Buffer{},
	)
	if _, held := errors.AsType[*instance.HeldError](err); !held {
		t.Fatalf("runSetup = %v, want a HeldError", err)
	}
	if _, accountErr := openTestStore(t, dataDir).Account(); !errors.Is(accountErr, credstore.ErrUnclaimed) {
		t.Errorf("the store was written while the daemon held the directory: %v", accountErr)
	}
}

func TestSetupRefusesHalfReplacedData(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, update.MixedName), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := claimDataDir(t.Context(), dataDir, "admin", "a long enough passphrase", setupcode.UpdatesOff)
	if !errors.Is(err, update.ErrStateMixed) {
		t.Fatalf("claimDataDir = %v, want ErrStateMixed", err)
	}
	if entries, readErr := os.ReadDir(dataDir); readErr != nil || len(entries) != 1 {
		t.Errorf("the refused setup left %v in the data directory (%v)", entries, readErr)
	}
}

// cutOffUpdate leaves beside dataDir what an update that lost power leaves: the
// record of the attempt, with the data itself whole.
func cutOffUpdate(t *testing.T, dataDir string) {
	t.Helper()
	staging := filepath.Join(filepath.Dir(dataDir), ".stem-update-TEST")
	if err := os.Mkdir(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(staging, "attempt.json"),
		[]byte(`{"from":"0.54.0","to":"0.55.0"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
}

// Finishing a cut-off update can put the older state back, over what a command
// did in the meantime.
func TestCommandsRefuseAnUnfinishedUpdate(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STEM_DATA_DIR", dataDir)
	cutOffUpdate(t, dataDir)

	for name, command := range map[string]func() error{
		"setup": func() error {
			return claimDataDir(t.Context(), dataDir, "admin", "a long enough passphrase", setupcode.UpdatesOff)
		},
		"license": func() error { return licenseOffline(licenseCmdFlags{trial: true}) },
	} {
		if err := command(); !errors.Is(err, updatepolicy.ErrUnfinished) {
			t.Errorf("%s = %v, want ErrUnfinished", name, err)
		}
	}
	if entries, err := os.ReadDir(dataDir); err != nil || len(entries) != 0 {
		t.Errorf("the refused commands left %v in the data directory (%v)", entries, err)
	}
}

func TestLicenseIsNotChangedUnderADaemon(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dataDir)
	lock, err := instance.Acquire(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })
	if err = licenseOffline(licenseCmdFlags{trial: true}); err == nil {
		t.Error("the license was changed while a daemon held the data directory")
	} else if _, held := errors.AsType[*instance.HeldError](err); !held {
		t.Errorf("licenseOffline = %v, want a HeldError", err)
	}
}
