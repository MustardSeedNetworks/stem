// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

// InterfacesForTest is testInterfaces for the external test package.
func InterfacesForTest(t testing.TB) ifapproval.Store {
	t.Helper()
	return testInterfaces(t)
}

// BreakSetupCodes leaves s with a setup-code manager whose directory is a
// file, so the next code it issues cannot be written.
func (s *Server) BreakSetupCodes(t *testing.T) {
	t.Helper()
	trust, err := auth.Trust(s.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "setup")
	codes, err := setupcode.New(dir, setupcode.DefaultTTL, setupcode.Options{Trust: trust, FileName: ""})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.setupCodes = codes
}
