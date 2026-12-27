// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/fileformat"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

// A daemon could not use them after a restore, and nobody would know until then.
func TestSettingsThatCannotBeReadStopTheBackup(t *testing.T) {
	refused := map[string]map[string][]byte{"update.json": {"half": []byte(`{"mode":`)}}
	for _, name := range []string{
		"reflector.json", "devices.json", "link-speeds.json", "session/pairing.json", "session/devices/OSLO1.json",
	} {
		refused[name] = storedfiletest.Refused(t, []byte(managedFiles()[name]))
	}
	for name, contents := range refused {
		for damage, content := range contents {
			t.Run(name+" "+damage, func(t *testing.T) {
				assertStopsTheBackup(t, name, content, damage == "a later version")
			})
		}
	}
}

func assertStopsTheBackup(t *testing.T, name string, content []byte, later bool) {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	path := filepath.Join(dir, filepath.FromSlash(name))
	storedfiletest.Put(t, path, content)

	var archive bytes.Buffer
	_, err := support.Backup(dir, backupChecks(), &archive)
	if err == nil || archive.Len() != 0 {
		t.Fatalf("Backup = %v with %d bytes, want a refusal and nothing written", err, archive.Len())
	}
	way := "Put a good copy in its place"
	if later {
		way = "Make the backup with that version"
	}
	for _, want := range []string{path, way, "run this again"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not say %q", err, want)
		}
	}
	if strings.HasPrefix(name, "session/") && strings.Contains(err.Error(), "invalid character") {
		t.Errorf("SECURITY: it tells of the content: %v", err)
	}
	storedfiletest.Unchanged(t, path, content)
}

func TestRunsAndCampaignsThatCannotBeReadAreLeftOutAndCounted(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	files := managedFiles()
	unread := map[string]string{
		"runs/stem-0b-1.json": strings.Replace(runFile("stem-0b-1"), `"format":1`, `"format":2`, 1),
		"runs/stem-0c-1.json": runFile("another-1"),
		"campaigns/C2.json":   `{"format":1,"id":`,
	}
	maps.Copy(files, unread)
	writeTree(t, source, files)

	want := support.LeftOut{Runs: 2, Campaigns: 1}
	var archive bytes.Buffer
	if left, err := support.Backup(source, backupChecks(), &archive); err != nil || left != want {
		t.Fatalf("Backup left out %+v, %v; want %+v", left, err, want)
	}
	content := archive.Bytes()
	for _, name := range entryNames(t, content) {
		if unread[name] != "" {
			t.Errorf("the backup carries %s", name)
		}
	}
	restored, err := support.Restore(bytes.NewReader(content), target, restoreTime(), license.LoadFromDir)
	if err != nil || restored.LeftOut != want {
		t.Fatalf("Restore says %+v, %v; want %+v", restored.LeftOut, err, want)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	got := readTree(t, source)
	for name, before := range unread {
		if got[name] != before {
			t.Errorf("%s is now %q", name, got[name])
		}
	}
}

// What Stem set aside is still a person's data, with the same secrets in it.
func TestABackupCarriesTheSettingsThatWereSetAside(t *testing.T) {
	const at = ".unread-20261226T080000Z"
	source, target := t.TempDir(), t.TempDir()
	aside := map[string]string{
		"reflector.json" + at:             "damaged",
		"reflector.json" + at + "-2":      "damaged too",
		"link-speeds.json" + at:           "damaged",
		"session/pairing.json" + at:       "a key",
		"session/devices/OSLO1.json" + at: "a secret",
	}
	never := map[string]string{
		"api-tokens/tokens.json" + at:     "of a token",
		".license" + at:                   "of another computer",
		"reflector-resume.json" + at:      "a marker",
		"reflector.json.unread-by-hand":   "not Stem's",
		"session/devices/no-id.json" + at: "nobody's",
		"reflector.json.unread-Z":         "no time",
		"reflector.json" + at + "-":       "no number",
	}
	writeTree(t, source, managedFiles())
	writeTree(t, source, aside)
	writeTree(t, source, never)
	here := map[string]string{
		"devices.json" + at:                  "set aside here",
		"reflector.json" + at:                "another one of the same second",
		"api-tokens/tokens.json" + at:        "old tokens",
		"api-tokens/tokens.json" + at + "-2": "older tokens",
	}
	writeTree(t, target, here)

	archive := backupOf(t, source)
	names := entryNames(t, archive)
	for name := range aside {
		if !slices.Contains(names, name) {
			t.Errorf("the backup is without %s", name)
		}
	}
	for name := range never {
		if slices.Contains(names, name) {
			t.Errorf("the backup carries %s", name)
		}
	}
	restored, err := support.Restore(bytes.NewReader(archive), target, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	got := readTree(t, target)
	maps.Copy(aside, here)
	for name := range here {
		if strings.HasPrefix(name, "api-tokens/") {
			aside[name] = "" // gone, like the tokens
		}
	}
	for name, want := range aside {
		if got[name] != want {
			t.Errorf("%s after the restore = %q, want %q", name, got[name], want)
		}
	}
}

// Whatever a backup holds, a restore takes: nobody finds out before the backup is needed.
func TestABackupIsNeverMoreThanARestoreTakes(t *testing.T) {
	const mb = 1 << 20
	files := func(kind string, count, size int) map[string]string {
		made := map[string]string{}
		for i := range count {
			made[fmt.Sprintf("%s.unread-20261226T080000Z-%d", kind, i+2)] = strings.Repeat("x", size)
		}
		return made
	}
	tests := map[string]struct {
		aside   map[string]string
		leftOut int
	}{
		"as many as fit":           {files("reflector.json", 100, 10), 0},
		"more than fit":            {files("reflector.json", 400, 10), 300},
		"as large as fits":         {files("devices.json", 16, mb), 0},
		"larger than fits":         {files("devices.json", 40, mb), 24},
		"larger than its own kind": {files("reflector.json", 3, 64<<10+1), 3},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			source, target := t.TempDir(), t.TempDir()
			writeTree(t, source, managedFiles())
			writeTree(t, source, tc.aside)
			var archive bytes.Buffer
			left, err := support.Backup(source, backupChecks(), &archive)
			if err != nil || left.SetAside != tc.leftOut {
				t.Fatalf("Backup left out %+v, %v; want %d", left, err, tc.leftOut)
			}
			restored, err := support.Restore(&archive, target, restoreTime(), license.LoadFromDir)
			if err != nil || restored.LeftOut != left {
				t.Fatalf("Restore says %+v, %v; want %+v", restored.LeftOut, err, left)
			}
			t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
			assertNewestRestored(t, readTree(t, target), tc.aside, tc.leftOut)
		})
	}
}

// assertNewestRestored wants all but the leftOut lowest numbers: they are the oldest of a second.
func assertNewestRestored(t *testing.T, got, aside map[string]string, leftOut int) {
	t.Helper()
	for file := range aside {
		_, last, _ := strings.Cut(file, "Z-")
		number, err := strconv.Atoi(last)
		if err != nil {
			t.Fatal(err)
		}
		if _, there := got[file]; there != (number-2 >= leftOut) {
			t.Errorf("%s restored = %v", file, there)
		}
	}
}

// A license of another computer is left out, and one of a later version is not lost.
func TestALicenseOfALaterVersionStopsTheBackup(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	checks := backupChecks()
	checks[license.FileName] = func([]byte) error { return fmt.Errorf("read it: %w", fileformat.ErrNewer) }
	var archive bytes.Buffer
	_, err := support.Backup(dir, checks, &archive)
	if err == nil || archive.Len() != 0 || !strings.Contains(err.Error(), filepath.Join(dir, license.FileName)) ||
		!strings.Contains(err.Error(), "Make the backup with that version") {
		t.Errorf("Backup = %v with %d bytes, want it to name the file and the way on", err, archive.Len())
	}
}

func TestABackupOfFilesThatNoRestoreTakesIsRefused(t *testing.T) {
	many := map[string]string{}
	for i := range 2000 {
		many[fmt.Sprintf("certs/%d", i)] = "x"
	}
	for name, files := range map[string]map[string]string{
		"many": many, "large": {"certs/a": strings.Repeat("x", 16<<20+1)},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, managedFiles())
			writeTree(t, dir, files)
			var archive bytes.Buffer
			if _, err := support.Backup(dir, backupChecks(), &archive); err == nil || archive.Len() != 0 {
				t.Fatalf("Backup = %v with %d bytes, want a refusal and nothing written", err, archive.Len())
			}
		})
	}
}

// A file with a new number needs a new number of the backup: an earlier version would
// restore the file and then be unable to use it. Whoever raises one here raises backupNumber.
func TestTheBackupsNumberGoesUpWithThatOfAnyFile(t *testing.T) {
	const backupNumber = 1
	numbers := map[string]int{
		"reflector.json": 1, "devices.json": 1, "link-speeds.json": 1, "session/pairing.json": 1,
		"session/devices/OSLO1.json": 1, "runs/stem-0a-1.json": 1, "campaigns/C1.json": 1,
	}
	later := func(content string, number int) string {
		return strings.Replace(content, `{"format":`+strconv.Itoa(number), `{"format":`+strconv.Itoa(number+1), 1)
	}
	for name, content := range managedFiles() {
		if !strings.HasPrefix(content, `{"format":`) {
			continue
		}
		number, known := numbers[name]
		if !known || !strings.HasPrefix(content, `{"format":`+strconv.Itoa(number)+",") {
			t.Errorf("%s has another number than here (%d): %s", name, number, content)
			continue
		}
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"certs/server.crt": "CERT", name: later(content, number)})
		left, err := support.Backup(dir, backupChecks(), io.Discard)
		if err == nil && left == (support.LeftOut{}) {
			t.Errorf("%s: number %d is in use, so raise that of the backup too", name, number+1)
		}
	}

	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	manifest := unpack(t, backupOf(t, dir))["backup.json"]
	if !strings.HasPrefix(manifest, `{"format":`+strconv.Itoa(backupNumber)+",") {
		t.Errorf("the backup has another number than %d: %s", backupNumber, manifest)
	}
}

// The daemon writes it at every start, for its own address and token.
func TestTheDescriptorIsInNoBackupAndStays(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	writeTree(t, source, managedFiles())
	writeTree(t, source, leftAlone())
	writeTree(t, target, map[string]string{"cli/daemon.json": "of this computer"})
	restored, err := support.Restore(bytes.NewReader(backupOf(t, source)), target, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	if got := readTree(t, target)["cli/daemon.json"]; got != "of this computer" {
		t.Errorf("the descriptor after the restore = %q", got)
	}
}

// This version cannot tell which fields of a later one are secrets.
func TestBundleCarriesNoFileOfALaterVersion(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"reflector.json":                         `{"format":2,"note":"FROM-A-LATER-VERSION"}`,
		"reflector.json.unread-20261226T080000Z": "SET-ASIDE",
	})
	var archive bytes.Buffer
	if err := support.WriteBundle(support.BundleOptions{DataDir: dir, Now: restoreTime()}, &archive); err != nil {
		t.Fatal(err)
	}
	files := unpack(t, archive.Bytes())
	for name, content := range files {
		if strings.Contains(content, "FROM-A-LATER-VERSION") || strings.Contains(content, "SET-ASIDE") {
			t.Errorf("SECURITY: %s carries it:\n%s", name, content)
		}
	}
	if !strings.Contains(files["manifest.json"], "a later version of Stem wrote it") {
		t.Errorf("the manifest does not say so:\n%s", files["manifest.json"])
	}
}
