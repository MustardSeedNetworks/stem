// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"os"
	"path/filepath"
	"testing"
)

// Named TestStore_ so the Windows CI job, which runs only those here, runs it.
func TestStore_ServiceDataDirIsMatchedByIdentity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	service := filepath.Join(root, "stem")
	other := filepath.Join(root, "other")
	for _, dir := range []string{service, other} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(service, link); err != nil {
		t.Logf("no symlink (%v); the link case is skipped", err)
		link = ""
	}

	tests := []struct {
		name, dataDir, serviceDir string
		want                      bool
	}{
		{"same path", service, service, true},
		{"another spelling", filepath.Join(service, ".", "..", "stem") + string(filepath.Separator), service, true},
		{"a link to it", link, service, true},
		{"another directory", other, service, false},
		{"missing data directory", filepath.Join(root, "absent"), service, false},
		{"no service directory", service, filepath.Join(root, "absent"), false},
		{"service directory not created yet", filepath.Join(root, "absent"), filepath.Join(root, "absent"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.dataDir == "" {
				t.Skip("needs a symlink")
			}
			if got := isServiceDataDir(tt.dataDir, tt.serviceDir); got != tt.want {
				t.Errorf("isServiceDataDir(%q, %q) = %v, want %v", tt.dataDir, tt.serviceDir, got, tt.want)
			}
		})
	}
}
