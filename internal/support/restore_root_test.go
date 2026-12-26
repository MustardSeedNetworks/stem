// SPDX-License-Identifier: BUSL-1.1

//go:build linux || darwin

package support_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

// serviceUID stands for the account that owns the data directory. It needs no name.
const serviceUID = 4242

// asRootReads loads a license as the CLI does for root, who trusts the service account.
func asRootReads(dir string) (*license.Manager, error) {
	trust, err := credstore.ProcessTrust()
	if err != nil {
		return nil, err
	}
	trust.ExtraTrustedUIDs = append(trust.ExtraTrustedUIDs, serviceUID)
	return license.LoadFrom(dir, trust)
}

func giveToService(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(path, serviceUID, serviceUID)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// `sudo stem restore` works in the folder of the service account. CI runs this as root.
func TestRestoreAsRootLooksAtTheServicesLicense(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root, to give the folder to another account")
	}
	const expired, running, own, archived = 400, 1, "own", "archived"
	trial := func(days int) func(*testing.T, string) {
		return func(t *testing.T, dir string) { trialFrom(t, dir, days) }
	}
	none := func(*testing.T, string) {}
	for name, tc := range map[string]struct {
		here, inBackup func(*testing.T, string)
		want           string
		kept, replaced bool
	}{
		"its own, and another's in the backup":  {trial(running), foreignLicense, own, true, false},
		"its own, and none in the backup":       {trial(running), none, own, true, false},
		"its own, and one that works":           {trial(expired), trial(running), archived, false, true},
		"none, and one that works":              {none, trial(running), archived, false, false},
		"none, and none in the backup":          {none, none, "", false, false},
		"a damaged one, and one that works":     {foreignLicense, trial(running), archived, false, false},
		"a damaged one, and none in the backup": {foreignLicense, none, "", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			source, dir := t.TempDir(), t.TempDir()
			writeTree(t, source, map[string]string{"update.json": `{"mode":"off"}`})
			tc.inBackup(t, source)
			tc.here(t, dir)
			giveToService(t, dir)
			files := map[string]string{
				own: readTree(t, dir)[license.FileName], archived: readTree(t, source)[license.FileName],
			}
			restored, err := support.Restore(bytes.NewReader(backupOf(t, source)), dir, restoreTime(), asRootReads)
			if err != nil {
				t.Fatal(err)
			}
			if got := readTree(t, dir)[license.FileName]; got != files[tc.want] {
				t.Errorf("the license is not %q", tc.want)
			}
			if restored.KeptLicense != tc.kept || restored.ReplacedLicense != tc.replaced {
				t.Errorf("kept = %v, replaced = %v; want %v, %v",
					restored.KeptLicense, restored.ReplacedLicense, tc.kept, tc.replaced)
			}
		})
	}
}

// Without that trust nobody can tell what the backup's license is worth, so nothing changes.
func TestRestoreAsRootSaysThatItCouldNotCheckALicense(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root, to give the folder to another account")
	}
	source, parent := t.TempDir(), t.TempDir()
	dir := filepath.Join(parent, "stem")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	trialFrom(t, source, 1)
	trialFrom(t, dir, 1)
	giveToService(t, parent)
	before := readTree(t, dir)[license.FileName]
	_, err := support.Restore(bytes.NewReader(backupOf(t, source)), dir, restoreTime(), license.LoadFromDir)
	if err == nil || !strings.Contains(err.Error(), "could not check the license in the backup") {
		t.Errorf("Restore = %v, want it to say what it could not check", err)
	}
	if readTree(t, dir)[license.FileName] != before {
		t.Error("the license changed")
	}
}
