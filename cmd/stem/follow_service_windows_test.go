// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

const runMainEnv = "STEM_TEST_RUN_MAIN"

// The program itself, started by an administrator who names no directory, works in
// the one that the service's own settings name.
func TestWindowsService_CommandsWorkWhereTheServiceDoes(t *testing.T) {
	if args, child := os.LookupEnv(runMainEnv); child {
		os.Args = append([]string{"stem"}, strings.Split(args, " ")...)
		main()
		return
	}
	moved := filepath.Join(os.Getenv("ProgramData"), "stem-test-"+filepath.Base(t.TempDir()))
	t.Cleanup(func() { _ = os.RemoveAll(moved) })
	if err := securedir.Ensure(moved, securedir.Options{}); err != nil {
		t.Skipf("needs an administrator: %v", err)
	}
	moveService(t, moved)
	for _, command := range []string{"setup --password-stdin", "backup -o " + filepath.Join(t.TempDir(), "state.tar.gz"), "logs", "license --trial"} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), runMainEnv+"="+command, dataDirEnv+"=", certsDirEnv+"=")
		cmd.Stdin = strings.NewReader(setupTestPassword)
		out, err := cmd.CombinedOutput()
		t.Logf("stem %s: %v\n%s", command, err, out)
		if strings.HasPrefix(command, "logs") {
			// No service has run here, so there is no log; the answer says where it looked.
			if !strings.Contains(string(out), moved) {
				t.Errorf("stem %s did not look in %s", command, moved)
			}
		} else if err != nil {
			t.Errorf("stem %s: %v", command, err)
		}
	}
	for _, name := range []string{"auth", ".license"} {
		if _, err := os.Stat(filepath.Join(moved, name)); err != nil {
			t.Errorf("not in the service's directory: %v", err)
		}
	}
	if _, err := os.Stat(daemonconn.PackagedDataDir()); err == nil {
		t.Errorf("a command made %s, which the service does not use", daemonconn.PackagedDataDir())
	}
}

// moveService registers a service whose own settings name dir.
func moveService(t *testing.T, dir string) {
	t.Helper()
	path := `SYSTEM\CurrentControlSet\Services\` + daemonconn.WindowsServiceName
	key, existed, err := registry.CreateKey(registry.LOCAL_MACHINE, path, registry.SET_VALUE)
	if err != nil {
		t.Skipf("needs an administrator: %v", err)
	}
	if existed {
		_ = key.Close()
		t.Skip("Stem is installed here")
	}
	t.Cleanup(func() {
		if deleteErr := registry.DeleteKey(registry.LOCAL_MACHINE, path); deleteErr != nil {
			t.Error(deleteErr)
		}
	})
	err = errors.Join(key.SetStringsValue("Environment", []string{dataDirEnv + "=" + dir}), key.Close())
	if err != nil {
		t.Fatal(err)
	}
}
