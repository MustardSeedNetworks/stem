// SPDX-License-Identifier: BUSL-1.1

//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

// macHost is a folder that stands in for a Mac's file system. The scripts of
// deploy/macos run in it as copies that name only paths below it, and every
// command that would reach the host itself is a stand-in, also where a script sets
// its own PATH.
type macHost struct {
	root, install string
}

// hostReach finds a path of the host, a PATH without the stand-ins and a command
// that is named by its path, in a script where the folder's own name is cut out.
var hostReach = regexp.MustCompile(
	`(?m)(^|[^\w.}*])/(usr/local|Library|Applications|System|Users|var|etc|opt|private|tmp)\b.*` +
		`|PATH=["']?[/$].*|(^|[\s(])/(usr/)?s?bin/\w.*`)

func newMacHost(t *testing.T) macHost {
	t.Helper()
	root := t.TempDir()
	h := macHost{root: root, install: filepath.Join(root, "usr/local/stem")}
	for _, dir := range []string{"bin", "scripts/launchd", "usr/local/bin", "Library/LaunchDaemons", "Applications"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(h.install, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"uname":     "echo Darwin",
		"launchctl": "exit 0",
		"pkgutil":   "exit 0",
		"pkill":     "exit 0",
		"sleep":     "exit 0",
		"security":  "exit 0",
		// The purge passes over a folder it cannot look into.
		"stat": "exit 1",
		// The service runs, and no update does.
		"pgrep": `case "$*" in *" web"*) exit 0 ;; *) exit 1 ;; esac`,
		// Only root can give a file to root.
		"install": `while [ $# -gt 2 ]; do shift; done; cp "$1" "$2"`,
	} {
		h.program(t, filepath.Join("bin", name), body)
	}
	h.put(t, "Library/LaunchDaemons/com.stem.plist", "", 0o600)
	h.installStem(t, "installed")
	return h
}

func (h macHost) put(t *testing.T, name, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.root, name), []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func (h macHost) program(t *testing.T, name, body string) {
	t.Helper()
	h.put(t, name, "#!/bin/sh\n"+body+"\n", 0o700)
}

// installStem puts a stand-in for stem in place. It fails when a script has it
// change the license.
func (h macHost) installStem(t *testing.T, version string) {
	t.Helper()
	h.program(t, "usr/local/stem/stem",
		`case "$1" in license) echo "a script changes the license" >&2; exit 1 ;; version) echo `+version+` ;; esac`)
}

// place copies the script from into the folder, and refuses one that would reach this
// host.
func (h macHost) place(t *testing.T, from, name string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("../../deploy", from))
	if err != nil {
		t.Fatal(err)
	}
	inRoot := strings.NewReplacer(
		"/usr/local", h.root+"/usr/local", "/Library", h.root+"/Library", "/Applications", h.root+"/Applications",
		"/var/db", h.root+"/var/db", "export PATH=", "export PATH="+filepath.Join(h.root, "bin")+":", "$EUID", "0",
	).Replace(string(body))
	if left := hostReach.FindString(strings.ReplaceAll(inRoot, h.root+"/", "")); left != "" {
		t.Fatalf("%s would reach this host, so it was not run: %q", from, left)
	}
	h.put(t, "scripts/"+name, inRoot, 0o700)
}

func (h macHost) run(t *testing.T, script string, args ...string) {
	t.Helper()
	if out, err := h.try(t, script, args...); err != nil {
		t.Fatalf("%s %v: %v\n%s", script, args, err, out)
	}
}

// try is run for a script that may fail.
func (h macHost) try(t *testing.T, script string, args ...string) (string, error) {
	t.Helper()
	h.place(t, "launchd/launchd-jobs.sh", "launchd/launchd-jobs.sh")
	h.place(t, "macos/"+script, script)
	args = append([]string{filepath.Join(h.root, "scripts", script)}, args...)
	cmd := exec.CommandContext(t.Context(), "bash", args...)
	cmd.Env = []string{"PATH=" + filepath.Join(h.root, "bin") + ":/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "changes the license") {
		t.Fatalf("%v changes the license:\n%s", args, out)
	}
	return string(out), err
}

func (h macHost) requireGone(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(h.root, name)); !os.IsNotExist(err) {
		t.Fatalf("%s is still there: %v", name, err)
	}
}

// On macOS a removed trial stays used through an update and an uninstall, and only
// --purge deletes the record.
func TestMacOSScriptsKeepTheRecordOfARemovedTrial(t *testing.T) {
	h := newMacHost(t)
	issuer := licensetest.NewIssuer(t)
	mgr := issuer.Manager(t, h.install)
	if res := mgr.StartTrial(); !res.Success {
		t.Fatal(res.Message)
	}
	if err := mgr.Deactivate(); err != nil {
		t.Fatal(err)
	}
	requireUsed := func(when string) {
		t.Helper()
		if issuer.Manager(t, h.install).TrialAvailable() {
			t.Fatalf("%s: a trial is offered again", when)
		}
	}

	h.program(t, "newer", "echo newer")
	h.run(t, "upgrade.sh", filepath.Join(h.root, "newer"))
	got, err := os.ReadFile(filepath.Join(h.install, "stem"))
	if err != nil || !strings.Contains(string(got), "newer") {
		t.Fatalf("the program was not updated: %q, %v", got, err)
	}
	requireUsed("updated")

	h.run(t, "uninstall.sh")
	h.requireGone(t, "usr/local/stem/stem")
	requireUsed("uninstalled")

	h.installStem(t, "installed again")
	// What roots keeps when a key is entered over a license a newer version saved.
	if err = os.WriteFile(filepath.Join(h.install, license.FileName+".unread-x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.run(t, "uninstall.sh", "--purge")
	h.requireGone(t, "usr/local/stem")
}

// A license that cannot be removed holds up neither an uninstall nor a purge.
func TestMacOSUninstallGoesOnWithALicenseThatCannotBeRemoved(t *testing.T) {
	h := newMacHost(t)
	if err := os.Mkdir(filepath.Join(h.install, license.FileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := licensetest.NewIssuer(t).Manager(t, h.install).Deactivate(); err == nil {
		t.Fatal("the license could be removed, so this proves nothing")
	}

	h.run(t, "uninstall.sh")
	h.requireGone(t, "usr/local/stem/stem")
	if _, err := os.Stat(filepath.Join(h.install, license.FileName)); err != nil {
		t.Errorf("the uninstall touched the data: %v", err)
	}
	h.installStem(t, "installed again")
	h.run(t, "uninstall.sh", "--purge")
	h.requireGone(t, "usr/local/stem")
}

// When macOS does not say which certificates it has, the uninstall removes Stem, and
// fails with what is left to do.
func TestMacOSUninstallSaysWhenTheCertificateMayStillBeTrusted(t *testing.T) {
	for _, args := range [][]string{nil, {"--purge"}} {
		h := newMacHost(t)
		h.program(t, "bin/security", "exit 1")
		out, err := h.try(t, "uninstall.sh", args...)
		exit, failed := errors.AsType[*exec.ExitError](err)
		if !failed || exit.ExitCode() != 1 || !strings.Contains(out, "may still trust its certificate") ||
			!strings.Contains(out, "open Keychain Access") {
			t.Errorf("uninstall.sh %v = %v, want exit status 1 and what to do:\n%s", args, err, out)
		}
		h.requireGone(t, "usr/local/stem/stem")
	}
}
