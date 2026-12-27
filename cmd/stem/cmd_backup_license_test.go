// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

// That version can still use it, and a backup without it would lose it unnoticed.
func TestBackupStopsAtALicenseOfALaterVersion(t *testing.T) {
	dir := stateDir(t)
	licensetest.SaveLater(t, dir)
	path := filepath.Join(dir, license.FileName)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	var stdout, stderr bytes.Buffer
	if err = backupCmd([]string{"-o", archive}, &stdout, &stderr); err == nil {
		t.Fatalf("a backup was made:\n%s", &stdout)
	}
	for _, want := range []string{path, "Make the backup with that version", "run this again"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("it does not say %q:\n%s", want, &stderr)
		}
	}
	if _, err = os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("there is an archive: %v", err)
	}
	storedfiletest.Unchanged(t, path, before)
}

// What is in it is never printed.
func TestBackupNamesTheOldLicenseFilesItLeavesOut(t *testing.T) {
	const old = license.FileName + ".unread-20261226T080000Z"
	dir := stateDir(t)
	for _, name := range []string{old, old + "-2"} {
		storedfiletest.Put(t, filepath.Join(dir, name), []byte("OLD-CONTENT"))
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	var backedUp, restored bytes.Buffer
	if err := backupCmd([]string{"-o", archive}, &backedUp, io.Discard); err != nil {
		t.Fatal(err)
	}
	if entries := archiveEntries(t, archive); slices.ContainsFunc(entries, func(name string) bool {
		return strings.HasPrefix(name, license.FileName)
	}) {
		t.Errorf("the backup carries one: %v", entries)
	}
	if err := restoreCmd([]string{archive}, &restored, io.Discard); err != nil {
		t.Fatal(err)
	}
	for command, said := range map[string]string{"backup": backedUp.String(), "restore": restored.String()} {
		if !strings.Contains(said, ": 2.\n") || !strings.Contains(said, "enter its key again") ||
			strings.Contains(said, "room for") || strings.Contains(said, "OLD-CONTENT") {
			t.Errorf("stem %s says:\n%s", command, said)
		}
	}
}
