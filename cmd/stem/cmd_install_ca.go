// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"
	"github.com/MustardSeedNetworks/foundation/pkg/truststore"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

const (
	// installCACommandName is the CLI subcommand name. Used for both
	// command dispatch and operator-facing hint messages so they stay
	// in sync.
	installCACommandName = "install-ca"

	// installCATimeoutSeconds is the timeout for individual platform
	// utility invocations (`security`, `update-ca-certificates`, etc.).
	installCATimeoutSeconds = 30

	// stemWebPort is the port the daemon serves on, for the verification
	// command install-ca prints.
	stemWebPort = 8444
)

// installCAUsage is the help printed before the flag list.
const installCAUsage = `Usage: stem install-ca [flags]

Install stem's self-signed root certificate into the operating system's
trust store so browsers stop showing the "not secure" warning when
visiting the stem UI over HTTPS. To trust it in the browser you are using,
open Settings > Daemon > Trust this certificate instead; that needs no command.
install-ca is for this host's own store, which curl and other local clients read.

The certificate is the one the daemon serves, found the way the daemon finds
it: STEM_TLS_CERTS_DIR, else the installed service's certs directory
(/usr/local/stem/certs on macOS, /var/lib/stem/certs on Linux,
%ProgramData%\stem\certs on Windows). It never reads the working directory.
It is a single-tier self-signed root: both the leaf served on the TLS
handshake and its own issuer.

Start the service once before install-ca so the certificate exists. When the
daemon runs with --host <address>, give install-ca the same --host: the
certificate then names that address, and install-ca trusts only the
certificate the daemon generates for it.

Supported platforms:
  macOS    System Keychain (requires sudo)
  Linux    System CA bundle via update-ca-certificates / update-ca-trust
  Windows  LocalMachine\Root (requires elevated shell)

Verification:
  stem install-ca --print-fingerprint
  curl -k https://localhost:8444/__version | jq -r .tlsFingerprint
The two values must match.

Flags:
`

// installCACmd is the entry point for the `stem install-ca` subcommand.
func installCACmd(args []string) error {
	return runInstallCA(args, api.CertLocator(), os.Stdout, os.Stderr)
}

// runInstallCA runs install-ca against locator, the same one the daemon
// chooses its certificate directory from. An explicit --cert overrides it.
// --host is stem's own flag: the daemon's bind address, which its certificate
// names when it is one specific IP address.
func runInstallCA(args []string, locator httpserver.Locator, stdout, stderr io.Writer) error {
	err := parseAndRunInstallCA(args, locator, stdout)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
	}
	return err
}

func parseAndRunInstallCA(args []string, locator httpserver.Locator, stdout io.Writer) error {
	f, host, err := parseInstallCA(args, stdout)
	if err != nil || f == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(
		context.Background(), installCATimeoutSeconds*time.Second)
	defer cancel()
	cli := truststore.CLI{
		Program: "stem",
		Usage:   installCAUsage,
		Options: func(certFile string) (truststore.CAOptions, error) {
			locator.CertFile = certFile
			return caOptions(locator, host), nil
		},
	}
	return cli.Exec(ctx, stdout, *f)
}

// parseInstallCA parses foundation's install-ca flags plus stem's --host. -h
// writes the help to stdout and returns no flags and no error.
func parseInstallCA(args []string, stdout io.Writer) (*truststore.Flags, string, error) {
	fs := flag.NewFlagSet("stem "+installCACommandName, flag.ContinueOnError)
	// flag would print its own error and the usage to stderr; the error is
	// returned instead, and the usage is printed only when asked for.
	fs.SetOutput(io.Discard)
	var f truststore.Flags
	f.Register(fs)
	host := fs.String("host", "", "the address the daemon binds with stem web --host (default: every address)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprint(stdout, installCAUsage)
			fs.SetOutput(stdout)
			fs.PrintDefaults()
			return nil, "", nil
		}
		return nil, "", installCAUsageError(err.Error())
	}
	if fs.NArg() > 0 {
		return nil, "", installCAUsageError(fmt.Sprintf("unexpected argument %q", fs.Arg(0)))
	}
	return &f, *host, nil
}

func installCAUsageError(msg string) error {
	return fmt.Errorf("%w: %s (see `stem %s -h`)", truststore.ErrUsage, msg, installCACommandName)
}

// caOptions is everything stem tells install-ca. Cert is the listener's own
// options for the daemon bound to host, so only exactly the certificate stem generates for this host is
// trusted. Record keeps root's copy of what was trusted in a root-only
// directory, so uninstall and a re-trust after the daemon replaced its pair
// remove that root, never a file the service can write. On Windows the record
// is not under %ProgramData%\stem, which the service account can modify.
func caOptions(locator httpserver.Locator, host string) truststore.CAOptions {
	return truststore.CAOptions{
		Product:   "stem",
		Locator:   locator,
		StartHint: "stem web",
		Port:      stemWebPort,
		Cert:      api.CertOptions(host),
		Record: truststore.Record{Dir: truststore.RecordDir(httpserver.ServiceDirNames{
			Darwin: "Stem", Linux: "stem", Windows: `Mustard Seed Networks\Stem`,
		})},
	}
}
