// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

func TestRestoreBringsTheLicenseBack(t *testing.T) {
	source := t.TempDir()
	activated, err := license.LoadFromDir(source)
	if err != nil {
		t.Fatal(err)
	}
	if result := activated.StartTrial(); !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}
	writeTree(t, source, map[string]string{"update.json": `{"mode":"off"}`})
	archive := backupOf(t, source)

	empty := filepath.Join(t.TempDir(), "stem")
	if err = os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err = support.Restore(bytes.NewReader(archive), empty, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	restored, err := license.LoadFromDir(empty)
	if err != nil {
		t.Fatal(err)
	}
	if !restored.IsTrialValid() {
		t.Errorf("no valid license after the restore: %v %v", restored.LoadStatus(), restored.LoadError())
	}
}

// The license belongs to the computer, and a backup of another one brings none that works.
func TestRestoreKeepsTheLicenseOfThisComputer(t *testing.T) {
	const expired, running = 400, 1
	for name, tc := range map[string]struct {
		inBackup func(t *testing.T, dir string)
		here     int
		kept     bool
	}{
		"none in the backup":            {func(*testing.T, string) {}, running, true},
		"another computer's":            {foreignLicense, running, true},
		"an expired one in the backup":  {func(t *testing.T, dir string) { trialFrom(t, dir, expired) }, running, true},
		"an expired one here":           {foreignLicense, expired, true},
		"one that works, in the backup": {func(t *testing.T, dir string) { trialFrom(t, dir, running) }, expired, false},
	} {
		t.Run(name, func(t *testing.T) {
			source, dir := t.TempDir(), filepath.Join(t.TempDir(), "stem")
			writeTree(t, source, map[string]string{"update.json": `{"mode":"off"}`})
			tc.inBackup(t, source)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			trialFrom(t, dir, tc.here)
			want := readTree(t, dir)[license.FileName]
			if !tc.kept {
				want = readTree(t, source)[license.FileName]
			}
			restored, err := support.Restore(
				bytes.NewReader(backupOf(t, source)),
				dir,
				restoreTime(),
				license.LoadFromDir,
			)
			if err != nil {
				t.Fatal(err)
			}
			if got := readTree(t, dir)[license.FileName]; restored.KeptLicense != tc.kept ||
				restored.ReplacedLicense == tc.kept ||
				got != want {
				t.Errorf("kept = %v, want %v; the right file is there: %v", restored.KeptLicense, tc.kept, got == want)
			}
			if left, _ := filepath.Glob(filepath.Join(restored.Previous, "license-*")); len(left) > 0 {
				t.Errorf("left behind: %q", left)
			}
		})
	}
}

// trialFrom writes the license of a trial that began so many days ago.
func trialFrom(t *testing.T, dir string, days int) {
	t.Helper()
	begun := time.Now().AddDate(0, 0, -days)
	synctest.Test(t, func(t *testing.T) { // its clock starts in 2000
		time.Sleep(time.Until(begun))
		manager, err := license.LoadFromDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if result := manager.StartTrial(); !result.Success {
			t.Fatal(result.Message)
		}
	})
}

// Pro is off after such a restore, and who restores should not find that out from a refused test.
func TestRestoreTellsWhenTheLicenseIsOfAnotherComputer(t *testing.T) {
	const expired, running = 400, 1
	trial := func(days int) func(*testing.T, string) {
		return func(t *testing.T, dir string) { trialFrom(t, dir, days) }
	}
	none := func(*testing.T, string) {}
	damaged := func(t *testing.T, dir string) { writeTree(t, dir, map[string]string{license.FileName: "damaged"}) }
	for name, tc := range map[string]struct {
		here, inBackup func(*testing.T, string)
		foreign        bool
	}{
		"none here":                     {none, foreignLicense, true},
		"a damaged one here":            {damaged, foreignLicense, true},
		"its own here":                  {trial(running), foreignLicense, false},
		"an expired one here":           {trial(expired), foreignLicense, false},
		"this computer's in the backup": {none, trial(running), false},
		"its expired one in the backup": {none, trial(expired), false},
		"none at all":                   {none, none, false},
	} {
		t.Run(name, func(t *testing.T) {
			source, dir := t.TempDir(), t.TempDir()
			writeTree(t, source, map[string]string{"update.json": `{"mode":"off"}`})
			tc.inBackup(t, source)
			tc.here(t, dir)
			restored, err := support.Restore(
				bytes.NewReader(backupOf(t, source)),
				dir,
				restoreTime(),
				license.LoadFromDir,
			)
			if err != nil {
				t.Fatal(err)
			}
			if restored.ForeignLicense != tc.foreign {
				t.Errorf("of another computer = %v, want %v", restored.ForeignLicense, tc.foreign)
			}
		})
	}
}

// onlyFrom reads the license in dir, and fails for the one in a backup.
func onlyFrom(dir string) support.LoadLicense {
	return func(in string) (*license.Manager, error) {
		if in != dir {
			return nil, errors.New("the disk is full")
		}
		return license.LoadFromDir(in)
	}
}

// The computer that replaces a broken one needs its data back, whatever is wrong with the license.
func TestRestoreGoesOnIfItCannotCheckTheLicense(t *testing.T) {
	source, dir := t.TempDir(), t.TempDir()
	writeTree(t, source, map[string]string{"update.json": `{"mode":"off"}`})
	foreignLicense(t, source)
	archive := backupOf(t, source)
	restored, err := support.Restore(bytes.NewReader(archive), dir, restoreTime(), onlyFrom(dir))
	if err != nil || !restored.UncheckedLicense || restored.ForeignLicense {
		t.Fatalf("Restore = %+v, %v; want it to go on and say so", restored, err)
	}
	for name, want := range readTree(t, source) {
		if got := readTree(t, dir)[name]; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	licensed := t.TempDir()
	trialFrom(t, licensed, 1)
	own := readTree(t, licensed)[license.FileName]
	_, err = support.Restore(bytes.NewReader(archive), licensed, restoreTime(), onlyFrom(licensed))
	if err == nil || !strings.Contains(err.Error(), "could not check the license") {
		t.Errorf("Restore = %v, want a refusal", err)
	}
	if readTree(t, licensed)[license.FileName] != own {
		t.Error("the license of this computer has changed")
	}
}

func TestRestoreOfALicenseOnlySaysThatItStaysOut(t *testing.T) {
	source, dir := t.TempDir(), t.TempDir()
	foreignLicense(t, source)
	trialFrom(t, dir, 1)
	before := readTree(t, dir)[license.FileName]
	_, err := support.Restore(bytes.NewReader(backupOf(t, source)), dir, restoreTime(), license.LoadFromDir)
	if err == nil || !strings.Contains(err.Error(), "this computer's license stays") {
		t.Errorf("Restore = %v, want it to say that the license stays", err)
	}
	if readTree(t, dir)[license.FileName] != before {
		t.Error("the license changed")
	}
}

func foreignLicense(t *testing.T, dir string) {
	t.Helper()
	writeTree(t, dir, map[string]string{license.FileName: "sealed for another computer"})
}
