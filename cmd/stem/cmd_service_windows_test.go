// SPDX-License-Identifier: BUSL-1.1

//go:build windows

package main

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/MustardSeedNetworks/foundation/pkg/securedir"
	"github.com/MustardSeedNetworks/foundation/pkg/setupcode"
	"github.com/MustardSeedNetworks/foundation/pkg/winservice"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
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

// An administrator's console running `stem setup`, the recovery stem itself
// prints, must leave files the LocalSystem service accepts at start (#2377).
func TestWindowsServiceSetupFromAnAdminConsoleKeepsTheServiceStartable(t *testing.T) {
	requireElevated(t)
	programData := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(programData) })
	if err := securedir.Ensure(programData, dataDirOptions()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ProgramData", programData)
	t.Setenv("STEM_DATA_DIR", "")
	dir := daemonconn.ServiceDataDir()
	if err := ensureDataDir(dir); err != nil {
		t.Fatal(err)
	}

	opts := setupOptions{username: setupcode.DefaultUsername, generate: true}
	if err := runSetup(t.Context(), opts, dir, nil, io.Discard); err != nil {
		t.Fatalf("runSetup = %v", err)
	}

	if err := securedir.Verify(dir, dataDirOptions()); err != nil {
		t.Errorf("the service's start check refuses the tree: %v", err)
	}
	for _, name := range []string{"credential.key", "credentials.sealed"} {
		assertServiceOnlyACL(t, filepath.Join(dir, "auth", name))
	}
}

var sddlACE = regexp.MustCompile(`\(([^;]*);[^;]*;[^;]*;[^;]*;[^;]*;([^)]*)\)`)

// assertServiceOnlyACL requires an owner of Administrators or SYSTEM and a
// protected DACL that allows SYSTEM and Administrators and no one else.
func assertServiceOnlyACL(t *testing.T, path string) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("read the security of %s: %v", path, err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatalf("read the owner of %s: %v", path, err)
	}
	if o := owner.String(); o != "S-1-5-32-544" && o != "S-1-5-18" {
		t.Errorf("%s owner = %s, want Administrators or SYSTEM", path, o)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatalf("read the control of %s: %v", path, err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("%s DACL inherits; want it protected", path)
	}
	sddl := sd.String()
	_, dacl, found := strings.Cut(sddl, "D:")
	if !found {
		t.Fatalf("%s has no DACL (%s)", path, sddl)
	}
	var grantees []string
	for _, ace := range sddlACE.FindAllStringSubmatch(dacl, -1) {
		if ace[1] != "A" {
			t.Errorf("%s has a %q ACE; want allow entries only (%s)", path, ace[1], sddl)
		}
		grantees = append(grantees, ace[2])
	}
	slices.Sort(grantees)
	if want := []string{"BA", "SY"}; !slices.Equal(grantees, want) {
		t.Errorf("%s grants %v, want %v (%s)", path, grantees, want, sddl)
	}
}
