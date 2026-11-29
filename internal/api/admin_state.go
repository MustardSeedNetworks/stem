// SPDX-License-Identifier: BUSL-1.1

package api

// The administrator account outlives the process (#1282): the password hash,
// the TOTP secret, the passkeys and their user handle live in foundation's
// credstore, an encrypted file under <datadir>/auth. Nothing configures it
// from the environment. A fresh install comes up unclaimed and is claimed
// either in the browser, with the one-time setup code the daemon writes to
// <datadir>/setup, or headless with `stem setup` while the daemon is stopped.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// legacyCredentialFile held only a username and a password hash, and never a
// second factor. It is not read: an install that has one comes up unclaimed
// and is set up again (foundation ADR 0005).
const legacyCredentialFile = "credentials.json"

// newAuthManager opens the credential store under dataDir. An account in it is
// the administrator; an empty store is an unclaimed daemon, offered for setup
// as auth.FirstRunUsername.
func newAuthManager(dataDir string, paths auth.Paths, store *credstore.Store) (*auth.Manager, error) {
	secret := os.Getenv("STEM_JWT_SECRET")
	_, accountErr := store.Account()
	switch {
	case accountErr == nil:
		logging.Info("administrator credential loaded", "event", "auth.credential.source", "source", "store")
	case errors.Is(accountErr, credstore.ErrUnclaimed):
		legacy := filepath.Join(dataDir, legacyCredentialFile)
		if _, statErr := os.Stat(legacy); statErr == nil {
			logging.Warn("an old credentials.json is present and is not read; set the password again",
				"event", "auth.credential.legacy_file", "path", legacy)
		}
		logging.Warn("no administrator account yet; set it up in the web UI with the setup code, or stop the "+
			"service and run `stem setup`", "event", "auth.credential.source", "source", "unclaimed",
			"setup_dir", paths.Setup)
	default:
		return nil, fmt.Errorf("credential store: %w", accountErr)
	}
	return auth.NewManagerFromStore(secret, defaultAuthSessionTimeout, store, auth.FirstRunUsername)
}

// removeLegacyCredential deletes the old credentials.json once the store holds
// the account, so a superseded hash is not left on disk.
func (s *Server) removeLegacyCredential() {
	legacy := filepath.Join(s.dataDir, legacyCredentialFile)
	if err := os.Remove(legacy); err != nil && !errors.Is(err, os.ErrNotExist) {
		logging.Warn("could not remove the old credentials.json", "path", legacy, "error", err)
	}
}
