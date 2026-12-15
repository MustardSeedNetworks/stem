// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

// InterfacesForTest is testInterfaces for the external test package.
func InterfacesForTest(t testing.TB) ifapproval.Store {
	t.Helper()
	return testInterfaces(t)
}
