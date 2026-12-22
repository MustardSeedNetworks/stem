// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

func openTokens(t *testing.T, dataDir string) *apitoken.Store {
	t.Helper()
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := apitoken.Open(dataDir, trust)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func newToken(t *testing.T, store *apitoken.Store) (string, apitoken.Token) {
	t.Helper()
	secret, token, err := store.Create("ci", apitoken.Run, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return secret, token
}

// A token revoked after a backup stays refused when the backup is restored,
// and so does every other: the archive holds none, and a restore removes those
// on the machine.
func TestRestoreBringsNoAPITokenBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	tokens := openTokens(t, dir)
	revoked, record := newToken(t, tokens)
	kept, _ := newToken(t, tokens)

	var archive bytes.Buffer
	if err := support.Backup(dir, &archive); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Revoke(record.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := support.Restore(bytes.NewReader(archive.Bytes()), dir, restoreTime()); err != nil {
		t.Fatal(err)
	}

	after := openTokens(t, dir)
	for name, secret := range map[string]string{"revoked": revoked, "unrevoked": kept} {
		if _, err := after.Authenticate(secret); !errors.Is(err, apitoken.ErrInvalid) {
			t.Errorf("the %s token after a restore: %v, want ErrInvalid", name, err)
		}
	}
	if got := readTree(t, dir)["reflector.json"]; got != managedFiles()["reflector.json"] {
		t.Errorf("the restore did not restore: reflector.json = %q", got)
	}
}

func TestBackupHoldsNoAPITokens(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	newToken(t, openTokens(t, dir))
	var archive bytes.Buffer
	if err := support.Backup(dir, &archive); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if _, err := support.Restore(&archive, empty, restoreTime()); err != nil {
		t.Fatal(err)
	}
	for name := range readTree(t, empty) {
		if strings.HasPrefix(name, apitoken.DirName) {
			t.Errorf("the backup holds %s", name)
		}
	}
}
