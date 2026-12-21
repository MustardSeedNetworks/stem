// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/release"

	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

const updateCommandName = "update"

// updateCmd installs the newest verified release in place, or sets the
// update mode (ADR-0012).
func updateCmd(args []string) error {
	fs := flag.NewFlagSet(updateCommandName, flag.ContinueOnError)
	var opts updateOptions
	fs.StringVar(&opts.mode, "mode", "",
		`Set the update mode: "off", "check" (check and notify) or "automatic" (install unattended)`)
	fs.StringVar(&opts.source, "source", "",
		`Where releases come from: "github", an https:// mirror, or an absolute directory`)
	fs.BoolVar(&opts.scheduled, "scheduled", false,
		"Run as the update triggers do: install only what is due, from the saved source")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(os.Stderr, `Usage: stem update [--source SOURCE]
       stem update --mode off|check|automatic [--source SOURCE]
       stem update --scheduled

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
except the update mode. Windows keeps no rollback point yet.

An update never stops a test or reflector run. It waits: an Install or Roll
back request stays queued and runs as soon as the last run ends, and an
automatic install waits for the next daily run.

The update triggers run --scheduled (the stem-update timer and path units on
Linux, com.stem.update on macOS, the scheduled task on Windows). It acts only
when an administrator pressed Install or Roll back, or the mode is
automatic, and otherwise exits before any network call.

Sources:
  github                  the GitHub releases of this product (default)
  https://mirror/stem     a mirror laid out as <base>/vX.Y.Z/<asset>, naming
                          its newest tag in <base>/latest
  /srv/stem-releases      an air-gapped directory with the same layout

Flags:`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	err := runUpdateCommand(os.Stdout, opts, set, fs.Args())
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "stem update: %v\n", err)
	}
	return err
}

type updateOptions struct {
	mode      string
	source    string
	scheduled bool
}

func runUpdateCommand(out io.Writer, opts updateOptions, set map[string]bool, rest []string) error {
	settingsFlags := set["mode"]
	switch {
	case len(rest) > 0:
		return fmt.Errorf("unexpected argument %q", rest[0])
	case opts.scheduled && (settingsFlags || set["source"]):
		return errors.New("--scheduled takes no other flag: it installs from the saved source")
	case !update.Privileged():
		return errors.New("run this as root (Administrator on Windows): " +
			"the update installs a package and restarts the service, and the triggers run as root")
	}
	log := slog.Default()
	dataDir := daemonconn.ServiceDataDir()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch {
	case settingsFlags:
		return changeUpdateSettings(out, log, dataDir, opts, set)
	case opts.scheduled:
		return scheduledUpdate(
			ctx,
			log,
			dataDir,
			version.GetVersion(),
			setupComplete(dataDir),
			func(source string) error {
				_, err := installUpdate(ctx, log, dataDir, version.GetVersion(), source)
				return err
			},
		)
	}
	// The settings gate every callout, a --source one too, so a file that
	// cannot be used stops the update here with the way to fix it.
	settings, err := update.LoadSettings(dataDir)
	if err != nil {
		return unusableSettings(err)
	}
	source := opts.source
	if source == "" {
		source = settings.SourceSpec()
	}
	return manualUpdate(out, func() (string, error) {
		return installUpdate(ctx, log, dataDir, version.GetVersion(), source)
	})
}

// manualUpdate runs an operator's `stem update` and says how it ended. Being
// up to date is an answer, not an error, even while a run holds the lock: the
// updater compares versions before it waits for the run.
func manualUpdate(out io.Writer, install func() (string, error)) error {
	installed, err := install()
	switch {
	case errors.Is(err, update.ErrNotNewer):
		_, _ = fmt.Fprintf(out, "Already up to date: %v\n", err)
		return nil
	case errors.Is(err, update.ErrRunActive):
		return errors.New("a test or reflector run is active; stop it from the web UI and run the update again")
	case errors.Is(err, update.ErrHeld):
		_, _ = fmt.Fprintln(out,
			"The newest release was rolled back on this host; install it again from Settings > Updates.")
		return nil
	case err != nil:
		return err
	}
	_, _ = fmt.Fprintf(out, "Updated to %s.\n", installed)
	return nil
}

// changeUpdateSettings saves the update mode and source. A settings file it
// cannot read is replaced: this is how an operator repairs one.
func changeUpdateSettings(
	out io.Writer, log *slog.Logger, dataDir string, opts updateOptions, set map[string]bool,
) error {
	if set["source"] {
		if _, err := release.ParseSource(
			opts.source, updatepolicy.Product().Repository, http.DefaultClient,
		); err != nil {
			return err
		}
	}
	if set["mode"] {
		if err := (update.Settings{Mode: update.Mode(opts.mode)}).Validate(); err != nil {
			return fmt.Errorf("--mode: %w", err)
		}
	}
	previous, err := update.LoadSettings(dataDir)
	if err != nil {
		if !set["mode"] {
			return fmt.Errorf("%w; give --mode to rewrite it", err)
		}
		log.Warn("the unreadable update settings are replaced", "event", "update.settings_replaced", "error", err)
		previous = update.Settings{Mode: update.ModeOff}
	}
	settings := applyUpdateFlags(previous, opts, set)
	if err = update.SaveSettings(dataDir, settings); err != nil {
		return err
	}
	log.Info("update settings changed", "event", "update.settings_changed", "user", "root",
		"mode", settings.Mode, "previous_mode", previous.Mode, "source", settings.SourceSpec())
	_, _ = fmt.Fprintln(out, describeUpdateSettings(settings))
	return nil
}

func applyUpdateFlags(settings update.Settings, opts updateOptions, set map[string]bool) update.Settings {
	if set["mode"] {
		settings.Mode = update.Mode(opts.mode)
	}
	if set["source"] {
		settings.Source = opts.source
	}
	return settings
}

func describeUpdateSettings(settings update.Settings) string {
	switch settings.Mode {
	case update.ModeAutomatic:
		return "Updates are installed automatically, from " + settings.SourceSpec() + "."
	case update.ModeCheck:
		return "stem checks for updates and shows them, from " + settings.SourceSpec() +
			"; installs wait for an administrator."
	case update.ModeOff:
	}
	return "Updates are off: stem makes no update request."
}

// scheduledUpdate is what the triggers run. It decides from the data
// directory alone, before any network call, whether anything is due: a
// rollback request whatever the mode, since it calls out nowhere, an install
// request or the automatic mode only while updates are on. A request made
// while a run is active is left in place: the daemon raises it again when
// the last run ends, so it runs then.
func scheduledUpdate(
	ctx context.Context, log *slog.Logger, dataDir, running string,
	setupComplete func() (bool, error), install func(source string) error,
) error {
	trigger, settings, dropped, err := update.Due(dataDir, setupComplete)
	if dropped {
		log.InfoContext(ctx, "an install request was dropped: updates are off or setup is not complete",
			"event", "update.skipped", "reason", "off")
	}
	if err != nil {
		// Due fails closed on settings it cannot use: nothing calls out.
		if _, loadErr := update.LoadSettings(dataDir); loadErr != nil {
			return unusableSettings(loadErr)
		}
		return err
	}
	if trigger == update.TriggerNone {
		return nil
	}
	held, err := runLockHeld(dataDir)
	if err != nil {
		return err
	}
	if held {
		log.InfoContext(ctx, "a run is active; the update waits for it to end",
			"event", "update.skipped", "reason", "run_active")
		return update.SaveStatus(dataDir, update.StatusFor(time.Now(), running, "", update.ErrRunActive))
	}
	log.InfoContext(ctx, "update due", "event", "update.due", "trigger", string(trigger))
	err = install(settings.SourceSpec())
	switch {
	case errors.Is(err, update.ErrNotNewer), errors.Is(err, update.ErrHeld):
		return nil
	case errors.Is(err, update.ErrRunActive):
		log.InfoContext(ctx, "a run started; the update waits for it to end",
			"event", "update.skipped", "reason", "run_active")
		return nil
	}
	return err
}

// unusableSettings explains an update settings file that cannot be used.
// One written before update modes, or edited by hand, is read but refused;
// pre-v1 there is no migration, so the fix is to choose the mode again.
func unusableSettings(err error) error {
	if errors.Is(err, update.ErrMode) || classify.Cause(err) == nil {
		return fmt.Errorf("the update settings must be chosen again, so nothing calls out: "+
			"run `stem update --mode off|check|automatic` or choose a mode in Settings > Updates (%w)", err)
	}
	return err
}

// runLockHeld reports whether the daemon holds the run lock, without waiting
// and without keeping it. A lock file the probe creates as root is given to
// the data directory's owner by the guard itself.
func runLockHeld(dataDir string) (bool, error) {
	release, err := update.NewRunGuard(dataDir).Acquire()
	if errors.Is(err, update.ErrRunLockHeld) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	release()
	return false, nil
}

// installUpdate runs one verified in-place update from source and records
// its outcome for the Settings notice.
func installUpdate(ctx context.Context, log *slog.Logger, dataDir, running, source string) (string, error) {
	installed, err := runUpdater(ctx, log, dataDir, running, source)
	if statusErr := update.SaveStatus(
		dataDir, update.StatusFor(time.Now(), running, installed, err),
	); statusErr != nil {
		log.WarnContext(ctx, "could not record the update outcome", "error", statusErr)
	}
	return installed, err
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
		trust, err := auth.Trust()
		if err != nil {
			return false, err
		}
		trust = readerTrust(paths.Store, trust)
		return credstore.ClaimedAt(paths.Store, credstore.Options{Trust: trust})
	}
}

// runUpdater runs the updater, which takes the install or rollback request
// once it holds the run lock. A failure before that point takes the request too, so
// a request still causes at most one attempt.
func runUpdater(ctx context.Context, log *slog.Logger, dataDir, running, source string) (string, error) {
	updater, err := newUpdater(ctx, log, dataDir, running, source)
	if err != nil {
		_, _, takeErr := update.TakeRequest(dataDir)
		return "", errors.Join(err, takeErr)
	}
	return updater.Run(ctx)
}

func newUpdater(ctx context.Context, log *slog.Logger, dataDir, running, source string) (*update.Updater, error) {
	product := updatepolicy.Product()
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return nil, fmt.Errorf("locate this binary: %w", err)
	}
	method, err := update.Detect(ctx, update.ExecRunner, product, runtime.GOOS, exe)
	if err != nil {
		return nil, err
	}
	gate, err := update.CalloutGate(dataDir, setupComplete(dataDir))
	if err != nil {
		return nil, err
	}
	src, err := release.ParseSource(source, product.Repository, &http.Client{Transport: gate.Transport(nil)})
	if err != nil {
		return nil, err
	}
	verifier, err := release.NewVerifier(product.Policy())
	if err != nil {
		return nil, err
	}
	health := daemonHealth(dataDir)
	if runtime.GOOS == "windows" && !update.HasService(method) {
		health = binaryHealth(exe)
	}
	return &update.Updater{
		Product:  product,
		Verifier: verifier,
		Source:   src,
		Method:   method,
		DataDir:  dataDir,
		Running:  running,
		GOARCH:   runtime.GOARCH,
		Health:   health,
		Log:      log,
	}, nil
}

// daemonHealth checks the restarted service through its own API, trusting
// the certificate its descriptor names: it must report the expected version
// with the web UI embedded.
func daemonHealth(dataDir string) func(context.Context, string) error {
	return func(ctx context.Context, want string) error {
		client, err := daemonclient.Open(dataDir)
		if err != nil {
			return err
		}
		build, err := client.Build(ctx)
		if err != nil {
			return err
		}
		if got := strings.TrimPrefix(build["version"], "v"); got != want {
			return fmt.Errorf("the service reports version %q", got)
		}
		if build["uiBuildHash"] == "" {
			return errors.New("the service reports no uiBuildHash: its web UI is not embedded")
		}
		return nil
	}
}

// binaryHealth runs the installed binary's version command. A Windows install
// with no service has no daemon to ask, so the binary itself is all there is
// to check.
func binaryHealth(exe string) func(context.Context, string) error {
	return func(ctx context.Context, want string) error {
		out, err := update.ExecRunner(ctx, exe, "version")
		if err != nil {
			return err
		}
		first, _, _ := strings.Cut(string(out), "\n")
		if !strings.HasSuffix(strings.TrimSpace(first), " "+want) {
			return fmt.Errorf("the installed binary reports %q", strings.TrimSpace(first))
		}
		return nil
	}
}
