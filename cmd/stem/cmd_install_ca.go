// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
visiting the stem UI over HTTPS.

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
	return runInstallCA(args, api.CertLocator(), hostTrustStore(), os.Stdout, os.Stderr)
}

// trustedRecordName is the copy install-ca keeps of the certificate it last
// trusted, next to the certificate. The daemon replaces its pair (an expiry, a
// pair from before foundation v0.29.2 that was not name-constrained), and the
// trust store holds the old bytes: removal has to name what was trusted, not
// what is served now.
const trustedRecordName = "trusted-root.crt"

// trustedRecordMode keeps the record as private as the directory it is in.
const trustedRecordMode = 0o600

// runInstallCA runs install-ca against locator, the same one the daemon
// chooses its certificate directory from. An explicit --cert overrides it.
func runInstallCA(args []string, locator httpserver.Locator, store trustStore, stdout, stderr io.Writer) error {
	flags, err := parseInstallCAFlags(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	locator.CertFile = flags.certPath
	opts := truststore.CAOptions{
		Product:   "stem",
		Locator:   locator,
		StartHint: "stem web",
		Port:      stemWebPort,
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), installCATimeoutSeconds*time.Second)
	defer cancel()

	switch {
	case flags.printFingerprint:
		err = truststore.PrintFingerprint(stdout, opts)
	case flags.uninstall:
		err = store.uninstallRecorded(ctx, opts, stdout)
	default:
		err = store.installRecorded(ctx, opts, stdout)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
	}
	return err
}

// trustStore is the OS trust store as install-ca uses it: foundation's
// InstallCA and UninstallCA, which a test replaces because the real ones need
// root and change the host.
type trustStore struct {
	install   func(context.Context, io.Writer, truststore.CAOptions) error
	uninstall func(context.Context, io.Writer, truststore.CAOptions) error
}

func hostTrustStore() trustStore {
	return trustStore{install: truststore.InstallCA, uninstall: truststore.UninstallCA}
}

// installRecorded trusts the certificate and records the bytes it trusted. A
// different certificate trusted earlier is removed first, so a replaced pair
// does not leave its predecessor trusted.
func (t trustStore) installRecorded(ctx context.Context, opts truststore.CAOptions, w io.Writer) error {
	loc, err := opts.Locator.Find()
	if err != nil {
		// InstallCA reports a missing or refused certificate in full.
		return t.install(ctx, w, opts)
	}
	dir, err := os.OpenRoot(filepath.Dir(loc.CertPath))
	if err != nil {
		return fmt.Errorf("open the certificate directory: %w", err)
	}
	defer dir.Close()
	current, err := dir.ReadFile(filepath.Base(loc.CertPath))
	if err != nil {
		return fmt.Errorf("read %s: %w", loc.CertPath, err)
	}
	record := filepath.Join(dir.Name(), trustedRecordName)
	if previous, readErr := dir.ReadFile(trustedRecordName); readErr == nil && !bytes.Equal(previous, current) {
		if err = t.uninstall(ctx, w, withCertFile(opts, record)); err != nil {
			return fmt.Errorf("remove the certificate trusted before (%s): %w", record, err)
		}
	}
	if err = t.install(ctx, w, withCertFile(opts, loc.CertPath)); err != nil {
		return err
	}
	if err = dir.WriteFile(trustedRecordName, current, trustedRecordMode); err != nil {
		return fmt.Errorf("the certificate is trusted, but the record of it at %s could not be written, "+
			"so `stem install-ca --uninstall` may not find it after the certificate is replaced: %w", record, err)
	}
	return nil
}

// uninstallRecorded removes the certificate install-ca recorded as trusted,
// falling back to the current one when there is no record.
func (t trustStore) uninstallRecorded(ctx context.Context, opts truststore.CAOptions, w io.Writer) error {
	loc, err := opts.Locator.Find()
	if err != nil {
		return t.uninstall(ctx, w, opts)
	}
	dir, err := os.OpenRoot(filepath.Dir(loc.CertPath))
	if err != nil {
		return fmt.Errorf("open the certificate directory: %w", err)
	}
	defer dir.Close()
	if _, statErr := dir.Stat(trustedRecordName); statErr != nil {
		return t.uninstall(ctx, w, opts)
	}
	record := filepath.Join(dir.Name(), trustedRecordName)
	if err = t.uninstall(ctx, w, withCertFile(opts, record)); err != nil {
		return err
	}
	if err = dir.Remove(trustedRecordName); err != nil {
		return fmt.Errorf("the certificate was removed from the trust store, "+
			"but its record %s was not: %w", record, err)
	}
	return nil
}

func withCertFile(opts truststore.CAOptions, path string) truststore.CAOptions {
	opts.Locator.CertFile = path
	return opts
}
