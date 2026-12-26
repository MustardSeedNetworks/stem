// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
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
	_, err := support.Backup(dir, api.CheckReflectorSettings, &archive)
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
	if left, err := support.Backup(source, api.CheckReflectorSettings, &archive); err != nil || left != want {
		t.Fatalf("Backup left out %+v, %v; want %+v", left, err, want)
	}
	content := archive.Bytes()
	for _, name := range entryNames(t, content) {
		if unread[name] != "" {
			t.Errorf("the backup carries %s", name)
		}
	}
	restored, err := support.Restore(bytes.NewReader(content), target, restoreTime())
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
		"tokens/tokens.json" + at:         "of a token",
		"reflector-resume.json" + at:      "a marker",
		"reflector.json.unread-by-hand":   "not Stem's",
		"session/devices/no-id.json" + at: "nobody's",
	}
	writeTree(t, source, managedFiles())
	writeTree(t, source, aside)
	writeTree(t, source, never)
	writeTree(t, target, map[string]string{"devices.json" + at: "set aside here"})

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
	restored, err := support.Restore(bytes.NewReader(archive), target, restoreTime())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	got := readTree(t, target)
	aside["devices.json"+at] = "set aside here"
	for name, want := range aside {
		if got[name] != want {
			t.Errorf("%s after the restore = %q, want %q", name, got[name], want)
		}
	}
}

// The daemon writes it at every start, for its own address and token.
func TestTheDescriptorIsInNoBackupAndStays(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	writeTree(t, source, managedFiles())
	writeTree(t, source, leftAlone())
	writeTree(t, target, map[string]string{"cli/daemon.json": "of this computer"})
	restored, err := support.Restore(bytes.NewReader(backupOf(t, source)), target, restoreTime())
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
