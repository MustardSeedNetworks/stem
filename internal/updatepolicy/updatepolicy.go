// SPDX-License-Identifier: BUSL-1.1

// Package updatepolicy is stem's half of the in-place update (ADR-0012): the
// names its packages, services and install paths use. The mechanism lives in
// roots pkg/update; the daemon's checker and the update verb both read
// this one Product so they cannot disagree about what they update.
package updatepolicy

import (
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
)

// Product is stem's update policy.
func Product() update.Product {
	return update.Product{
		Name:           "stem",
		Repository:     "MustardSeedNetworks/stem",
		LaunchdLabel:   "com.stem",
		DarwinBinary:   "/usr/local/stem/stem",
		WindowsService: "Stem",
		// An older token file would bring revoked tokens back. The macOS package
		// logs inside the data directory, and what the failed version wrote there
		// says why it was undone.
		KeepOnRollback: []string{apitoken.DirName, "logs"},
	}
}
