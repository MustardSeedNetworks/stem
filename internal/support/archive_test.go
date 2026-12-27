// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/supportbundle"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/support"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

func restoreTime() time.Time { return time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC) }

// managedFiles is the state a backup carries, as it sits in a data directory.
func managedFiles() map[string]string {
	return map[string]string{
		"auth/credentials.sealed": "SEALED-RECORD",
		"auth/credential.key":     "KEY-FILE",
		"reflector.json":          `{"format":1,"interface":"eth0"}`,
		"update.json":             `{"mode":"off"}`,
		"devices.json":            `{"format":1,"devices":[]}`,
		"link-speeds.json":        `{"format":1,"speeds":{"eth0":{"mbps":50,"reported":1000,"card":"00:00:5e:00:53:01"}}}`,
		"session/pairing.json":    pairingFiles().reflector,

		"session/devices/OSLO1.json": pairingFiles().device,
		".license":                   "MSN1.payload.signature",
		"certs/server.crt":           "CERT",
		"certs/server.key":           "KEY",
		"report/signing.pem":         "REPORT-KEY",
		"runs/stem-0a-1.json":        runFile("stem-0a-1"),
		"campaigns/C1.json":          `{"format":1,"id":"C1"}`,
	}
}

// backupChecks are those that need no real license or account: cmd/stem has the others.
func backupChecks() support.Checks {
	return support.Checks{support.ReflectorSettings: api.CheckReflectorSettings}
}

func runFile(id string) string { return `{"format":1,"id":"` + id + `"}` }

type madePairing struct{ reflector, device string }

// pairingFiles are the files of one pairing, the same at each call: the key comes from a
// fixed seed.
func pairingFiles() madePairing {
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: restoreTime()}
	certificate, err := x509.CreateCertificate(nil, template, template, key.Public(), key)
	if err != nil {
		panic(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	encode := func(kind string, der []byte) string {
		return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
	}
	secret := base64.StdEncoding.EncodeToString(make([]byte, sha256.Size))
	return madePairing{
		reflector: fmt.Sprintf(
			`{"format":1,"certificate":%q,"key":%q,"secretHash":%q,"created":"2026-11-21T09:00:00Z"}`,
			encode("CERTIFICATE", certificate), encode("PRIVATE KEY", private), secret),
		device: fmt.Sprintf(`{"format":1,"fingerprint":%q,"port":"3842","secret":%q}`,
			httpserver.Fingerprint(certificate), secret),
	}
}

// leftAlone is in the data directory and in no backup.
func leftAlone() map[string]string {
	return map[string]string{
		instance.LockFileName:     "",
		"run.lock":                "",
		"setup/setup-code":        "setup",
		"recovery/recovery-token": "recovery",
		"logs/stem.log":           "log line",
		"cli/daemon.json":         `{"format":1,"url":"https://127.0.0.1:8444","token":"t"}`,
	}
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, _ := filepath.Rel(dir, path)
		tree[filepath.ToSlash(rel)] = string(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func backupOf(t *testing.T, dir string) []byte {
	t.Helper()
	var archive bytes.Buffer
	if _, err := support.Backup(dir, backupChecks(), &archive); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	return archive.Bytes()
}

func entryNames(t *testing.T, archive []byte) []string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(gz); ; {
		header, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			return names
		}
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		names = append(names, header.Name)
	}
}

func TestBackupCarriesExactlyTheManagedState(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	writeTree(t, dir, leftAlone())

	got := entryNames(t, backupOf(t, dir))
	want := []string{
		"backup.json", ".license", "auth/credential.key", "auth/credentials.sealed", "campaigns/C1.json",
		"certs/server.crt", "certs/server.key", "devices.json", "link-speeds.json",
		"reflector.json",
		"report/signing.pem", "runs/stem-0a-1.json", "session/devices/OSLO1.json", "session/pairing.json",
		"update.json",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("archive entries = %v, want %v", got, want)
	}
}

func TestBackupIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())

	if first, second := backupOf(t, dir), backupOf(t, dir); !bytes.Equal(first, second) {
		t.Fatal("two backups of unchanged state differ")
	}
}

func TestBackupRefusesAnEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, leftAlone())

	_, err := support.Backup(dir, backupChecks(), io.Discard)
	if !errors.Is(err, support.ErrNothingToBackUp) {
		t.Fatalf("Backup = %v, want ErrNothingToBackUp", err)
	}
}

func TestBackupSkipsALinkInCerts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a symlink needs a privilege Windows does not grant by default")
	}
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	if err := os.Symlink("/etc/hostname", filepath.Join(dir, "certs", "link")); err != nil {
		t.Fatal(err)
	}

	for _, name := range entryNames(t, backupOf(t, dir)) {
		if name == "certs/link" {
			t.Fatalf("archive carries the link: %v", name)
		}
	}
}

func TestRestoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	archive := backupOf(t, dir)

	// The directory drifts after the backup: a changed file, a stale
	// certificate, a missing file, and the files a backup never carries.
	writeTree(t, dir, map[string]string{
		"auth/credentials.sealed": `{"username":"changed"}`,
		"certs/stale.crt":         "STALE",

		"session/devices/SINCE.json": `{"secret":"since"}`,
		"setup/setup-code":           "must survive",
		"logs/stem.log":              "must survive",
	})
	if err := os.Remove(filepath.Join(dir, "reflector.json")); err != nil {
		t.Fatal(err)
	}

	restored, err := support.Restore(bytes.NewReader(archive), dir, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}

	got := readTree(t, dir)
	for name, want := range managedFiles() {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	if _, stale := got["session/devices/SINCE.json"]; stale {
		t.Error("the restore kept the pairing of a device that the backup does not have")
	}
	if _, stale := got["certs/stale.crt"]; stale {
		t.Error("a certificate the backup does not carry survived the restore")
	}
	if got["setup/setup-code"] != "must survive" || got["logs/stem.log"] != "must survive" {
		t.Error("a file outside the managed state was touched")
	}
	for name := range got {
		if strings.HasPrefix(name, ".restore-") {
			t.Errorf("staging left behind: %s", name)
		}
	}

	if want := dir + ".pre-restore-20261121T090000Z"; restored.Previous != want {
		t.Errorf("previous state kept at %s, want %s", restored.Previous, want)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	kept := readTree(t, restored.Previous)
	if kept["auth/credentials.sealed"] != `{"username":"changed"}` || kept["certs/stale.crt"] != "STALE" {
		t.Errorf("the pre-restore copy does not hold the state before the restore: %v", kept)
	}
}

// A backup made after activation brings the license back on a host that lost
// its data directory. The license is activated and loaded by the license
// package, so where it lives cannot drift from what a backup carries.
// Runs are records of measurements: a restore adds the backup's to the ones made
// since, and one that both have is not doubled.
// Finishing the update would replace what was restored, after Stem had said that
// it was restored.
func TestRestoreRefusesHalfReplacedState(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	archive := backupOf(t, dir)
	writeTree(t, dir, map[string]string{update.MixedName: "{}"})
	before := readTree(t, dir)

	_, err := support.Restore(bytes.NewReader(archive), dir, restoreTime(), license.LoadFromDir)
	if !errors.Is(err, update.ErrStateMixed) {
		t.Fatalf("Restore = %v, want ErrStateMixed", err)
	}
	if after := readTree(t, dir); !maps.Equal(before, after) {
		t.Errorf("the refused restore changed the data directory: %v, was %v", after, before)
	}
	if kept, _ := filepath.Glob(dir + ".pre-restore-*"); len(kept) != 0 {
		t.Errorf("the refused restore left %v", kept)
	}
}

func TestRestoreRefusesAnUnfinishedUpdate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	writeTree(t, dir, managedFiles())
	archive := backupOf(t, dir)
	staging := filepath.Join(filepath.Dir(dir), ".stem-update-TEST")
	if err := os.Mkdir(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	attempt := []byte(`{"from":"0.54.0","to":"0.55.0"}`)
	if err := os.WriteFile(filepath.Join(staging, "attempt.json"), attempt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := support.Restore(
		bytes.NewReader(archive),
		dir,
		restoreTime(), license.LoadFromDir); !errors.Is(
		err,
		updatepolicy.ErrUnfinished,
	) {
		t.Fatalf("Restore = %v, want ErrUnfinished", err)
	}
}

func TestTwoRestoresInOneSecondKeepBothPreviousStates(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	var archive bytes.Buffer
	if _, err := support.Backup(dir, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	var kept []string
	for range 2 {
		restored, err := support.Restore(bytes.NewReader(archive.Bytes()), dir, restoreTime(), license.LoadFromDir)
		if err != nil {
			t.Fatal(err)
		}
		previous := restored.Previous
		t.Cleanup(func() { _ = os.RemoveAll(previous) })
		if _, err = os.Stat(filepath.Join(previous, "auth")); err != nil {
			t.Errorf("the kept state: %v", err)
		}
		kept = append(kept, previous)
	}
	if kept[0] == kept[1] {
		t.Errorf("both restores kept their previous state at %s", kept[0])
	}
}

func TestRestoreAddsTheRunsOfTheBackup(t *testing.T) {
	t.Parallel()
	source, target := t.TempDir(), t.TempDir()
	writeTree(t, source, managedFiles())
	writeTree(t, source, map[string]string{
		"runs/stem-0b-1.json":           runFile("stem-0b-1"),
		"runs/.stem-0c-1.json.tmp-0123": "half written",
		"runs/notes.txt":                "not a run",
	})
	var archive bytes.Buffer
	if _, err := support.Backup(source, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	writeTree(t, target, map[string]string{
		"runs/stem-0d-1.json": "measured since",
		"runs/stem-0a-1.json": "the same run",
	})
	if _, err := support.Restore(&archive, target, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for name, content := range readTree(t, target) {
		if strings.HasPrefix(name, "runs/") {
			got[name] = content
		}
	}
	want := map[string]string{
		"runs/stem-0a-1.json": managedFiles()["runs/stem-0a-1.json"],
		"runs/stem-0b-1.json": runFile("stem-0b-1"),
		"runs/stem-0d-1.json": "measured since",
	}
	if !maps.Equal(got, want) {
		t.Errorf("runs after the restore = %v, want %v", got, want)
	}
}

// TestAFullRunHistoryCanBeRestored: whatever a backup holds, a restore takes.
func TestAFullRunHistoryCanBeRestored(t *testing.T) {
	t.Parallel()
	source, target := t.TempDir(), t.TempDir()
	files := managedFiles()
	for i := range runstore.Limit {
		files[fmt.Sprintf("runs/stem-%d.json", i)] = runFile(fmt.Sprintf("stem-%d", i))
	}
	writeTree(t, source, files)
	var archive bytes.Buffer
	if _, err := support.Backup(source, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	if _, err := support.Restore(&archive, target, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, target)
	delete(got, instance.LockFileName)
	files[pairing.RestoredFile] = `{"format":1,"restored":true}`
	if !maps.Equal(got, files) {
		t.Errorf("%d files came back of %d", len(got), len(files))
	}
}

// A backup from before Stem kept runs has none, and says nothing about them.
func TestABackupWithoutRunsLeavesTheRunsAlone(t *testing.T) {
	t.Parallel()
	source, target := t.TempDir(), t.TempDir()
	files := managedFiles()
	delete(files, "runs/stem-0a-1.json")
	writeTree(t, source, files)
	var archive bytes.Buffer
	if _, err := support.Backup(source, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	writeTree(t, target, map[string]string{"runs/stem-0d-1.json": "measured here"})
	if _, err := support.Restore(&archive, target, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, target)["runs/stem-0d-1.json"]; got != "measured here" {
		t.Errorf("the run on the host after the restore = %q", got)
	}
}

// A history that a restore would refuse is refused by the backup already.
func TestBackupRefusesARunHistoryTooLargeToRestore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	for i := range 33 {
		name := filepath.Join(dir, runstore.DirName, fmt.Sprintf("stem-%d.json", i))
		run := runFile(fmt.Sprintf("stem-%d", i))
		run += strings.Repeat(" ", runstore.MaxFileBytes-len(run))
		if err := os.WriteFile(name, []byte(run), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := support.Backup(dir, backupChecks(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "528 MB") || !strings.Contains(err.Error(), "delete them") {
		t.Errorf("Backup = %v, want the size and what to do", err)
	}
}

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

func TestRestoredFilesAreOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows carries no POSIX mode bits")
	}
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	archive := backupOf(t, dir)
	for name := range managedFiles() {
		if err := os.Chmod(filepath.Join(dir, filepath.FromSlash(name)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	restored, err := support.Restore(bytes.NewReader(archive), dir, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })

	for name := range managedFiles() {
		info, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s restored with mode %v, want 0600", name, info.Mode().Perm())
		}
	}
}

func TestRestoreRefusesWhileTheDaemonRuns(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	archive := backupOf(t, dir)
	writeTree(t, dir, map[string]string{"auth/credentials.sealed": "current"})

	lock, err := instance.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	_, err = support.Restore(bytes.NewReader(archive), dir, restoreTime(), license.LoadFromDir)
	if !errors.Is(err, support.ErrDaemonRunning) {
		t.Fatalf("Restore = %v, want ErrDaemonRunning", err)
	}
	if got := readTree(t, dir)["auth/credentials.sealed"]; got != "current" {
		t.Errorf("auth/credentials.sealed = %q, a refused restore changed it", got)
	}
	if _, statErr := os.Stat(dir + ".pre-restore-20261121T090000Z"); statErr == nil {
		t.Error("a refused restore left a pre-restore copy")
	}
}

func TestRestoreNeedsTheDataDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	if _, err := support.Restore(bytes.NewReader(nil), missing, restoreTime(), license.LoadFromDir); err == nil {
		t.Fatal("Restore created a data directory that was not there")
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("the missing data directory now exists")
	}
}

type tarEntry struct {
	name     string
	typeflag byte
	body     string
	size     int64
}

// archiveOf is an archive that begins like every backup.
func archiveOf(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	first := tarEntry{name: "backup.json", body: `{"format":1,"leftOut":{"runs":0,"campaigns":0}}`}
	return bareArchive(t, append([]tarEntry{first}, entries...)...)
}

func bareArchive(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		size := int64(len(entry.body))
		if entry.size != 0 {
			size = entry.size
		}
		header := &tar.Header{Name: entry.name, Typeflag: typeflag, Mode: 0o600, Size: size, Linkname: "target"}
		if typeflag == tar.TypeDir || typeflag == tar.TypeSymlink || typeflag == tar.TypeLink {
			header.Size = 0
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Size > 0 {
			body := entry.body
			if int64(len(body)) < header.Size {
				body += strings.Repeat("x", int(header.Size)-len(body))
			}
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestRestoreRefusesAnUnsafeArchiveAndChangesNothing(t *testing.T) {
	good := tarEntry{name: "auth/credentials.sealed", body: "from the archive"}
	many := make([]tarEntry, 0, 300)
	for i := range 257 + runstore.Limit + campaign.Limit {
		many = append(
			many,
			tarEntry{name: "certs/f" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26))},
		)
	}

	tests := []struct {
		name       string
		archive    []byte
		wantUnsafe bool
	}{
		{"parent traversal", archiveOf(t, good, tarEntry{name: "../evil", body: "x"}), true},
		{"traversal through a managed prefix", archiveOf(t, good, tarEntry{name: "certs/../../evil", body: "x"}), true},
		{
			"traversal that cleans to an unmanaged name",
			archiveOf(t, good, tarEntry{name: "certs/../evil", body: "x"}),
			true,
		},
		{"symlink", archiveOf(t, good, tarEntry{name: "certs/link", typeflag: tar.TypeSymlink}), true},
		{"first-run token", archiveOf(t, good, tarEntry{name: "setup/setup-code", body: "x"}), true},
		{"recovery token", archiveOf(t, good, tarEntry{name: "recovery/recovery-token", body: "x"}), true},
		{"run lock", archiveOf(t, good, tarEntry{name: "run.lock", body: "x"}), true},
		{"instance lock", archiveOf(t, good, tarEntry{name: instance.LockFileName, body: "x"}), true},
		{"an unmanaged directory", archiveOf(t, good, tarEntry{name: "logs/", typeflag: tar.TypeDir}), true},
		{"oversized entry", archiveOf(t, good, tarEntry{name: "certs/big", size: runstore.MaxFileBytes + 1}), true},
		{"too many entries", archiveOf(t, many...), true},
		{"duplicate entry", archiveOf(t, good, good), true},
		{"no state at all", archiveOf(t), false},
		{"nothing at all", bareArchive(t), false},
		{"no manifest", bareArchive(t, good), true},
		{
			"a manifest that is not the first",
			bareArchive(t, good, tarEntry{name: "backup.json", body: `{"format":1}`}),
			true,
		},
		{"a damaged manifest", bareArchive(t, tarEntry{name: "backup.json", body: `{"format":`}, good), true},
		{"a later backup", bareArchive(t, tarEntry{name: "backup.json", body: `{"format":2}`}, good), false},
		{"not gzip", []byte("this is not an archive"), false},
		{"truncated", archiveOf(t, good, tarEntry{name: "certs/server.crt", body: "x"})[:30], false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			dir := filepath.Join(parent, "stem")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			writeTree(t, dir, map[string]string{"auth/credentials.sealed": "current"})

			_, err := support.Restore(bytes.NewReader(tc.archive), dir, restoreTime(), license.LoadFromDir)
			if err == nil {
				t.Fatal("Restore accepted the archive")
			}
			if tc.wantUnsafe && !errors.Is(err, supportbundle.ErrArchive) {
				t.Errorf("Restore = %v, want ErrArchive", err)
			}

			if got := readTree(t, dir); len(got) != 2 || got["auth/credentials.sealed"] != "current" {
				t.Errorf("a refused archive changed the data directory: %v", got)
			}
			leftovers, _ := os.ReadDir(parent)
			if len(leftovers) != 1 {
				t.Errorf("a refused archive left files beside the data directory: %v", leftovers)
			}
		})
	}
}

// An update that was cut off can leave the state of two versions.
func TestBackupRefusesHalfReplacedState(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	writeTree(t, dir, map[string]string{update.MixedName: "{}"})
	_, err := support.Backup(dir, backupChecks(), io.Discard)
	if !errors.Is(err, update.ErrStateMixed) || !strings.Contains(err.Error(), "sudo stem update") {
		t.Errorf("Backup = %v, want the refusal and the command that finishes the update", err)
	}
}

func TestBackupRefusesWhileTheDaemonRuns(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	lock, err := instance.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	var archive bytes.Buffer
	if _, err = support.Backup(dir, backupChecks(), &archive); !errors.Is(err, support.ErrDaemonRunning) {
		t.Fatalf("Backup = %v, want ErrDaemonRunning", err)
	}
	if archive.Len() != 0 {
		t.Error("a refused backup wrote output")
	}
}

func linkTestArchive(t *testing.T) []byte {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("creating a symlink needs a privilege Windows does not grant by default")
	}
	dir := t.TempDir()
	writeTree(t, dir, managedFiles())
	return backupOf(t, dir)
}

func TestRestoreRefusesADataDirectoryThatIsALink(t *testing.T) {
	archive := linkTestArchive(t)
	target := t.TempDir()
	writeTree(t, target, map[string]string{"auth/credentials.sealed": "current"})
	link := filepath.Join(t.TempDir(), "stem")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if _, err := support.Restore(bytes.NewReader(archive), link, restoreTime(), license.LoadFromDir); err == nil {
		t.Fatal("Restore followed a symlinked data directory")
	}
	if got := readTree(t, target)["auth/credentials.sealed"]; got != "current" {
		t.Errorf("auth/credentials.sealed = %q, the link's target was changed", got)
	}
}

func TestRestoreRefusesAManagedFileThatIsALink(t *testing.T) {
	archive := linkTestArchive(t)
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "auth/credentials.sealed")); err != nil {
		t.Fatal(err)
	}

	if _, err := support.Restore(bytes.NewReader(archive), dir, restoreTime(), license.LoadFromDir); err == nil {
		t.Fatal("Restore replaced a link")
	}
	if got, _ := os.ReadFile(outside); string(got) != "outside" {
		t.Errorf("the link's target was written: %q", got)
	}
}

func TestRestoreRefusesALinkedCertsDirectory(t *testing.T) {
	archive := linkTestArchive(t)
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "certs")); err != nil {
		t.Fatal(err)
	}

	if _, err := support.Restore(bytes.NewReader(archive), dir, restoreTime(), license.LoadFromDir); err == nil {
		t.Fatal("Restore wrote through a linked certs directory")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("files were written outside the data directory: %v", entries)
	}
}

// A backup may hold a pairing file that this Stem does not know. The rest is
// restored, and the secret in the file is not left on the computer.
func TestARestoreLeavesOutAnUnknownPairingFile(t *testing.T) {
	var archive bytes.Buffer
	backup := supportbundle.NewBackup(&archive)
	if err := backup.Add("backup.json", []byte(`{"format":1,"leftOut":{"runs":0,"campaigns":0}}`)); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"update.json": `{}`, "session/reflector.json": `{"secret":"old"}`, "session/devices/a-b.json": `{"secret":"odd"}`,
	} {
		if err := backup.Add(name, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := backup.Close(); err != nil {
		t.Fatal(err)
	}
	target := realTempDir(t)
	restored, err := support.Restore(&archive, target, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	got := readTree(t, target)
	if got["update.json"] != `{}` {
		t.Errorf("restored %v, want update.json", keys(got))
	}
	slices.Sort(restored.Skipped)
	if want := []string{"session/devices/a-b.json", "session/reflector.json"}; !slices.Equal(restored.Skipped, want) {
		t.Errorf("left out %v, want %v", restored.Skipped, want)
	}
	for name := range got {
		if pairing.InDir(name) {
			t.Errorf("SECURITY: %s was restored", name)
		}
	}
}

// A backup replaces the devices, so the secrets of the ones there were must go.
func TestARestoreLeavesNoPairingOfADeviceItReplaced(t *testing.T) {
	trust := processTrust(t)
	pairedWith := func(name string) (string, string) {
		dir := realTempDir(t)
		devices, openErr := device.Open(dir, trust)
		saved, addErr := devices.Add(device.Target{Name: name, Address: "192.0.2.10", Port: 3842})
		_, code, codeErr := pairing.NewStore(realTempDir(t), trust).Create("192.0.2.10:3842", 0)
		if err := errors.Join(
			openErr, addErr, codeErr, pairing.NewStore(dir, trust).SaveDevice(saved.ID, code),
		); err != nil {
			t.Fatal(err)
		}
		return dir, saved.ID
	}
	source, x := pairedWith("X")
	target, _ := pairedWith("Y")
	restored, err := support.Restore(bytes.NewReader(backupOf(t, source)), target, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	if ids, listErr := pairing.NewStore(target, trust).Devices(); listErr != nil || !slices.Equal(ids, []string{x}) {
		t.Errorf("SECURITY: pairings %v, %v; want only %s", ids, listErr, x)
	}
}

// Two reflectors must not go on answering to one code without anybody knowing, so
// a pairing that came out of a backup says so until it is replaced.
func TestARestoredPairingWorksAndSaysWhereItCameFrom(t *testing.T) {
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	first, second := realTempDir(t), realTempDir(t)
	made, _, err := pairing.NewStore(first, trust).Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := support.Restore(bytes.NewReader(backupOf(t, first)), second, restoreTime(), license.LoadFromDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(restored.Previous) })
	if !restored.Pairing {
		t.Error("the restore does not say that it brought a pairing")
	}

	store := pairing.NewStore(second, trust)
	kept, err := store.Load()
	if err != nil {
		t.Fatalf("the restored pairing cannot be read: %v", err)
	}
	if kept.Fingerprint != made.Fingerprint || !kept.Restored || made.Restored {
		t.Errorf("restored %+v, want the first computer's pairing, marked as restored", kept)
	}
	if names := entryNames(t, backupOf(t, second)); slices.Contains(names, pairing.RestoredFile) {
		t.Errorf("a backup carries the mark: %v", names)
	}
	if _, _, err = store.Create("192.0.2.11:3842", 0); err != nil {
		t.Fatal(err)
	}
	if kept, err = store.Load(); err != nil || kept.Restored {
		t.Errorf("after a new code: %+v %v, want no mark", kept, err)
	}
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
