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

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

const updateCommandName = "update"

// updateCmd installs the newest verified release in place, or sets the
// update opt-ins (ADR-0012).
func updateCmd(args []string) error {
	fs := flag.NewFlagSet(updateCommandName, flag.ContinueOnError)
	var opts updateOptions
	fs.StringVar(&opts.check, "check", "",
		`Turn update checking "on" or "off"; off also turns automatic installs off`)
	fs.StringVar(&opts.automatic, "automatic", "",
		`Turn automatic installs "on" or "off"; on needs checking on`)
	fs.StringVar(&opts.source, "source", "",
		`Where releases come from: "github", an https:// mirror, or an absolute directory`)
	fs.BoolVar(&opts.scheduled, "scheduled", false,
		"Run as the update triggers do: install only what is due, from the saved source")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(os.Stderr, `Usage: stem update [--source SOURCE]
       stem update --check on|off [--automatic on|off] [--source SOURCE]
       stem update --scheduled

Install the newest stem release in place, or turn update checking and
automatic installs on or off. Run it as root (Administrator on Windows).
Settings > Updates does the same from the browser.

Both opt-ins are off on a new install, and while both are off stem makes no
update request at all. With --check on the service looks for a newer
release every 6 hours and Settings > Updates shows it, with an Install
button. With --automatic on, which needs --check on, the daily update timer
installs a newer release unattended.

Every release is verified offline against its signature, checksum and build
provenance before anything is touched; there is no way to skip a check. The
running version's release is verified too, so a failed update rolls back
without the network: the state directory is copied before the install and
restored with the previous version if the new one is not healthy within 60
seconds. Only a newer version is ever installed.

An update never stops a test or reflector run. It waits: an Install request
stays queued and runs as soon as the last run ends, and an automatic install
waits for the next daily run.

The update triggers run --scheduled (the stem-update timer and path units on
Linux, com.stem.update on macOS, the scheduled task on Windows). It
installs only when an administrator pressed Install or automatic installs are
on, and otherwise exits before any network call.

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
	check     string
	automatic string
	source    string
	scheduled bool
}

func runUpdateCommand(out io.Writer, opts updateOptions, set map[string]bool, rest []string) error {
	settingsFlags := set["check"] || set["automatic"]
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
	source := opts.source
	if source == "" {
		settings, err := update.LoadSettings(dataDir)
		if err != nil {
			return err
		}
		source = settings.SourceSpec()
	}
	installed, err := installUpdate(ctx, log, dataDir, version.GetVersion(), source)
	switch {
	case errors.Is(err, update.ErrNotNewer):
		_, _ = fmt.Fprintf(out, "Already up to date: %v\n", err)
		return nil
	case errors.Is(err, update.ErrRunActive):
		return errors.New("a test or reflector run is active; stop it from the web UI and run the update again")
	case err != nil:
		return err
	}
	_, _ = fmt.Fprintf(out, "Updated to %s.\n", installed)
	return nil
}

// changeUpdateSettings saves the opt-ins. Automatic installs need checking
// on; turning checking off turns them off too, so the saved pair is always
// one the daemon and the triggers agree on.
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
	previous, err := update.LoadSettings(dataDir)
	if err != nil {
		return err
	}
	settings, err := applyUpdateFlags(previous, opts, set)
	if err != nil {
		return err
	}
	if err = update.SaveSettings(dataDir, settings); err != nil {
		return err
	}
	log.Info("update settings changed", "event", "update.settings_changed", "user", "root",
		"check", settings.Check, "automatic", settings.Automatic,
		"previous_check", previous.Check, "previous_automatic", previous.Automatic,
		"source", settings.SourceSpec())
	_, _ = fmt.Fprintln(out, describeUpdateSettings(settings))
	return nil
}

func applyUpdateFlags(settings update.Settings, opts updateOptions, set map[string]bool) (update.Settings, error) {
	if set["check"] {
		on, err := parseOnOff("--check", opts.check)
		if err != nil {
			return settings, err
		}
		settings.Check = on
		if !on {
			settings.Automatic = false
		}
	}
	if set["automatic"] {
		on, err := parseOnOff("--automatic", opts.automatic)
		if err != nil {
			return settings, err
		}
		settings.Automatic = on
	}
	if settings.Automatic && !settings.Check {
		return settings, errors.New("automatic installs need checking on: add --check on")
	}
	if set["source"] {
		settings.Source = opts.source
	}
	return settings, nil
}

func parseOnOff(flagName, value string) (bool, error) {
	switch value {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf(`%s takes "on" or "off", not %q`, flagName, value)
}

func describeUpdateSettings(settings update.Settings) string {
	switch {
	case settings.Automatic:
		return "Update checking and automatic installs are on, from " + settings.SourceSpec() + "."
	case settings.Check:
		return "Update checking is on, from " + settings.SourceSpec() + "; automatic installs are off."
	}
	return "Update checking and automatic installs are off: stem makes no update request."
}

// scheduledUpdate is what the triggers run. It decides from the data
// directory alone, before any network call, whether anything is due. A
// request made while a run is active is left in place: the daemon raises it
// again when the last run ends, so it installs then.
func scheduledUpdate(
	ctx context.Context, log *slog.Logger, dataDir, running string,
	setupComplete func() (bool, error), install func(source string) error,
) error {
	settings, err := update.LoadSettings(dataDir)
	if err != nil {
		return err
	}
	_, pending, err := update.PendingRequest(dataDir)
	if err != nil {
		return err
	}
	if due := settings.Automatic || (pending && settings.CallsOut()); !due {
		// Nothing is due. Due drops a request left after checking was
		// turned off, so it cannot install later.
		_, _, dropped, dueErr := update.Due(dataDir, setupComplete)
		if dropped {
			log.InfoContext(ctx, "an install request was dropped: checking for updates is off",
				"event", "update.skipped", "reason", "off")
		}
		return dueErr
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
	trigger, settings, _, err := update.Due(dataDir, setupComplete)
	if err != nil || trigger == update.TriggerNone {
		return err
	}
	log.InfoContext(ctx, "update due", "event", "update.due", "trigger", string(trigger))
	err = install(settings.SourceSpec())
	switch {
	case errors.Is(err, update.ErrNotNewer):
		return nil
	case errors.Is(err, update.ErrRunActive):
		log.InfoContext(ctx, "a run started; the update waits for it to end",
			"event", "update.skipped", "reason", "run_active")
		return nil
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

// runUpdater runs the updater, which takes the install request once it
// holds the run lock. A failure before that point takes the request too, so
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
