// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/password"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// newTestServer creates a test server with automatic cleanup.
// This helper ensures that all servers created in tests are properly
// shut down to prevent goroutine leaks.
func newTestServer(t testing.TB) *Server {
	t.Helper()
	testDataDir(t)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer() error: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	// Entitlement is a test input: install a Professional trial so these tests
	// exercise handler behaviour rather than whatever activation state the
	// developer's ~/.config/stem happens to hold.
	mgr, mgrErr := license.LoadFromDir(t.TempDir())
	if mgrErr != nil {
		t.Fatalf("LoadFromDir() error: %v", mgrErr)
	}
	if result := mgr.StartTrial(); !result.Success {
		t.Fatalf("StartTrial() failed: %s", result.Message)
	}
	s.licenseManager = mgr
	// So is the platform: the main CI job builds with CGO_ENABLED=0, and the
	// dataplane gate has its own tests.
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	return s
}

// testDataDir gives the test its own data directory, unless it has already
// chosen one, and returns it.
func testDataDir(t testing.TB) string {
	t.Helper()
	dir := os.Getenv("STEM_DATA_DIR")
	if dir == "" || strings.HasPrefix(filepath.Base(dir), testMainDataDirPrefix) {
		dir = t.TempDir()
		t.Setenv("STEM_DATA_DIR", dir)
	}
	return dir
}

// UnclaimedDataDirForTest gives the test a fresh, unclaimed data directory.
func UnclaimedDataDirForTest(t testing.TB) string {
	t.Helper()
	return testDataDir(t)
}

// SeedAdminForTest claims the test's data directory (see testDataDir) for
// username, as `stem setup` would, without the password policy: tests use
// short passwords for speed. A server built afterwards loads the account.
func SeedAdminForTest(t testing.TB, username, plaintext string) {
	t.Helper()
	dataDir := testDataDir(t)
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
	hash, err := password.Hash(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Update(func(a *credstore.Account) error {
		a.Username, a.PasswordHash = username, hash
		return nil
	}); err != nil {
		t.Fatalf("seed the administrator: %v", err)
	}
}

// testInterfaces is an approvals file the test owns, approving the names the
// run fixtures use and every interface this host has, so a test of run
// behaviour is not a test of the approval gate. Gate tests start from
// noInterfacesApproved instead.
func testInterfaces(t testing.TB) ifapproval.Store {
	t.Helper()
	store := noInterfacesApproved(t)
	names := []string{"lo", "lo0", "eth0"}
	if detected, err := netif.DetectInterfaces(); err == nil {
		for _, iface := range detected {
			names = append(names, iface.Name)
		}
	}
	for _, name := range names {
		if _, err := store.Approve(t.Context(), name); err != nil {
			t.Fatalf("approve %s: %v", name, err)
		}
	}
	return store
}

// noInterfacesApproved is an empty approvals file the test owns.
func noInterfacesApproved(t testing.TB) ifapproval.Store {
	t.Helper()
	return ifapproval.Own(filepath.Join(t.TempDir(), ifapproval.FileName))
}
