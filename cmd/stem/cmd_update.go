// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/update"
	"github.com/MustardSeedNetworks/roots/pkg/winservice"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/support"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

const updateCommandName = "update"

const updateUsage = `Usage: stem update [--source SOURCE]
       stem update --mode off|check|automatic [--source SOURCE]
       stem update --scheduled
       stem update --settle

Install the newest stem release in place, or set the update mode. Run it as
root (Administrator on Windows). Settings > Updates does the same from the
browser.

Modes:
  check      look for a newer release every 6 hours and show it, with its
             release notes and an Install button, in Settings > Updates
             (the default; first-run setup records on or off)
  automatic  as check, and the daily update timer installs a newer release
             unattended
  off        make no update request at all: the air-gapped choice

Nothing calls out before first-run setup is complete, whatever the mode.

Every release is verified offline against its signature, checksum and build
provenance before anything is touched; there is no way to skip a check. The
running version's release is verified too, so a failed update rolls back
without the network: the state directory is copied before the install and
restored with the previous version if the new one is not healthy within 60
seconds. Only a newer version is ever installed.

After a successful update the previous release and the state from before it
are kept as a rollback point, and Settings > Updates offers Roll back. A
rollback restores both, so everything saved since the update is discarded,
except the update mode.

An update never stops a test run. It waits: an Install or Roll back request,
or an automatic install that a run blocked, stays queued and runs as soon as
the last run ends. A reflector that is
the only run and has reflected nothing for a minute is paused for an install
and started again with the same settings afterwards.

The update triggers run --scheduled (the stem-update timer and path units on
Linux, com.stem.update on macOS, the scheduled task on Windows). It acts only
when an administrator pressed Install or Roll back, or the mode is
automatic, and otherwise exits before any network call.

A power failure can cut an update off. The boot trigger runs --settle, which
finishes the update or puts the previous version back: every five minutes, the first
time two minutes after a start (on macOS at the start, on Windows only then). It
installs nothing else and uses no network. "stem update" does the same first, by
hand. --settle exits 0 when the host ends up on one whole version, the previous
one included, and 1 when it could not be settled.

Sources:
  github                  the GitHub releases of this product (default)
  https://mirror/stem     a mirror laid out as <base>/vX.Y.Z/<asset>, naming
                          its newest tag in <base>/latest
  /srv/stem-releases      an air-gapped directory with the same layout,
                          on Windows for example C:\stem-releases

Flags:`

// updateCmd installs the newest verified release in place, or sets the
// update mode (ADR-0012).
func updateCmd(args []string) error {
	fs := flag.NewFlagSet(updateCommandName, flag.ContinueOnError)
	var (
		mode, source string
		scheduled    bool
		settle       bool
		unfinished   bool
	)
	fs.StringVar(&mode, "mode", "",
		`Set the update mode: "off", "check" (check and notify) or "automatic" (install unattended)`)
	fs.StringVar(&source, "source", "",
		`Where releases come from: "github", an https:// mirror, or an absolute directory`)
	fs.BoolVar(&scheduled, "scheduled", false,
		"Run as the update triggers do: install only what is due, from the saved source")
	fs.BoolVar(&settle, "settle", false,
		"Run as the boot trigger does: finish an update that was cut off, and nothing else")
	fs.BoolVar(
		&unfinished,
		"unfinished",
		false,
		"Only say whether an update or a rollback was cut off: exit 3 when one has to be finished, 4 when that cannot be told, 0 when none has",
	)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(os.Stderr, updateUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cli, err := updateCLI(os.Stdout)
	if err != nil && unfinished {
		err = fmt.Errorf("%w: %w", update.ErrCannotTell, err)
	}
	if err == nil {
		err = cli.Run(ctx, update.Args{
			Mode:       update.Mode(mode),
			ModeSet:    set["mode"],
			Source:     source,
			SourceSet:  set["source"],
			Scheduled:  scheduled,
			Settle:     settle,
			Unfinished: unfinished,
		})
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "stem update: %v\n", err)
	}
	return updateStatus(err)
}

// updateStatus gives an unfinished update, and one that cannot be told, the exit
// statuses the package scripts refuse a removal on.
func updateStatus(err error) error {
	switch {
	case errors.Is(err, update.ErrUnfinished):
		return withExitCode(update.ExitUnfinished, err)
	case errors.Is(err, update.ErrCannotTell):
		return withExitCode(update.ExitCannotTell, err)
	default:
		return err
	}
}

// updateCLI is stem's update verb: roots runs it, stem supplies its data
// directory, its setup state, its health check and its words.
func updateCLI(out io.Writer) (update.CLI, error) {
	dataDir, blocked := updateDataDir()
	trust, err := auth.Trust(dataDir)
	if err != nil {
		return update.CLI{}, err
	}
	product := updatepolicy.Product()
	// Stem writes its log itself there, where launchd does not know of it.
	product.ServiceLog = filepath.Join(dataDir, "logs", "stem.log")
	return update.CLI{
		Product:       product,
		Running:       version.GetVersion(),
		DataDir:       dataDir,
		DataDirTrust:  trust,
		LockDir:       dataDir,
		Blocked:       blocked,
		ServiceDirs:   updateServiceDirs(dataDir).all(),
		SetupComplete: setupComplete(dataDir),
		DaemonHealth:  update.ServiceHealth(dataDir, servedPin(dataDir)),
		Log:           slog.Default(),
		Out:           out,
		Redact:        support.NewRedactor(),
		Messages: update.Messages{
			RunActive:       "a test or reflector run is active; stop it from the web UI and run the update again",
			ReplaceSettings: "run `stem update --mode off|check|automatic` or choose a mode in Settings > Updates.",
			Describe:        describeUpdateSettings,
		},
	}, nil
}

// updateDataDir is the installed service's data directory. A Windows service that
// was given a STEM_DATA_DIR of its own keeps it in the registry, and the update
// task runs without it. The error says that it could not be read; the directory is
// the packaged one then.
func updateDataDir() (string, error) {
	if os.Getenv("STEM_DATA_DIR") == "" {
		env, err := winservice.InstalledEnvironment(updatepolicy.Product().WindowsService)
		if dir := winservice.Setting(env, "STEM_DATA_DIR"); dir != "" || err != nil {
			return cmp.Or(dir, daemonconn.PackagedDataDir()), err
		}
	}
	return daemonconn.ServiceDataDir(), nil
}

// updateServiceDirs are the directories the installed Windows service starts on. Its
// own setting for the certificates comes before this process's environment, as it
// does for the service. Settings that cannot be read are updateDataDir's to report.
func updateServiceDirs(dataDir string) installedDirs {
	env, _ := winservice.InstalledEnvironment(updatepolicy.Product().WindowsService)
	certs := cmp.Or(winservice.Setting(env, "STEM_TLS_CERTS_DIR"), os.Getenv("STEM_TLS_CERTS_DIR"))
	return installedDirsOn(dataDir, certs)
}

func describeUpdateSettings(settings update.Settings) string {
	switch settings.Mode {
	case update.ModeAutomatic:
		return "Updates are installed automatically, from " + settings.ShownSource() + "."
	case update.ModeCheck:
		return "stem checks for updates and shows them, from " + settings.ShownSource() +
			"; installs wait for an administrator."
	case update.ModeOff:
	}
	return "Updates are off: stem makes no update request."
}

// setupComplete is the update gate's setup predicate for the verb, which runs
// as root beside the daemon: it reads the credential store under dataDir on
// every call, so it sees a claim the daemon made after the verb started, and
// never creates the store. `stem setup link` asks the same question. The
// packaged Linux daemon owns its data directory as its own account, which the
// read trusts as well.
func setupComplete(dataDir string) func() (bool, error) {
	return func() (bool, error) {
		paths, err := auth.PathsFor(dataDir)
		if err != nil {
			return false, err
		}
		trust, err := auth.Trust(dataDir)
		if err != nil {
			return false, err
		}
		trust = readerTrust(paths.Store, trust)
		return credstore.ClaimedAt(paths.Store, credstore.Options{Trust: trust})
	}
}

// servedPin is the fingerprint of the certificate the daemon on dataDir serves,
// from the descriptor it published.
func servedPin(dataDir string) func() (string, error) {
	return func() (string, error) {
		descriptor, err := daemonconn.Read(dataDir)
		return descriptor.TLSFingerprint, err
	}
}
