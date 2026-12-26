// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/MustardSeedNetworks/roots/pkg/fleet"
	"golang.org/x/term"
)

const openCommandName = "open"

// openCmd opens the running daemon's page in the default browser. The app-menu
// entry, Start Menu shortcut and Stem.app run it.
func openCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(openCommandName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, `Usage: stem open

Find the Stem running on this computer and open its page in the default
browser, on whichever port it bound (8444, or the next free port up to 8453).
Before the administrator account exists the page is first-run setup.

From a terminal it reports what it found. From a menu, where printed output
goes unseen, it always opens the browser: at the running Stem, or at Stem's
default address, where the browser shows that the page cannot be reached or
that its certificate is not trusted.

Exit status:
  0  opened, or printed the address when there is no browser to open it in
  1  Stem is not running, or the browser did not start
  2  could not tell: a service answered with a certificate this computer does
     not trust`)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		err := fmt.Errorf("unexpected argument %q", fs.Arg(0))
		_, _ = fmt.Fprintf(stderr, "stem open: %v\n", err)
		return err
	}

	interactive := term.IsTerminal(int(os.Stdout.Fd()))
	err := fleet.Launch(context.Background(), fleet.Stem, "localhost", stdout, interactive, openHints(runtime.GOOS))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stem open: %v\n", err)
	}
	return openExit(err)
}

// openExit gives a failed launch the exit status `stem status` would: stopped
// and could-not-tell stay apart.
func openExit(err error) error {
	if errors.Is(err, fleet.ErrUnverified) {
		return withExitCode(statusError, err)
	}
	return err
}

// openHints say how to start Stem and trust its certificate on goos.
func openHints(goos string) fleet.Hints {
	switch goos {
	case "windows":
		return fleet.Hints{
			Start:     "Start the service with `stem service start` in a terminal opened as administrator, then run `stem open` again.",
			InstallCA: "Trust Stem's certificate with `stem install-ca` in a terminal opened as administrator, then run `stem open` again.",
		}
	case "darwin":
		return fleet.Hints{
			Start:     "Start the service with `sudo launchctl kickstart system/com.stem`, then run `stem open` again.",
			InstallCA: "Trust Stem's certificate with `sudo stem install-ca`, then run `stem open` again.",
		}
	default:
		return fleet.Hints{
			Start:     "Start the service with `sudo systemctl start stem`, then run `stem open` again.",
			InstallCA: "Trust Stem's certificate with `sudo stem install-ca`, then run `stem open` again.",
		}
	}
}
