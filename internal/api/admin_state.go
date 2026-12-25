// SPDX-License-Identifier: BUSL-1.1

package api

// The administrator account outlives the process (#1282): the password hash,
// the TOTP secret, the passkeys and their user handle live in roots'
// credstore, an encrypted file under <datadir>/auth. Nothing configures it
// from the environment. A fresh install comes up unclaimed and is claimed
// either in the browser, with the one-time setup code the daemon writes to
// <datadir>/setup, or headless with `stem setup` while the daemon is stopped.

import (
	"errors"
	"fmt"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// newAuthManager is the manager over store. An account in it is the administrator;
// an empty store is an unclaimed daemon, offered for setup as
// setupcode.DefaultUsername.
func newAuthManager(paths auth.Paths, store *credstore.Store) (*auth.Manager, error) {
	_, accountErr := store.Account()
	switch {
	case accountErr == nil:
		logging.Info("administrator credential loaded", "event", "auth.credential.source", "source", "store")
	case errors.Is(accountErr, credstore.ErrUnclaimed):
		logging.Warn("no administrator account yet; set it up in the web UI with the setup code, or stop the "+
			"service and run `stem setup`", "event", "auth.credential.source", "source", "unclaimed",
			"setup_dir", paths.Setup)
	default:
		return nil, fmt.Errorf("credential store: %w", accountErr)
	}
	return auth.NewManagerFromStore(store, setupcode.DefaultUsername)
}
