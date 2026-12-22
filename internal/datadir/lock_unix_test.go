// SPDX-License-Identifier: BUSL-1.1

//go:build unix

package datadir_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/instance"

	"github.com/MustardSeedNetworks/stem/internal/datadir"
)

const serviceUID = 1000

func uidOf(t *testing.T, path string) uint32 {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("no owner for %s", path)
	}
	return stat.Uid
}

func TestAcquireHoldsTheLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lock, err := datadir.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = datadir.Acquire(dir); err == nil {
		t.Error("a second Acquire succeeded while the lock was held")
	}
	if err = lock.Release(); err != nil {
		t.Fatal(err)
	}
}

// Needs root, which CI's test jobs are not: run it in a container or as root
// of a user namespace.
func TestAcquireAsRootLeavesTheServicesFiles(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, dir, lock string)
		want  uint32
	}{
		{"a lock it creates", func(*testing.T, string, string) {}, serviceUID},
		{"a lock an earlier root command left", func(t *testing.T, _, lock string) {
			if err := os.WriteFile(lock, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, serviceUID},
		{"root's file linked under the lock's name", func(t *testing.T, dir, lock string) {
			victim := filepath.Join(filepath.Dir(dir), "victim")
			if err := os.WriteFile(victim, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(victim, lock); err != nil {
				t.Fatal(err)
			}
		}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "stem")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chown(dir, serviceUID, serviceUID); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, instance.LockFileName)
			tt.setup(t, dir, path)

			lock, err := datadir.Acquire(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = lock.Release() })
			if got := uidOf(t, path); got != tt.want {
				t.Errorf("the lock belongs to uid %d, want %d", got, tt.want)
			}
		})
	}
}
