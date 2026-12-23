// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"
)

// A data directory that an update was replacing when the power went lacks
// entries. Started on it, the daemon would set itself up as new.
func TestTheDaemonDoesNotStartOnHalfReplacedData(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, update.MixedName), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t)); !errors.Is(err, update.ErrStateMixed) {
		t.Fatalf("NewServer = %v, want ErrStateMixed", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("the refused start left %v in the data directory (%v)", entries, err)
	}
}
