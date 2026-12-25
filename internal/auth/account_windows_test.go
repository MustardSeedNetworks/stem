// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

// The service's own environment names a directory that no other process knows of.
func TestStore_TrustInTheDirectoryTheServiceWasMovedTo(t *testing.T) {
	dir := t.TempDir()
	trust, err := auth.Trust(dir)
	if err != nil || len(trust.ExtraTrustedSIDs) == 0 {
		t.Fatalf("Trust() = %v, %v before the service was moved here, so this proves nothing", trust, err)
	}
	path := `SYSTEM\CurrentControlSet\Services\` + daemonconn.WindowsServiceName
	key, existed, err := registry.CreateKey(registry.LOCAL_MACHINE, path, registry.SET_VALUE)
	if err != nil {
		t.Skipf("needs an administrator: %v", err)
	}
	if existed {
		_ = key.Close()
		t.Skip("Stem is installed here")
	}
	t.Cleanup(func() {
		if deleteErr := registry.DeleteKey(registry.LOCAL_MACHINE, path); deleteErr != nil {
			t.Error(deleteErr)
		}
	})
	err = errors.Join(key.SetStringsValue("Environment", []string{"STEM_DATA_DIR=" + dir}), key.Close())
	if err != nil {
		t.Fatal(err)
	}
	if trust, err = auth.Trust(dir); err != nil || len(trust.ExtraTrustedSIDs) != 0 {
		t.Errorf("Trust() = %v, %v; want only what the service trusts", trust, err)
	}
}
