// SPDX-License-Identifier: BUSL-1.1

//go:build windows

package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/ifpolicy"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	"github.com/MustardSeedNetworks/roots/pkg/winservice"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/support"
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

// privateDir is an empty directory that only administrators and SYSTEM can
// change. The temp directory is the test account's own, and Stem refuses a
// certificate or an approvals file from there.
func privateDir(t *testing.T) string {
	t.Helper()
	requireElevated(t)
	if err := securedir.OwnFilesAsAdministrators(); err != nil { // as main does
		t.Fatal(err)
	}
	dir := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := securedir.Ensure(dir, dataDirOptions()); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestWindowsServiceEnsureDataDirCreatesAPrivateDirectory(t *testing.T) {
	requireElevated(t)
	// Under ProgramData, whose parent ACL a SYSTEM service trusts; the temp
	// directory belongs to the runner's own account.
	dir := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := ensureDataDir(dir, dataDirOptions()); err != nil {
		t.Fatalf("ensureDataDir on a missing directory = %v", err)
	}
	if err := ensureDataDir(dir, dataDirOptions()); err != nil {
		t.Fatalf("ensureDataDir on the directory it created = %v", err)
	}
}

// An update is refused where the service would not start afterwards, so it has to
// look at every folder the service starts on, certificates kept elsewhere included.
func TestWindowsServiceFoldersAreTheOnesAnUpdateChecks(t *testing.T) {
	requireElevated(t)
	root := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	data := filepath.Join(root, "data")
	if err := securedir.Ensure(data, dataDirOptions()); err != nil {
		t.Fatal(err)
	}
	for name, setting := range map[string]string{
		"certificates in the data": "", "certificates elsewhere": filepath.Join(root, "certs"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("STEM_DATA_DIR", data)
			t.Setenv("STEM_TLS_CERTS_DIR", setting)
			cli, err := updateCLI(io.Discard)
			if err != nil {
				t.Fatalf("updateCLI: %v", err)
			}
			t.Chdir(t.TempDir()) // enterServiceDirs leaves it, which Windows needs to remove data
			if _, err = enterServiceDirs(); err != nil {
				t.Fatalf("enterServiceDirs: %v", err)
			}
			used := []string{daemonconn.ServiceDataDir(), api.CertLocator().Resolve().Dir}
			if !slices.Equal(cli.ServiceDirs, used) {
				t.Fatalf("the update looks at %v, the service uses %v", cli.ServiceDirs, used)
			}
		})
	}
}

// Every command an administrator's console runs against the stopped service's
// data directory must leave a tree the LocalSystem service accepts at start
// (#2377).
func TestWindowsServiceAdminCommandsKeepTheServiceStartable(t *testing.T) {
	requireElevated(t)
	createFilesAsTheUser(t)
	if err := securedir.OwnFilesAsAdministrators(); err != nil { // as main does
		t.Fatal(err)
	}
	programData := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(programData) })
	if err := securedir.Ensure(programData, dataDirOptions()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ProgramData", programData)
	t.Setenv("STEM_DATA_DIR", "")
	dir := daemonconn.ServiceDataDir()

	// setup comes first and creates the directory itself: an existing one is
	// left as it is, so a directory open to Users here would stay that way.
	steps := []struct {
		name string
		run  func() error
	}{
		{"setup", func() error {
			opts := setupOptions{
				username: setupcode.DefaultUsername, updates: setupcode.UpdatesOff, generate: true,
			}
			return runSetup(t.Context(), opts, dir, nil, io.Discard)
		}},
		{"license", func() error { return licenseCmd([]string{"--trial"}) }},
		{"update --mode", func() error { return updateCmd([]string{"--mode", "check"}) }},
		{"restore", func() error {
			var archive bytes.Buffer
			if _, err := support.Backup(dir, backupChecks(dir, io.Discard), &archive); err != nil {
				return err
			}
			_, err := support.Restore(&archive, dir, time.Now(), license.LoadFromDir)
			return err
		}},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			t.Fatalf("%s = %v", step.name, err)
		}
		if err := securedir.Verify(dir, dataDirOptions()); err != nil {
			t.Fatalf("the service's start check refuses the tree after %s: %v", step.name, err)
		}
	}

	// The check does catch the defect: the console's own trust, which these
	// commands used, writes a file the service refuses.
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	if len(trust.ExtraTrustedSIDs) == 0 {
		t.Skip("running as SYSTEM, which adds no account of its own")
	}
	if err = securedir.WriteFile(filepath.Join(dir, "console-owned"), nil, trust); err != nil {
		t.Fatal(err)
	}
	if err = securedir.Verify(dir, dataDirOptions()); err == nil {
		t.Error("the service's start check accepts a file that grants the console's account")
	}
}

// An administrator in Git Bash gives new files to their own account. Stem's own
// start changes that, so the service reads the approval they record there.
func TestWindowsServiceReadsAnApprovalMadeInGitBash(t *testing.T) {
	requireElevated(t)
	host, err := ifpolicy.HostInterfaces()
	if err != nil || len(host) == 0 {
		t.Fatalf("this host's interfaces: %v (%v)", host, err)
	}
	t.Setenv("ProgramData", privateDir(t))
	store := ifapproval.Installed()
	if err = securedir.Ensure(filepath.Dir(store.Path()), dataDirOptions()); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "made-by-the-shell")

	shell := exec.CommandContext(t.Context(), filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "sh.exe"),
		"-euc", `: > "$OTHER"; "$STEM" interface approve "$INTERFACE"`)
	shell.Env = append(os.Environ(), reexecMainEnv+"=1",
		"STEM="+filepath.ToSlash(testBinary(t)), "OTHER="+filepath.ToSlash(other), "INTERFACE="+host[0])
	out, err := shell.CombinedOutput()
	if err != nil {
		t.Fatalf("stem interface approve in Git Bash: %v\n%s", err, out)
	}

	account, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if owner := ownerOf(t, other); !owner.Equals(account.User.Sid) {
		t.Fatalf("Git Bash gave its own file to %s, so this proves nothing", owner)
	}
	if owner := ownerOf(t, store.Path()); !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		t.Errorf("the approvals file belongs to %s, want Administrators", owner)
	}
	if ok, readErr := store.IsApproved(host[0]); readErr != nil || !ok {
		t.Errorf("%s approved = %v, %v\n%s", host[0], ok, readErr, out)
	}
}

func ownerOf(t *testing.T, path string) *windows.SID {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatal(err)
	}
	return owner
}

// createFilesAsTheUser puts the process where some elevated shells (Git Bash)
// and the "object creator" policy put it: new files belong to the account, not
// to Administrators.
func createFilesAsTheUser(t *testing.T) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if err = setDefaultOwner(user.User.Sid); err != nil {
		t.Fatal(err)
	}
}

// setDefaultOwner sets the owner Windows gives the files this process creates.
func setDefaultOwner(owner *windows.SID) error {
	var token windows.Token
	if err := windows.OpenProcessToken(
		windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_ADJUST_DEFAULT, &token,
	); err != nil {
		return err
	}
	defer func() { _ = token.Close() }()

	info := struct{ Owner *windows.SID }{owner} // TOKEN_OWNER
	return windows.SetTokenInformation(
		token, windows.TokenOwner, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)),
	)
}
