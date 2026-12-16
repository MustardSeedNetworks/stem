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

// installCAFlags holds the parsed command-line flags for install-ca.
type installCAFlags struct {
	certPath         string
	uninstall        bool
	printFingerprint bool
}

// parseInstallCAFlags extracts the install-ca command flags.
func parseInstallCAFlags(args []string) (installCAFlags, error) {
	fs := flag.NewFlagSet(installCACommandName, flag.ContinueOnError)
	certPath := fs.String("cert", "",
		"Path to the PEM-encoded certificate to install (default: the installed service's certificate)")
	uninstall := fs.Bool("uninstall", false,
		"Remove stem's certificate from the OS trust store")
	printFingerprint := fs.Bool("print-fingerprint", false,
		"Print the SHA-256 fingerprint of the certificate and exit without modifying the trust store")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(os.Stderr, `Usage: stem install-ca [flags]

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

Start the service once before install-ca so the certificate exists.

Supported platforms:
  macOS    System Keychain (requires sudo)
  Linux    System CA bundle via update-ca-certificates / update-ca-trust
  Windows  LocalMachine\Root (requires elevated shell)

Verification:
  stem install-ca --print-fingerprint
  curl -k https://localhost:8444/__version | jq -r .tlsFingerprint
The two values must match.

Flags:`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return installCAFlags{}, err
	}
	return installCAFlags{
		certPath:         *certPath,
		uninstall:        *uninstall,
		printFingerprint: *printFingerprint,
	}, nil
}

// installCACmd is the entry point for the `stem install-ca` subcommand.
func installCACmd(args []string) error {
	return runInstallCA(args, api.CertLocator(), os.Stdout, os.Stderr)
}

// runInstallCA runs install-ca against locator, the same one the daemon
// chooses its certificate directory from. An explicit --cert overrides it.
func runInstallCA(args []string, locator httpserver.Locator, stdout, stderr io.Writer) error {
	flags, err := parseInstallCAFlags(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	locator.CertFile = flags.certPath
	opts := caOptions(locator)

	ctx, cancel := context.WithTimeout(
		context.Background(), installCATimeoutSeconds*time.Second)
	defer cancel()

	switch {
	case flags.printFingerprint:
		err = truststore.PrintFingerprint(stdout, opts)
	case flags.uninstall:
		err = truststore.UninstallCA(ctx, stdout, opts)
	default:
		err = truststore.InstallCA(ctx, stdout, opts)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
	}
	return err
}

// caOptions is everything stem tells install-ca. Cert is the listener's own
// options, so only exactly the certificate stem generates for this host is
// trusted. Record keeps root's copy of what was trusted in a root-only
// directory, so uninstall and a re-trust after the daemon replaced its pair
// remove that root, never a file the service can write. On Windows the record
// is not under %ProgramData%\stem, which the service account can modify.
func caOptions(locator httpserver.Locator) truststore.CAOptions {
	return truststore.CAOptions{
		Product:   "stem",
		Locator:   locator,
		StartHint: "stem web",
		Port:      stemWebPort,
		Cert:      api.CertOptions(),
		Record: truststore.Record{Dir: truststore.RecordDir(httpserver.ServiceDirNames{
			Darwin: "Stem", Linux: "stem", Windows: `Mustard Seed Networks\Stem`,
		})},
	}
}
