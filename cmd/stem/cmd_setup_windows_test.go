// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/securedir/securedirtest"

	"github.com/MustardSeedNetworks/stem/internal/help"
)

// The help tells an administrator how to set the password from a file. That line,
// typed into Windows PowerShell as it stands, has to store the password the file
// holds: PowerShell's own pipe would turn "ñ" into "?" and say that all is well.
func TestSetupReadsThePasswordFileAsTheHelpSays(t *testing.T) {
	dataDir := privateDir(t)
	commands := help.GetAllCommands()
	var text bytes.Buffer
	help.DisplayCommandTo(&text, commands[setupCommandName])
	line := regexp.MustCompile(`cmd /c "[^"]*"`).FindString(text.String())
	if line == "" {
		t.Fatalf("the help has no command that reads a file:\n%s", text.String())
	}

	const plaintext = "contraseña-für-kettle-orbit-42"
	dir := t.TempDir()
	file := regexp.MustCompile(` < (\S+)"`).FindStringSubmatch(line)[1]
	if err := os.WriteFile(filepath.Join(dir, file), []byte(plaintext+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, testBinary(t), filepath.Join(dir, "stem.exe"))

	cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", line)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), reexecMainEnv+"=1", "STEM_DATA_DIR="+dataDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", line, err, out)
	}

	account, err := openTestStore(t, dataDir).Account()
	if err != nil {
		t.Fatal(err)
	}
	if ok, verifyErr := password.Verify(account.PasswordHash, plaintext); verifyErr != nil || !ok {
		t.Errorf("the stored password is not the one in the file (%v)", verifyErr)
	}
}

// The installed service's directory is closed to a user who is no administrator, who
// still sets up a directory of their own.
func TestWindowsService_AUserSetsUpTheirOwnDirectory(t *testing.T) {
	securedirtest.WithoutAdministratorsRights(t, func() string {
		programData := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
		t.Cleanup(func() { _ = os.RemoveAll(programData) })
		if err := os.Mkdir(programData, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := securedir.Ensure(filepath.Join(programData, "stem"), securedir.Options{}); err != nil {
			t.Fatal(err)
		}
		return programData
	}, func(programData string) {
		if _, err := os.ReadDir(filepath.Join(programData, "stem")); err == nil {
			t.Fatal("the user can read the service's directory, so this proves nothing")
		}
		// The folder for the tests' files can be below one for administrators only.
		cache, err := os.UserCacheDir()
		if err != nil {
			t.Fatal(err)
		}
		parent, err := os.MkdirTemp(cache, "stem-test-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(parent) })
		own := filepath.Join(parent, "own")
		t.Setenv("ProgramData", programData)
		t.Setenv("STEM_DATA_DIR", own)
		var stdout, stderr bytes.Buffer
		err = setupCmd([]string{"--password-stdin"}, strings.NewReader(setupTestPassword), &stdout, &stderr)
		if err != nil {
			t.Fatalf("setup: %v (%s)", err, &stderr)
		}
		if claimed, readErr := openTestStore(t, own).Claimed(); readErr != nil || !claimed {
			t.Errorf("an account in the user's own directory: %v, %v", claimed, readErr)
		}
	})
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
}
