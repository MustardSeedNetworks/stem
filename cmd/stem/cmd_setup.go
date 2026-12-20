// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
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
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem setup [--username NAME] (--generate-password | --password-stdin)
       stem setup link [--open] [--wait DURATION] [--host HOST] [--port PORT]
       stem setup reset

Create the administrator account without the browser, for a headless or
scripted install. A generated password is printed once; reading from
standard input takes its first line as the password. The data directory is
STEM_DATA_DIR, else the packaged location.

Stop the service first: the command takes the lock the daemon holds and refuses
while it is held. Run as root or as the service account; root takes on the
data directory's owner, so the service can read what is written. A daemon that
is already set up is refused: reset a forgotten password with recovery from the
sign-in page.

stem setup link prints the first-run link, https://localhost:8444/setup#code=...,
for the installed service, reading its one-time setup code so the operator never
has to; with --open it shows the page in the browser of the user at the console
and prints no code. --wait gives a service that has just started time to write
its code. stem setup reset removes the service's setup-code directory so the
service recreates it under its own account when it next starts; the packages run
it with the service stopped. Both run as root, or from an elevated prompt on
Windows. setup link exits 3 when the administrator account already exists, 4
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
		username: *username, generate: *generate, fromStdin: *fromStdin, extraArgs: fs.NArg(),
	}, daemonconn.ServiceDataDir(), stdin, stdout)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem setup: %v\n", err)
	}
	return err
}

type setupOptions struct {
	username            string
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

	if err = claimDataDir(ctx, dataDir, opts.username, plaintext); err != nil {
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

// claimDataDir claims the credential store under dataDir, holding the instance
// lock so it cannot race a running daemon claiming it through the setup page.
func claimDataDir(ctx context.Context, dataDir, username, plaintext string) error {
	if err := actAsDataDirOwner(dataDir); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create the data directory: %w", err)
	}
	lock, err := instance.Acquire(dataDir)
	if err != nil {
		if held, ok := errors.AsType[*instance.HeldError](err); ok {
			return fmt.Errorf("%w; stop the service first, or finish setup in the browser", held)
		}
		return fmt.Errorf("lock the data directory: %w", err)
	}
	defer func() { _ = lock.Release() }()

	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		return err
	}
	trust, err := auth.Trust()
	if err != nil {
		return err
	}
	store, err := auth.OpenStore(paths, trust)
	if err != nil {
		return err
	}
	if err = auth.Claim(ctx, store, username, plaintext); err != nil {
		if errors.Is(err, credstore.ErrClaimed) {
			return fmt.Errorf("the administrator account is already set up; "+
				"reset a forgotten password with recovery from the sign-in page: %w", err)
		}
		return err
	}
	return nil
}
