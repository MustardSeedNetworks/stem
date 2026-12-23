// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/MustardSeedNetworks/stem/internal/support"
)

// The mode of a file does not keep anybody out on Windows, and what is made in a
// directory takes over who may read the directory.
func TestARestoredSecretIsClosedToOtherUsers(t *testing.T) {
	dir := realTempDir(t)
	full := realTempDir(t)
	writeTree(t, full, managedFiles())
	archive := backupOf(t, full)
	letUsersRead(t, dir)

	restored, err := support.Restore(bytes.NewReader(archive), dir, restoreTime())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })

	if !usersMayRead(t, dir, "update.json") {
		t.Fatal("a file that is no secret is closed to users too, so this proves nothing")
	}
	for _, name := range []string{"certs/server.key", "session/pairing.json", "session/devices/OSLO1.json"} {
		if usersMayRead(t, dir, name) {
			t.Errorf("SECURITY: every user of the computer may read %s", name)
		}
	}
}

func letUsersRead(t *testing.T, dir string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(
		"D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;OW)(A;OICI;FR;;;BU)",
	)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(
		dir,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	); err != nil {
		t.Fatal(err)
	}
}

func usersMayRead(t *testing.T, dir, name string) bool {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(filepath.Join(dir, filepath.FromSlash(name)), windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(sd.String(), ";;;BU)")
}
