// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

const (
	backupCommandName  = "backup"
	restoreCommandName = "restore"
)

// backupCmd archives the daemon's state.
func backupCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(backupCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	output := fs.String("output", "", "Archive to write (default: stem-backup-<time>.tar.gz in the current directory)")
	fs.StringVar(output, "o", "", "Archive to write (shorthand)")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem backup [-o FILE]

Archive the daemon's state: the administrator credential, the reflector and
update settings, the saved devices, the link speeds that were entered, the TLS
certificate and key, the report signing key, the license, the run history and the
campaigns. The data directory is STEM_DATA_DIR, else the installed service's.

Settings that Stem cannot read stop the backup, and the message names the file
and the way on. Runs and campaigns that it cannot read are left out and counted.

Stop the daemon first: a copy taken under a running daemon is not a backup, so
the command takes the lock the daemon holds and refuses while it is held. The
TLS pair is read from <data directory>/certs, where the packaged services keep
it; a daemon started from another working directory keeps its own.

The archive holds credentials and a private key and is written owner-only. It
is never overwritten, and the instance lock and the first-run and recovery
tokens are not in it. Nor are API tokens, or campaigns that have yet to start:
an old backup could bring back one you revoked or cancelled since. Two backups
of unchanged state are byte-identical.

Flags:`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	err := runBackup(*output, fs.NArg(), stdout)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem backup: %v\n", err)
	}
	return err
}

func runBackup(output string, extraArgs int, stdout io.Writer) error {
	if extraArgs > 0 {
		return errors.New("backup takes no arguments; name the archive with -o")
	}
	dataDir := daemonconn.ServiceDataDir()
	var left support.LeftOut
	archive, err := writeArchive(output, "stem-backup", time.Now(), func(file *os.File) error {
		var backupErr error
		left, backupErr = support.Backup(dataDir, api.CheckReflectorSettings, file)
		return backupErr
	})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "State in %s backed up to %s\n"+
		"API tokens, and campaigns that have yet to start, are not in it.\n", dataDir, archive)
	if cert, key := operatorPair(); cert != "" {
		for _, file := range []string{cert, key} {
			if !inCertsOf(dataDir, file) {
				_, _ = fmt.Fprintf(stdout, "The TLS file %s is not in it. Copy that file yourself.\n", file)
			}
		}
	} else if dir := certsElsewhere(dataDir); dir != "" {
		_, _ = fmt.Fprintf(stdout, "The TLS certificate and key in %s are not in it. Copy that folder yourself.\n", dir)
	}
	if left != (support.LeftOut{}) {
		_, _ = fmt.Fprintf(
			stdout,
			"Left out, because this version of Stem cannot read them: runs: %d, campaigns: %d.\n"+
				"Their files stay in %s.\n",
			left.Runs,
			left.Campaigns,
			dataDir,
		)
	}
	return nil
}

// inCertsOf reports whether file is in dataDir's certificate directory, which the
// archive takes. A link in there to a file elsewhere is not: the archive leaves it out.
func inCertsOf(dataDir, file string) bool {
	certs, certsErr := filepath.EvalSymlinks(filepath.Join(dataDir, "certs"))
	target, fileErr := filepath.EvalSymlinks(file)
	if certsErr != nil || fileErr != nil {
		return false
	}
	rel, err := filepath.Rel(certs, target)
	return err == nil && filepath.IsLocal(rel)
}

// certsElsewhere is the certificate directory that STEM_TLS_CERTS_DIR names when it is
// not the one in dataDir, which the archive takes.
func certsElsewhere(dataDir string) string {
	dir := os.Getenv(certsDirEnv)
	if dir == "" {
		return ""
	}
	if same, err := securedir.SameFile(dir, filepath.Join(dataDir, "certs")); err == nil && same {
		return ""
	}
	return dir
}

// restoreCmd replaces the daemon's state with an archive written by backup.
func restoreCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(restoreCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem restore ARCHIVE

Replace the daemon's state with an archive written by "stem backup". Run it as
root, or as the service account, with the daemon stopped.

The restore is refused while the daemon is running: it takes the same lock the
daemon holds for its whole life, and keeps it until it is done. Before anything
is replaced the current state is copied beside the data directory
(<data directory>.pre-restore-<time>), and the archive is checked in full first,
so a refused archive changes nothing. A backup of a later version is refused.
So is an archive with an entry that is not part of a stem backup, or that names
a path outside the data directory.

The runs in the archive are added to those already on this host. Stem keeps the
newest 500 when it starts.

Restored files take the data directory's owner and are readable by it alone.

API tokens are in no backup, and a restore removes the ones on this machine:
create new ones under Settings > Account.

Flags:`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	err := runRestore(fs.Args(), stdout)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem restore: %v\n", err)
	}
	return err
}

func runRestore(args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("restore takes exactly one argument: the archive")
	}
	archive, err := openArchive(args[0])
	if err != nil {
		return err
	}
	defer func() { _ = archive.Close() }()

	dataDir := daemonconn.ServiceDataDir()
	restored, err := support.Restore(archive, dataDir, time.Now())
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(
		stdout,
		"State restored from %s into %s\nThe previous state is kept at %s\n"+
			"The runs in the backup were added to the ones already here. Stem keeps the newest 500.\n"+
			"API tokens are not restored. Create new ones.\n",
		args[0],
		dataDir,
		restored.Previous,
	)
	if left := restored.LeftOut; left != (support.LeftOut{}) {
		_, _ = fmt.Fprintf(stdout, "The backup was made without runs and campaigns that Stem could not read: "+
			"runs: %d, campaigns: %d.\nTheir files stayed on the computer it was made on.\n", left.Runs, left.Campaigns)
	}
	if left := len(restored.Skipped); left > 0 {
		logging.Warn("Pairing files in the backup were left out",
			"event", "restore.pairing_skipped", "names", restored.Skipped)
		_, _ = fmt.Fprintf(
			stdout,
			"Pairing files left out, because this version of Stem does not know them: %d\n",
			left,
		)
	}
	if restored.Pairing {
		_, _ = fmt.Fprint(stdout, `
The backup holds this reflector's pairing. If the computer it came from is still
in use, both now answer to the same pairing code. Replace the code on one of
them: on its Reflector page, choose "Replace the pairing code".
`)
	}
	return nil
}
