// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

const setupCommandName = "setup"

// setupCmd creates the administrator account without the browser, for a
// headless or scripted install.
func setupCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && (args[0] == setupLinkVerb || args[0] == setupResetVerb) {
		return setupInstallerCmd(args[0], daemonconn.ServiceDataDir(), args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet(setupCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("username", setupcode.DefaultUsername, "Administrator username")
	generate := fs.Bool("generate-password", false, "Generate a random password and print it once")
	fromStdin := fs.Bool("password-stdin", false, "Read the password from the first line of standard input")
	updates := fs.String("updates", string(setupcode.UpdatesOn),
		`Check for updates: "on" (check and notify) or "off" (never call out, for an air-gapped install)`)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem setup [--username NAME] [--updates on|off]
                  (--generate-password | --password-stdin)
       stem setup link [--open] [--wait DURATION] [--host HOST] [--port PORT]
       stem setup reset

Create the administrator account without the browser, for a headless or
scripted install. A generated password is printed once; reading from
standard input takes its first line as the password. --updates is the choice
the setup page asks for: on (the default) checks for newer releases and shows
them in Settings > Updates, off never calls out. Settings > Updates and
stem update --mode change it later. The data directory is STEM_DATA_DIR, else
the installed service's.

Stop the service first: the command takes the lock the daemon holds and refuses
while it is held. Run as root or as the service account; root takes on the
data directory's owner, so the service can read what is written. On Windows,
run it in a terminal opened as administrator. A daemon that is already set up is refused:
reset a forgotten password with recovery from the sign-in page.

stem setup link prints the first-run link, https://localhost:8444/setup#code=...,
for the installed service, reading its one-time setup code so the operator never
has to; with --open it shows the page in the browser of the user at the console
and prints no code. --wait gives a service that has just started time to write
its code. stem setup reset removes the service's setup-code directory so the
service recreates it under its own account when it next starts; the packages run
it with the service stopped. Both run as root, or on Windows in a terminal
opened as administrator. setup link exits 3 when the administrator account already exists, 4
when there is no current code (the service is not running or its code expired)
and 5 when nobody is signed in at the console.

Flags:`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	err := runSetup(context.Background(), setupOptions{
		username: *username, updates: setupcode.Updates(*updates),
		generate: *generate, fromStdin: *fromStdin, extraArgs: fs.NArg(),
	}, daemonconn.ServiceDataDir(), stdin, stdout)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem setup: %v\n", err)
	}
	return err
}

type setupOptions struct {
	username            string
	updates             setupcode.Updates
	generate, fromStdin bool
	extraArgs           int
}

var errSetupFlags = errors.New("give exactly one of --generate-password and --password-stdin")

func runSetup(ctx context.Context, opts setupOptions, dataDir string, stdin io.Reader, stdout io.Writer) error {
	switch {
	case opts.extraArgs > 0:
		return errors.New("setup takes no arguments")
	case opts.generate == opts.fromStdin:
		return errSetupFlags
	}
	if err := opts.updates.Validate(); err != nil {
		return fmt.Errorf("--updates: %w", err)
	}

	var plaintext string
	var err error
	if opts.generate {
		plaintext, err = setupcode.GeneratePassword()
	} else {
		plaintext, err = setupcode.ReadPassword(stdin)
	}
	if err != nil {
		return fmt.Errorf("read the password: %w", err)
	}

	if err = claimDataDir(ctx, dataDir, opts.username, plaintext, opts.updates); err != nil {
		return err
	}
	if opts.generate {
		_, _ = fmt.Fprintf(stdout, "Administrator %q created. Password (shown once, store it now):\n%s\n",
			opts.username, plaintext)
	} else {
		_, _ = fmt.Fprintf(stdout, "Administrator %q created.\n", opts.username)
	}
	return nil
}

// claimDataDir claims the credential store under dataDir with the update
// choice, holding the instance lock so it cannot race a running daemon
// claiming it through the setup page. The choice is saved before the claim:
// a missing choice reads as on, so saving after would leave a moment in which
// an Off install could call out.
func claimDataDir(ctx context.Context, dataDir, username, plaintext string, updates setupcode.Updates) error {
	trust, err := auth.Trust(dataDir)
	if err != nil {
		return err
	}
	// An update that was cut off can leave the credentials missing here, and a
	// claim would then make a second administrator. This is the last moment to
	// ask: past the next step the process is the service account, which cannot
	// read the record of an update.
	if err = updatepolicy.RefuseUnsettled(dataDir, trust); err != nil {
		return err
	}
	if err = actAsDataDirOwner(dataDir); err != nil {
		return err
	}
	if err = ensureDataDir(dataDir, trust); err != nil {
		return err
	}
	lock, err := instance.Acquire(dataDir)
	if err != nil {
		if held, ok := errors.AsType[*instance.HeldError](err); ok {
			return fmt.Errorf("%w; stop the service first, or finish setup in the browser", held)
		}
		return fmt.Errorf("lock the data directory: %w", err)
	}
	defer func() { _ = lock.Release() }()
	// Again, for what the service account can see. The updater does not take this
	// lock yet, so an update can still have begun since (F-129).
	if err = update.CheckState(updatepolicy.Product(), dataDir); err != nil {
		return err
	}

	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		return err
	}
	store, err := auth.OpenStore(paths, trust)
	if err != nil {
		return err
	}
	// An install that is already set up keeps its update choice.
	claimed, err := store.Claimed()
	if err != nil {
		return err
	}
	if claimed {
		return alreadySetUp(credstore.ErrClaimed)
	}
	beforeClaim := func() error {
		// Before the claim too, so a failure here leaves no account whose
		// generated password was never shown. The lock keeps a daemon from
		// writing a new code.
		if clearErr := clearSetupCode(paths.Setup, trust); clearErr != nil {
			return fmt.Errorf("clear the setup code: %w", clearErr)
		}
		if saveErr := update.SaveSetupChoice(dataDir, updates); saveErr != nil {
			return fmt.Errorf("save the update choice: %w", saveErr)
		}
		return nil
	}
	if err = auth.Claim(ctx, store, username, plaintext, beforeClaim); err != nil {
		if errors.Is(err, credstore.ErrClaimed) {
			return alreadySetUp(err)
		}
		return err
	}
	return nil
}

// ensureDataDir creates a missing data directory with a protected descriptor,
// for `stem setup` and, run elevated, `stem service install`. An existing one
// is left alone: the packages gave it its owner and access, and the Windows
// service verifies it at every start. It is not verified here because the
// daemon's private key on Windows is readable by SYSTEM alone, so an
// Administrators token cannot open it to check, and securedir fails closed on
// what it cannot read.
func ensureDataDir(dir string, trust securedir.Options) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("data directory %s: %w", dir, err)
	}
	canonical, err := securedir.Canonical(abs, trust)
	if err != nil {
		return fmt.Errorf("data directory %s: %w", dir, err)
	}
	if exists, existsErr := dirEntryExists(canonical); exists || existsErr != nil {
		return existsErr
	}
	if err = securedir.Ensure(canonical, trust); err != nil {
		return fmt.Errorf("create data directory %s: %w", canonical, err)
	}
	return nil
}

// dirEntryExists reports whether path names anything, without following a link.
func dirEntryExists(path string) (bool, error) {
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err == nil {
		defer func() { _ = parent.Close() }()
		_, err = parent.Lstat(filepath.Base(path))
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("data directory %s: %w", path, err)
	}
	return true, nil
}

// clearSetupCode removes the code a daemon left in dir for the setup page. That
// daemon is gone, so the code can no longer claim anything.
func clearSetupCode(dir string, trust securedir.Options) error {
	codes, err := setupcode.New(dir, setupcode.DefaultTTL, setupcode.Options{Trust: trust, FileName: ""})
	if err != nil {
		return err
	}
	return codes.Prepare()
}

func alreadySetUp(err error) error {
	return fmt.Errorf("the administrator account is already set up; "+
		"reset a forgotten password with recovery from the sign-in page: %w", err)
}
