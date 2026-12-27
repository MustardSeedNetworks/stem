// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/instance"

	"github.com/MustardSeedNetworks/roots/pkg/supportbundle"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

// stateDir is a data directory holding the state a backup carries and some it
// does not, with STEM_DATA_DIR pointing at it.
func stateDir(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "stem")
	for name, content := range map[string]string{
		"certs/server.crt": "CERT",
		"certs/server.key": "KEY",
		"setup/setup-code": "never archived",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	account, err := credstore.Open(filepath.Join(dir, "auth"), credstore.Options{Trust: trust})
	if err == nil {
		err = account.Claim("admin", "hash")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range update.NeverExported() {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(sentinelUndoneLog), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("STEM_DATA_DIR", dir)
	return dir
}

func archiveEntries(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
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

func TestBackupCmdWritesAnOwnerOnlyArchive(t *testing.T) {
	stateDir(t)
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")

	var stdout bytes.Buffer
	if err := backupCmd([]string{"-o", archive}, &stdout, io.Discard); err != nil {
		t.Fatalf("backupCmd: %v", err)
	}

	got := strings.Join(archiveEntries(t, archive), ",")
	if got != "backup.json,auth/credential.key,auth/credentials.sealed,certs/server.crt,certs/server.key" {
		t.Errorf("archive entries = %s", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(archive)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("archive mode = %v, want 0600", info.Mode().Perm())
		}
	}
	if !strings.Contains(stdout.String(), archive) {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestBackupCmdNamesACertificateItDoesNotTake(t *testing.T) {
	stateDir(t)
	elsewhere := t.TempDir()
	for dir, want := range map[string]bool{
		elsewhere: true,
		"":        false,
		filepath.Join(os.Getenv(dataDirEnv), "certs"): false,
	} {
		t.Setenv(certsDirEnv, dir)
		var stdout bytes.Buffer
		archive := filepath.Join(t.TempDir(), "stem.tar.gz")
		if err := backupCmd([]string{"-o", archive}, &stdout, io.Discard); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(stdout.String(), "certificate and key in "+elsewhere); got != want {
			t.Errorf("%s=%q: printed %q", certsDirEnv, dir, &stdout)
		}
	}
}

func TestBackupCmdNamesTheOperatorsCertificateFiles(t *testing.T) {
	stateDir(t)
	inside, outside := filepath.Join(os.Getenv(dataDirEnv), "certs"), t.TempDir()
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	cert, key := filepath.Join(inside, "site.crt"), filepath.Join(outside, "site.key")
	for _, file := range []string{cert, key} {
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(certFileEnv, cert)
	t.Setenv(keyFileEnv, key)
	var stdout bytes.Buffer
	if err := backupCmd([]string{"-o", filepath.Join(t.TempDir(), "stem.tar.gz")}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), key+" is not in it") || strings.Contains(stdout.String(), cert) {
		t.Errorf("printed %q; want the key named, and not the certificate, which is in the archive", &stdout)
	}
}

// A person must hear of what is missing, at the backup and at the restore.
func TestBackupAndRestoreSayWhatWasLeftOut(t *testing.T) {
	dir := stateDir(t)
	for name, content := range map[string]string{
		"runs/stem-0a-1.json": `{"format":2,"id":"stem-0a-1"}`, "campaigns/C1.json": "damaged",
		"reflector.json.unread-20261226T080000Z": strings.Repeat("x", support.MaxReflectorBytes+1),
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	certs := t.TempDir()
	t.Setenv(certsDirEnv, certs)
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")
	var backedUp, restored bytes.Buffer
	if err := backupCmd([]string{"-o", archive}, &backedUp, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := restoreCmd([]string{archive}, &restored, io.Discard); err != nil {
		t.Fatal(err)
	}
	for command, said := range map[string]string{"backup": backedUp.String(), "restore": restored.String()} {
		for _, want := range []string{"runs: 1, campaigns: 1", "room for", `".unread-"`} {
			if !strings.Contains(said, want) {
				t.Errorf("stem %s does not say %q:\n%s", command, want, said)
			}
		}
	}
	if !strings.Contains(backedUp.String(), "certificate and key in "+certs) {
		t.Errorf("stem backup does not name the certificate that is elsewhere:\n%s", &backedUp)
	}
}

// A restored daemon would have no sign-in, or not the report key that customers know.
func TestBackupStopsAtAnAccountOrReportKeyThatCannotBeUsed(t *testing.T) {
	for _, name := range []string{support.SignIn, "auth/credential.key", report.KeyRelPath} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t)
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
				t.Fatal(err)
			}
			named := path
			if name == "auth/credential.key" { // the account is what it opens
				named = filepath.Join(dir, filepath.FromSlash(support.SignIn))
			}
			var stderr bytes.Buffer
			err := backupCmd([]string{"-o", filepath.Join(t.TempDir(), "b.tar.gz")}, io.Discard, &stderr)
			if err == nil || !strings.Contains(stderr.String(), named) ||
				!strings.Contains(stderr.String(), "run this again") {
				t.Errorf("backup = %v, and says %q", err, stderr.String())
			}
		})
	}
}

func TestBackupTakesALicenseAccountAndReportKeyThatWork(t *testing.T) {
	dir := stateDir(t)
	if err := licenseCmd([]string{"--trial"}); err != nil {
		t.Fatal(err)
	}
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = report.OpenSigner(dir, trust); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	var stdout bytes.Buffer
	if err = backupCmd([]string{"-o", archive}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout.String(), "Not checked") {
		t.Errorf("a file was not checked:\n%s", stdout.String())
	}
	entries := archiveEntries(t, archive)
	for _, name := range []string{license.FileName, support.SignIn, report.KeyRelPath} {
		if !slices.Contains(entries, name) {
			t.Errorf("the backup is without %s: %v", name, entries)
		}
	}
}

// The term ran out, and it is still the license of this computer.
func TestBackupTakesAnExpiredLicense(t *testing.T) {
	dir := stateDir(t)
	begun := time.Now().AddDate(-1, 0, 0)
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
	if manager, err := license.LoadFromDir(dir); err != nil || manager.IsTrialValid() {
		t.Fatalf("the trial has not expired: %v", err)
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	var stdout bytes.Buffer
	if err := backupCmd([]string{"-o", archive}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(archiveEntries(t, archive), license.FileName) ||
		strings.Contains(stdout.String(), "The license") {
		t.Errorf("the license is not in the backup, or it says something about it:\n%s", stdout.String())
	}
}

// After a move the license is still that of the old computer, and a backup is needed most.
func TestBackupIsMadeWithoutALicenseOfAnotherComputer(t *testing.T) {
	dir := stateDir(t)
	path := filepath.Join(dir, license.FileName)
	if err := os.WriteFile(path, []byte("sealed for another computer"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	var backedUp, restored bytes.Buffer
	if err := backupCmd([]string{"-o", archive}, &backedUp, io.Discard); err != nil {
		t.Fatal(err)
	}
	if entries := archiveEntries(t, archive); slices.Contains(entries, license.FileName) {
		t.Errorf("the backup carries it: %v", entries)
	}
	if err := os.WriteFile(path, []byte("the one of this computer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := restoreCmd([]string{archive}, &restored, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "the one of this computer" {
		t.Errorf("the license after the restore = %q, %v", got, err)
	}
	for want, said := range map[string]string{
		"The license is not in this backup": backedUp.String(), "made without a license": restored.String(),
	} {
		if !strings.Contains(said, want) {
			t.Errorf("it does not say %q:\n%s", want, said)
		}
	}
}

// foreignBackup is a backup made on another computer, which could open its license.
func foreignBackup(t *testing.T) string {
	t.Helper()
	source := stateDir(t)
	if err := os.WriteFile(filepath.Join(source, license.FileName), []byte("sealed there"), 0o600); err != nil {
		t.Fatal(err)
	}
	var backup bytes.Buffer
	if _, err := support.Backup(source, nil, &backup); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	if err := os.WriteFile(archive, backup.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return archive
}

// The license page says it too, but who restores is at the terminal.
func TestRestoreSaysWhatBecameOfALicenseOfAnotherComputer(t *testing.T) {
	const foreign, kept = "belongs to another computer, so this one runs as Free (Reflector) until you enter a " +
		"license key for it in Settings > License.", "The license on this computer stays"
	archive := foreignBackup(t)
	for name, tc := range map[string]struct {
		own            bool
		says, saysNone string
	}{
		"without a license of its own": {false, foreign, kept},
		"with one":                     {true, kept, foreign},
	} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t)
			manager, err := license.LoadFromDir(dir)
			if err != nil || tc.own && !manager.StartTrial().Success {
				t.Fatalf("no trial for this computer: %v", err)
			}
			var stdout bytes.Buffer
			if err = restoreCmd([]string{archive}, &stdout, io.Discard); err != nil {
				t.Fatal(err)
			}
			if said := stdout.String(); !strings.Contains(said, tc.says) || strings.Contains(said, tc.saysNone) {
				t.Errorf("it does not say %q alone:\n%s", tc.says, said)
			}
		})
	}
}

// The file may be good: only this account cannot tell.
func TestBackupNamesWhatItCouldNotCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a mode keeps nobody out on Windows")
	}
	dir := stateDir(t)
	if err := os.Chmod(filepath.Join(dir, "auth"), 0o777); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	var stdout bytes.Buffer
	if err := backupCmd([]string{"-o", archive}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(archiveEntries(t, archive), support.SignIn) {
		t.Error("the backup is without the file")
	}
	if !strings.Contains(stdout.String(), "Not checked: "+filepath.Join(dir, filepath.FromSlash(support.SignIn))) {
		t.Errorf("it does not name the file:\n%s", stdout.String())
	}
}

func TestBackupCmdNeverOverwrites(t *testing.T) {
	stateDir(t)
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")
	if err := os.WriteFile(archive, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := backupCmd([]string{"-o", archive}, io.Discard, io.Discard)
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit status = %d (err %v)", got, err)
	}
	if content, _ := os.ReadFile(archive); string(content) != "precious" {
		t.Errorf("the existing archive was changed: %q", content)
	}
}

func TestTwoArchivesInTheSameSecond(t *testing.T) {
	for name, tt := range map[string]struct {
		run    func(args []string, stdout, stderr io.Writer) error
		prefix string
	}{
		"backup":         {run: backupCmd, prefix: "stem-backup-"},
		"support-bundle": {run: supportBundleCmd, prefix: "stem-support-"},
	} {
		t.Run(name, func(t *testing.T) {
			stateDir(t)
			t.Chdir(t.TempDir())
			// The clock stands still in here: only a sleep would move it.
			synctest.Test(t, func(t *testing.T) {
				stem := tt.prefix + time.Now().UTC().Format(archiveStamp)
				for _, want := range []string{stem + ".tar.gz", stem + "-2.tar.gz", stem + "-3.tar.gz"} {
					var stdout bytes.Buffer
					if err := tt.run(nil, &stdout, io.Discard); err != nil {
						t.Fatal(err)
					}
					wantArchive(t, want, stdout.String())
				}
			})
		})
	}
}

// wantArchive checks that a command wrote the archive name and said so.
func wantArchive(t *testing.T, name, said string) {
	t.Helper()
	if !strings.Contains(said, name) {
		t.Errorf("printed %q, want it to name %s", said, name)
	}
	if info, err := os.Stat(name); err != nil || info.Size() == 0 {
		t.Errorf("%s: %v, %v; want an archive", name, info, err)
	}
}

func TestBackupCmdLeavesNoHalfWrittenArchive(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")

	var stderr bytes.Buffer
	err := backupCmd([]string{"-o", archive}, io.Discard, &stderr)
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit status = %d (err %v)", got, err)
	}
	if _, statErr := os.Stat(archive); statErr == nil {
		t.Error("a failed backup left its archive behind")
	}
	if !strings.Contains(stderr.String(), "no stem state found") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestBackupCmdNeedsTheOutputDirectory(t *testing.T) {
	stateDir(t)
	err := backupCmd([]string{"-o", filepath.Join(t.TempDir(), "missing", "b.tar.gz")}, io.Discard, io.Discard)
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit status = %d (err %v)", got, err)
	}
}

func TestBackupCmdTakesNoPositionalArgument(t *testing.T) {
	stateDir(t)
	err := backupCmd([]string{"stem.tar.gz"}, io.Discard, io.Discard)
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit status = %d (err %v)", got, err)
	}
}

func TestRestoreCmdRoundTripKeepsThePreviousState(t *testing.T) {
	dir := stateDir(t)
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")
	sealed, err := os.ReadFile(filepath.Join(dir, "auth/credentials.sealed"))
	if err != nil {
		t.Fatal(err)
	}
	if err = backupCmd([]string{"-o", archive}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "auth/credentials.sealed"), []byte("drifted"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	if err = restoreCmd([]string{archive}, &stdout, io.Discard); err != nil {
		t.Fatalf("restoreCmd: %v", err)
	}
	for _, want := range []string{"The runs in the backup were added", "API tokens are not restored"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("restore does not say %q:\n%s", want, stdout.String())
		}
	}

	got, _ := os.ReadFile(filepath.Join(dir, "auth/credentials.sealed"))
	if !bytes.Equal(got, sealed) {
		t.Errorf("auth/credentials.sealed = %q", got)
	}
	matches, _ := filepath.Glob(dir + ".pre-restore-*")
	if len(matches) != 1 {
		t.Fatalf("pre-restore copies = %v", matches)
	}
	kept, _ := os.ReadFile(filepath.Join(matches[0], "auth/credentials.sealed"))
	if string(kept) != "drifted" {
		t.Errorf("the pre-restore copy holds %q", kept)
	}
	if !strings.Contains(stdout.String(), matches[0]) {
		t.Errorf("stdout does not name the pre-restore copy: %q", stdout.String())
	}
}

func TestRestoreCmdRefusedWhileTheDaemonRuns(t *testing.T) {
	dir := stateDir(t)
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")
	if err := backupCmd([]string{"-o", archive}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	lock, err := instance.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	var stderr bytes.Buffer
	err = restoreCmd([]string{archive}, io.Discard, &stderr)
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit status = %d (err %v)", got, err)
	}
	if !strings.Contains(stderr.String(), "the daemon is running") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRestoreCmdRefusesATraversingArchive(t *testing.T) {
	dir := stateDir(t)
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "../evil", Typeflag: tar.TypeReg, Mode: 0o600, Size: 1}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gz.Close()
	archive := filepath.Join(t.TempDir(), "evil.tar.gz")
	if err := os.WriteFile(archive, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	err := restoreCmd([]string{archive}, io.Discard, &stderr)
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit status = %d (err %v)", got, err)
	}
	if !strings.Contains(stderr.String(), "refusing archive") {
		t.Errorf("stderr = %q", stderr.String())
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(dir), "evil")); statErr == nil {
		t.Error("the traversing entry was written")
	}
}

func TestRestoreCmdBadInvocations(t *testing.T) {
	stateDir(t)
	for _, args := range [][]string{nil, {"a", "b"}, {filepath.Join(t.TempDir(), "missing.tar.gz")}, {"--nope"}} {
		err := restoreCmd(args, io.Discard, io.Discard)
		if got := exitCodeOf(err); got != exitError {
			t.Errorf("restore %v: exit status = %d (err %v)", args, got, err)
		}
	}
}

func TestRestoreCmdWarnsOfAPairingInUseTwice(t *testing.T) {
	const warning = "Replace the code on one of"
	dir := stateDir(t)
	if out := backUpAndRestore(t); strings.Contains(out, warning) {
		t.Errorf("warned without a pairing: %s", out)
	}
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = pairing.NewStore(dir, trust).Create("192.0.2.10:3842", 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second) // a second restore within the same second is refused
	if out := backUpAndRestore(t); !strings.Contains(out, warning) {
		t.Errorf("no warning of a second reflector with the same code: %s", out)
	}
}

func TestRestoreCmdSaysWhichPairingFilesItLeftOut(t *testing.T) {
	stateDir(t)
	var archive, logged, stdout bytes.Buffer
	backup := supportbundle.NewBackup(&archive)
	if err := errors.Join(
		backup.Add("backup.json", []byte(`{"format":1,"leftOut":{}}`)), backup.Add("update.json", []byte("{}")),
		backup.Add("session/unknown.json", []byte("{}")), backup.Close(),
	); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "stem.tar.gz")
	if err := os.WriteFile(file, archive.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	if err := restoreCmd([]string{file}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "does not know them: 1") {
		t.Errorf("output: %s", stdout.String())
	}
	if text := logged.String(); !strings.Contains(text, "restore.pairing_skipped") ||
		!strings.Contains(text, "session/unknown.json") {
		t.Errorf("log: %s", text)
	}
}

func backUpAndRestore(t *testing.T) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "stem.tar.gz")
	if err := backupCmd([]string{"-o", archive}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if err := restoreCmd([]string{archive}, &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	return stdout.String()
}
