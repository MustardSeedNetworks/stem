// SPDX-License-Identifier: BUSL-1.1

package license

import (
	"fmt"
	"path/filepath"

	fnd "github.com/MustardSeedNetworks/roots/pkg/license"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

// Load builds the license manager rooted in Stem's data directory, the same
// directory the daemon and the CLI both resolve with daemonconn.ServiceDataDir.
// The installed daemon runs as a service account and the operator's console as
// someone else, so a per-user location (the old ~/.config/stem) made
// `stem license` with no daemon running write a file the service never read.
// How the state on disk loaded is the manager's own answer: ask it for
// LoadStatus and, when that is not Usable, LoadError for the one reason to log.
//
// trust is who may own that directory: the daemon passes its own account,
// and a root CLI reading the service account's directory names that account
// too (cmd/stem readerTrust), or the state would load as unreadable.
func Load(trust securedir.Options) (*Manager, error) {
	return loadFrom(daemonconn.ServiceDataDir(), trust)
}

// LoadFromDir is Load rooted at configDir. Tests use it to keep activation
// state in a temp directory instead of the developer's real data directory.
func LoadFromDir(configDir string) (*Manager, error) {
	trust, err := auth.Trust(configDir)
	if err != nil {
		return nil, err
	}
	return loadFrom(configDir, trust)
}

func loadFrom(configDir string, trust securedir.Options) (*Manager, error) {
	abs, err := filepath.Abs(configDir)
	if err != nil {
		return nil, fmt.Errorf("resolve the license directory %q: %w", configDir, err)
	}
	return fnd.NewManagerWithDir(fnd.NewProductionVerifier(Policy()), Policy(), abs, trust)
}

// DefaultLicensePath returns the file Stem reads activation state from, so a
// message about an unusable license can name the file to replace.
func DefaultLicensePath() string {
	return filepath.Join(daemonconn.ServiceDataDir(), licenseFileName)
}
