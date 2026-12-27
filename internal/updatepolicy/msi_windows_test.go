// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/MustardSeedNetworks/roots/pkg/update"
	"github.com/MustardSeedNetworks/roots/pkg/update/updatetest"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

const (
	olderVersion = "0.0.1"
	newerVersion = "0.0.2"
)

// An in-place update moves a real MSI install to the next version and back, and
// Windows lists the version that runs after each step. CI builds the two packages
// (windows-install in ci.yml). It installs Stem on the machine.
func TestUpdateReplacesTheInstalledPackage(t *testing.T) {
	older, newer := os.Getenv("STEM_TEST_MSI_OLDER"), os.Getenv("STEM_TEST_MSI_NEWER")
	if older == "" || newer == "" {
		t.Skip("set STEM_TEST_MSI_OLDER (0.0.1) and STEM_TEST_MSI_NEWER (0.0.2)")
	}
	exe := filepath.Join(os.Getenv("ProgramFiles"), updatepolicy.Product().WindowsPackage.InstallDir, "stem.exe")
	// Runs after the one that uninstalls Stem, which updatetest registers later.
	t.Cleanup(func() {
		if listed := listedVersions(t); len(listed) != 0 {
			t.Errorf("after the uninstall Windows still lists %v", listed)
		}
		if _, err := os.Stat(filepath.Dir(exe)); !os.IsNotExist(err) {
			t.Errorf("after the uninstall %s is still there: %v", filepath.Dir(exe), err)
		}
	})
	updatetest.MSI{
		Product:      updatepolicy.Product(),
		ProductName:  "Stem",
		Task:         updatepolicy.WindowsUpdateTask,
		Older:        older,
		OlderVersion: olderVersion,
		Newer:        newer,
		NewerVersion: newerVersion,
	}.Run(t)
	assertOneVersion(t, exe, "going back by hand", olderVersion)
	// Settings asks this before it saves a request.
	if down := checkUpdater(t); down != nil {
		t.Errorf("the updater of the installed package: %v, want it ready", down)
	}

	detect := func(running string) update.Method {
		t.Helper()
		method, err := update.Detect(t.Context(), update.ExecRunner, updatepolicy.Product(), "windows", exe, running)
		if err != nil {
			t.Fatal(err)
		}
		return method
	}
	move := func(method update.Method, apply func(context.Context, string) error, path string) {
		t.Helper()
		for _, step := range []func() error{
			func() error { return method.Stop(t.Context()) },
			func() error { return apply(t.Context(), path) },
			func() error { return method.Start(t.Context()) },
		} {
			if stepErr := step(); stepErr != nil {
				t.Fatal(stepErr)
			}
		}
	}
	method := detect(olderVersion)
	move(method, method.Apply, newer)
	assertOneVersion(t, exe, "the update", newerVersion)

	// What Repair in Windows' list of apps runs.
	repair := []string{"/fomus", productCodes(t)[0], "/qn", "/norestart"}
	if _, err := update.ExecRunner(t.Context(), "msiexec.exe", repair...); err != nil {
		t.Fatal(err)
	}
	assertOneVersion(t, exe, "a repair", newerVersion)

	method = detect(newerVersion)
	move(method, method.Reapply, older)
	assertOneVersion(t, exe, "going back", olderVersion)
}

// assertOneVersion fails unless version is what runs and all that Windows lists.
func assertOneVersion(t *testing.T, exe, after, version string) {
	t.Helper()
	if listed := listedVersions(t); !slices.Equal(listed, []string{version}) {
		t.Fatalf("after %s Windows lists %v, want only %s", after, listed, version)
	}
	out, err := update.ExecRunner(t.Context(), exe, "version")
	if err != nil || !strings.Contains(string(out), version) {
		t.Fatalf("after %s the program is %q (%v), want %s", after, out, err, version)
	}
}

func listedVersions(t *testing.T) []string {
	t.Helper()
	var versions []string
	for _, code := range productCodes(t) {
		versions = append(versions, uninstallValue(t, code, "DisplayVersion"))
	}
	return versions
}

const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

// productCodes are Stem's entries in Windows' list of apps.
func productCodes(t *testing.T) []string {
	t.Helper()
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, uninstallKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(names, func(name string) bool {
		return uninstallValue(t, name, "DisplayName") != "Stem"
	})
}

// uninstallValue is empty for an entry without it.
func uninstallValue(t *testing.T, entry, name string) string {
	t.Helper()
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, uninstallKey+`\`+entry, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}
	return value
}
