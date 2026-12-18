// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/MustardSeedNetworks/foundation/pkg/instance"
	"github.com/MustardSeedNetworks/foundation/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

const setupCommandName = "setup"

// setupCmd creates the administrator account without the browser, for a
// headless or scripted install.
func setupCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(setupCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("username", setupcode.DefaultUsername, "Administrator username")
	generate := fs.Bool("generate-password", false, "Generate a random password and print it once")
	fromStdin := fs.Bool("password-stdin", false, "Read the password from the first line of standard input")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem setup [--username NAME] (--generate-password | --password-stdin)

Create the administrator account without the browser, for a headless or
scripted install. A generated password is printed once; reading from
standard input takes its first line as the password. The data directory is
STEM_DATA_DIR, else the packaged location.

Stop the service first: the command takes the lock the daemon holds and refuses
while it is held. Run as root or as the service account; root takes on the
data directory's owner, so the service can read what is written. On Windows,
run it from an elevated prompt: the service's data directory gets SYSTEM and
Administrators only, never your own account. A daemon that
is already set up is refused: reset a forgotten password with recovery from the
sign-in page.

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
	trust, err := auth.Trust(dataDir)
	if err != nil {
		return err
	}
	store, err := auth.OpenStore(paths, trust)
	if err != nil {
		return err
	}
	if err = auth.Claim(ctx, store, username, plaintext); err != nil {
		if errors.Is(err, auth.ErrAlreadyClaimed) {
			return fmt.Errorf("%w; reset a forgotten password with recovery from the sign-in page", err)
		}
		return err
	}
	return nil
}
