// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/password"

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
