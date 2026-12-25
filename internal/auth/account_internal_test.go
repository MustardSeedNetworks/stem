// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func linkTo(t *testing.T, target string) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("needs a symlink: %v", err)
	}
	return link
}

// Named TestStore_ so the Windows CI job, which runs only those here, runs it.
func TestStore_ServiceDataDirIsMatchedByIdentity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	service, absent := filepath.Join(root, "stem"), filepath.Join(root, "absent")
	other := filepath.Join(root, "other")
	for _, dir := range []string{service, other} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name, dataDir, serviceDir string
		want                      bool
	}{
		{"same path", service, service, true},
		{"another spelling", filepath.Join(service, ".", "..", "stem") + string(filepath.Separator), service, true},
		{"a link to it", linkTo(t, service), service, true},
		{"another directory", other, service, false},
		{"missing data directory", absent, service, false},
		{"no service directory", service, absent, false},
		{"not created yet, through a link", filepath.Join(linkTo(t, root), "absent"), absent, true},
		{"a link that leads nowhere", linkTo(t, filepath.Join(root, "gone")), service, true},
		{"service directory not created yet", absent, absent, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			packaged := filepath.Join(root, "packaged")
			for _, dirs := range [][]string{{tt.serviceDir, packaged}, {packaged, tt.serviceDir}} {
				if got := isServiceDataDir(tt.dataDir, func() ([]string, error) { return dirs, nil }); got != tt.want {
					t.Errorf("isServiceDataDir(%q, %q) = %v, want %v", tt.dataDir, dirs, got, tt.want)
				}
			}
		})
	}
}

// When it cannot tell, a directory is the service's, except for a caller who may not
// see the service's at all.
func TestStore_ServiceDataDirThatCannotBeRead(t *testing.T) {
	t.Parallel()
	own := t.TempDir()
	if !isServiceDataDir(own, func() ([]string, error) { return nil, errors.New("not readable") }) {
		t.Error("without the service's settings a directory counts as the caller's own")
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // a mode hides nothing there
	}
	hidden := filepath.Join(t.TempDir(), "hidden")
	if err := os.Mkdir(hidden, 0); err != nil {
		t.Fatal(err)
	}
	if isServiceDataDir(own, func() ([]string, error) { return []string{filepath.Join(hidden, "stem")}, nil }) {
		t.Error("a directory of the service that the caller may not see makes the caller's own the service's")
	}
}
