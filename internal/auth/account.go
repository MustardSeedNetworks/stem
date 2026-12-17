// SPDX-License-Identifier: BUSL-1.1

package auth

// Where the administrator account and its one-time codes live, and the one
// write that claims an unclaimed daemon. The web setup page and `stem setup`
// both go through Claim, so the password policy and the refusal to overwrite
// a claimed account cannot drift apart.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/password"
	"github.com/MustardSeedNetworks/foundation/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

// ErrAlreadyClaimed is returned by a claim on a daemon that already has an
// administrator. Recovery, not setup, replaces a forgotten password.
var ErrAlreadyClaimed = errors.New("the administrator account is already set up")

// Paths is the layout under the data directory. Each directory belongs to one
// foundation package alone, because securedir judges everything inside a
// directory it checks.
type Paths struct {
	// Store holds the sealed account (foundation credstore).
	Store string
	// Setup holds the first-run setup code (foundation setupcode).
	Setup string
	// Recovery holds the recovery trigger and token (foundation recovery).
	Recovery string
}

// PathsFor returns the layout under dataDir, made absolute because the
// operator is shown these paths and the default data directory is the
// service's working directory.
func PathsFor(dataDir string) (Paths, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return Paths{}, fmt.Errorf("resolve the data directory %q: %w", dataDir, err)
	}
	return Paths{
		Store:    filepath.Join(abs, "auth"),
		Setup:    filepath.Join(abs, "setup"),
		Recovery: filepath.Join(abs, "recovery"),
	}, nil
}

// Trust is the securedir trust for the private directories under dataDir,
// shared by the daemon and `stem setup`. The installed service's data
// directory gets the service's trust whoever writes it: on Windows that is
// SYSTEM and Administrators alone, all the LocalSystem service accepts at
// start, so an administrator's console must not add its own account (#2377).
// Any other directory trusts the identity this process runs as.
func Trust(dataDir string) (securedir.Options, error) {
	if isServiceDataDir(dataDir, daemonconn.PackagedDataDir()) {
		return securedir.Options{}, nil
	}
	trust, err := credstore.ProcessTrust()
	if err != nil {
		return securedir.Options{}, fmt.Errorf("resolve the process identity: %w", err)
	}
	return trust, nil
}

// isServiceDataDir reports whether dataDir is serviceDir. It compares the
// directories themselves, so case, 8.3 names and links all resolve; a
// directory that cannot be read is not the service's.
func isServiceDataDir(dataDir, serviceDir string) bool {
	got, err := os.Stat(dataDir)
	if err != nil {
		return false
	}
	want, err := os.Stat(serviceDir)
	if err != nil {
		return false
	}
	return os.SameFile(got, want)
}

// OpenStore opens the credential store at paths.Store. A store that exists
// but cannot be used is an error, never an unclaimed daemon: that would hand
// the daemon to whoever reaches the setup page first.
func OpenStore(paths Paths, trust securedir.Options) (*credstore.Store, error) {
	store, err := credstore.Open(paths.Store, credstore.Options{Trust: trust})
	if err != nil {
		return nil, fmt.Errorf("open the credential store: %w", err)
	}
	return store, nil
}

// Claim creates the administrator account on an unclaimed store, for
// `stem setup`. The running daemon claims through [Manager.Claim] instead, so
// its working copy follows.
func Claim(ctx context.Context, store *credstore.Store, username, plaintext string) error {
	if err := credstore.ValidateUsername(username); err != nil {
		return err
	}
	if _, err := CheckNewPassword(ctx, plaintext, username); err != nil {
		return err
	}
	hash, err := password.Hash(plaintext)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPasswordHashFailed, err)
	}
	if err = store.Update(claimChange(username, hash)); err != nil {
		return fmt.Errorf("store the administrator account: %w", err)
	}
	return nil
}

// claimChange is the claim itself: it refuses a claimed account rather than
// replacing it.
func claimChange(username, passwordHash string) func(*credstore.Account) error {
	return func(a *credstore.Account) error {
		if a.PasswordHash != "" {
			return ErrAlreadyClaimed
		}
		a.Username, a.PasswordHash = username, passwordHash
		return nil
	}
}
