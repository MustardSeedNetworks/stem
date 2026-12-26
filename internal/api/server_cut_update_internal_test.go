// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/instance"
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
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { return e.Name() == instance.LockFileName })
	if err != nil || len(entries) != 1 {
		t.Errorf("the refused start left %v in the data directory (%v)", entries, err)
	}
}

// An updater makes CheckState refuse before it looks for a holder of the lock. So a
// daemon that asked before it had the lock could open data that are being replaced.
func TestTheDaemonTakesTheLockBeforeItReadsTheData(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	lock, err := instance.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	if err = os.WriteFile(filepath.Join(dir, update.MixedName), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if _, held := errors.AsType[*instance.HeldError](err); !held {
		t.Errorf("NewServer = %v, want the lock to be asked for first", err)
	}
}
