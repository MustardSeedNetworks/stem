// SPDX-License-Identifier: BUSL-1.1

//go:build windows

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/MustardSeedNetworks/foundation/pkg/winservice"
)

func TestStemServiceRegistration(t *testing.T) {
	service, err := stemService()
	if err != nil {
		t.Fatalf("stemService = %v", err)
	}
	if service.Name != "Stem" {
		t.Errorf("Name = %q, want Stem", service.Name)
	}
	if want := []string{"service", "run"}; !slices.Equal(service.Args, want) {
		t.Errorf("Args = %v, want %v", service.Args, want)
	}
	if !strings.EqualFold(filepath.Base(service.InstallDir), "Stem") ||
		!strings.Contains(strings.ToLower(service.InstallDir), "program files") {
		t.Errorf("InstallDir = %q, want a Stem directory under Program Files", service.InstallDir)
	}
	if service.Account != "" {
		t.Errorf("Account = %q, want LocalSystem", service.Account)
	}
	want := winservice.Recovery{RestartDelay: 5 * time.Second, MaxRestarts: 2, ResetPeriod: time.Minute}
	if service.Recovery != want {
		t.Errorf("Recovery = %+v, want %+v", service.Recovery, want)
	}
}

// requireElevated skips a test that creates a private directory, which only an
// elevated token may do.
func requireElevated(t *testing.T) {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("needs an elevated token")
	}
}

func TestWindowsServiceEnsureDataDirCreatesAPrivateDirectory(t *testing.T) {
	requireElevated(t)
	// Under ProgramData, whose parent ACL a SYSTEM service trusts; the temp
	// directory belongs to the runner's own account.
	dir := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := ensureDataDir(dir); err != nil {
		t.Fatalf("ensureDataDir on a missing directory = %v", err)
	}
	if err := ensureDataDir(dir); err != nil {
		t.Fatalf("ensureDataDir on the directory it created = %v", err)
	}
}
