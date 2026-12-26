// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/hostservice"
)

// Only the job in com.stem.plist is held to the package's data directory, and only
// when it starts the daemon.
func TestTheLaunchdJobKeepsToThePackagesDataDirectory(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	t.Setenv("XPC_SERVICE_NAME", "com.stem")
	if err := checkServiceDataDir([]string{"web"}); !errors.Is(err, hostservice.ErrMovedData) {
		t.Errorf("the job in another directory: %v, want ErrMovedData", err)
	}
	if err := checkServiceDataDir([]string{"status"}); err != nil {
		t.Errorf("another command: %v", err)
	}
	t.Setenv("STEM_DATA_DIR", "/usr/local/stem")
	if err := checkServiceDataDir([]string{"web"}); err != nil {
		t.Errorf("the job in the package's directory: %v", err)
	}
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	t.Setenv("XPC_SERVICE_NAME", "0")
	if err := checkServiceDataDir([]string{"web"}); err != nil {
		t.Errorf("a daemon run by hand: %v", err)
	}
}
