// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/support"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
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
	secret, token, err := store.Create("ci "+rand.Text(), apitoken.Run, time.Now().Add(time.Hour))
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
	if _, err := support.Backup(dir, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Revoke(record.ID); err != nil {
		t.Fatal(err)
	}
	restored, err := support.Restore(bytes.NewReader(archive.Bytes()), dir, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(restored.Previous, apitoken.DirName)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the copy of the state before the restore holds the tokens: %v", err)
	}

	after := openTokens(t, dir)
	for name, secret := range map[string]string{"revoked": revoked, "unrevoked": kept} {
		if _, err = after.Authenticate(secret); !errors.Is(err, apitoken.ErrInvalid) {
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
	if _, err := support.Backup(dir, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if _, err := support.Restore(&archive, empty, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	for name := range readTree(t, empty) {
		if strings.HasPrefix(name, apitoken.DirName) {
			t.Errorf("the backup holds %s", name)
		}
	}
}

// oneRelease offers version 2.0.0 as an asset that holds its own tag.
type oneRelease struct{}

func (oneRelease) Latest(context.Context) (string, error) { return "v2.0.0", nil }

func (oneRelease) Open(context.Context, string, string) (io.ReadCloser, error) {
	return nil, errors.ErrUnsupported
}

func (oneRelease) Fetch(_ context.Context, _ release.Source, tag, asset, dir string) (string, error) {
	path := filepath.Join(dir, asset)
	return path, os.WriteFile(path, []byte(tag), 0o600)
}

func (oneRelease) Verify(string, string, string) error { return nil }

// noPackage stands in for the package manager and the service.
type noPackage struct{}

func (noPackage) Name() string                            { return "none" }
func (noPackage) Asset(version, _ string) (string, error) { return "stem_" + version, nil }
func (noPackage) Apply(context.Context, string) error     { return nil }
func (noPackage) Reapply(context.Context, string) error   { return nil }
func (noPackage) Stop(context.Context) error              { return nil }
func (noPackage) Start(context.Context) error             { return nil }
func (noPackage) Down(context.Context) (bool, error)      { return false, nil }
func (noPackage) Restarts(context.Context) (int, error)   { return 0, nil }

// A token revoked after an update stays refused when the update is rolled
// back, and one that was not goes on working: the rollback puts the rest of
// the state back, not the token file.
func TestAnUpdateRollbackLeavesAPITokensAlone(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "stem")
	writeTree(t, dir, managedFiles())
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = update.SaveSettings(dir, update.Settings{Mode: update.ModeCheck}); err != nil {
		t.Fatal(err)
	}
	tokens := openTokens(t, dir)
	revoked, record := newToken(t, tokens)
	product := updatepolicy.Product()
	// An update on macOS writes out the installed files. A Stem on this Mac is not the test's.
	product.DarwinBinary, product.LaunchdLabel = filepath.Join(t.TempDir(), "stem"), "stem.test"
	updater := &update.Updater{
		Product:       product,
		Verifier:      oneRelease{},
		Source:        oneRelease{},
		Method:        noPackage{},
		DataDir:       dir,
		DataDirTrust:  trust,
		LockDir:       dir,
		Running:       "1.0.0",
		GOARCH:        "amd64",
		Health:        func(context.Context, string) error { return nil },
		HealthTimeout: time.Second,
	}
	if got, runErr := updater.Run(t.Context()); runErr != nil || got != "2.0.0" {
		t.Fatalf("update = %q, %v", got, runErr)
	}

	kept, _ := newToken(t, tokens)
	if _, err = tokens.Revoke(record.ID); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "reflector.json"), []byte("newer"), 0o600); err != nil {
		t.Fatal(err)
	}
	updater.Running = "2.0.0"
	if err = update.SaveRequest(dir, update.Request{
		Action: update.ActionRollback, Trigger: update.TriggerRequest,
		RequestedAt: time.Now(), Version: "1.0.0",
	}); err != nil {
		t.Fatal(err)
	}
	if got, runErr := updater.Run(t.Context()); runErr != nil || got != "1.0.0" {
		t.Fatalf("rollback = %q, %v", got, runErr)
	}

	if got := readTree(t, dir)["reflector.json"]; got != managedFiles()["reflector.json"] {
		t.Fatalf("the rollback put nothing back: reflector.json = %q", got)
	}
	after := openTokens(t, dir)
	if _, err = after.Authenticate(revoked); !errors.Is(err, apitoken.ErrInvalid) {
		t.Errorf("the revoked token after a rollback: %v, want ErrInvalid", err)
	}
	if _, err = after.Authenticate(kept); err != nil {
		t.Errorf("the token in force after a rollback: %v", err)
	}
}
