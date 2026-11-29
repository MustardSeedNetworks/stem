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
	"path/filepath"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/password"
	"github.com/MustardSeedNetworks/foundation/pkg/securedir"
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

// Trust is the securedir trust for the identity this process runs as, shared
// by every private directory the daemon and `stem setup` open.
func Trust() (securedir.Options, error) {
	trust, err := credstore.ProcessTrust()
	if err != nil {
		return securedir.Options{}, fmt.Errorf("resolve the process identity: %w", err)
	}
	return trust, nil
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
	hash, err := PrepareClaim(ctx, username, plaintext, password.Hash)
	if err != nil {
		return err
	}
	if err = store.Update(claimChange(username, hash)); err != nil {
		return fmt.Errorf("store the administrator account: %w", err)
	}
	return nil
}

// PrepareClaim applies the password policy to plaintext and, only if it
// passes, hashes it with hash. The policy runs first so a rejected password
// never costs an Argon2id derivation.
func PrepareClaim(
	ctx context.Context,
	username, plaintext string,
	hash func(string) (string, error),
) (string, error) {
	if username == "" {
		return "", errors.New("a username is required")
	}
	if _, err := CheckNewPassword(ctx, plaintext, username); err != nil {
		return "", err
	}
	hashed, err := hash(plaintext)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPasswordHashFailed, err)
	}
	return hashed, nil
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
