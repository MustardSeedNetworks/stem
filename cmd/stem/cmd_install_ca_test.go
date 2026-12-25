// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
	"github.com/MustardSeedNetworks/roots/pkg/truststore"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

// writeSelfSignedCert writes a self-signed PEM certificate into dir and
// returns its path alongside the DER bytes the fingerprint is taken over.
func writeSelfSignedCert(t *testing.T, dir string) (string, []byte) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "stem-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	path := filepath.Join(dir, "server.crt")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if writeErr := os.WriteFile(path, pemBytes, 0o600); writeErr != nil {
		t.Fatalf("write certificate: %v", writeErr)
	}
	return path, der
}

// privateCertDir is a certificate directory that passes the owner and mode
// check install-ca applies to a certificate it merely discovered.
func privateCertDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(privateDir(t), "certs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("create certificate directory: %v", err)
	}
	return dir
}

// printFingerprint runs install-ca --print-fingerprint, the read-only path
// that stops before the trust store (which needs root), with extra args.
func printFingerprint(t *testing.T, locator httpserver.Locator, extra ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := runInstallCA(append([]string{"--print-fingerprint"}, extra...), locator, &stdout, &stderr)
	return stdout.String(), stderr.String(), err
}

func TestInstallCAFindsTheCertificate(t *testing.T) {
	installed := privateCertDir(t)
	_, installedDER := writeSelfSignedCert(t, installed)
	envDir := privateCertDir(t)
	_, envDER := writeSelfSignedCert(t, envDir)
	explicit := t.TempDir()
	explicitPath, explicitDER := writeSelfSignedCert(t, explicit)

	// A certificate planted where root happens to be standing must never be
	// reachable, whichever rule is in play.
	planted := t.TempDir()
	if err := os.Mkdir(filepath.Join(planted, "certs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeSelfSignedCert(t, filepath.Join(planted, "certs"))
	t.Chdir(planted)

	tests := []struct {
		name    string
		locator httpserver.Locator
		args    []string
		wantDER []byte
	}{
		{
			name:    "installed service directory from an unrelated cwd",
			locator: httpserver.Locator{Candidates: []string{installed}},
			wantDER: installedDER,
		},
		{
			name: "STEM_TLS_CERTS_DIR is honoured over the installed directory",
			locator: httpserver.Locator{
				EnvVar:     "STEM_TLS_CERTS_DIR",
				Candidates: []string{installed},
				Getenv:     func(string) string { return envDir },
			},
			wantDER: envDER,
		},
		{
			name: "explicit --cert is honoured over everything",
			locator: httpserver.Locator{
				EnvVar:     "STEM_TLS_CERTS_DIR",
				Candidates: []string{installed},
				Getenv:     func(string) string { return envDir },
			},
			args:    []string{"--cert", explicitPath},
			wantDER: explicitDER,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, err := printFingerprint(t, tt.locator, tt.args...)
			if err != nil {
				t.Fatalf("install-ca: %v\nstderr: %s", err, stderr)
			}
			if want := truststore.Fingerprint(mustParse(t, tt.wantDER)); !strings.Contains(stdout, want) {
				t.Errorf("stdout %q does not carry the fingerprint %s of the expected certificate", stdout, want)
			}
		})
	}
}

func mustParse(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	return cert
}

func TestInstallCAWithACertificateOfTheOperators(t *testing.T) {
	generated := privateCertDir(t)
	writeSelfSignedCert(t, generated)
	served, der := writeSelfSignedCert(t, t.TempDir())
	t.Setenv(certFileEnv, served)
	t.Setenv(keyFileEnv, filepath.Join(filepath.Dir(served), "site.key"))
	locator := httpserver.Locator{Dir: generated}

	printed, _, err := printFingerprint(t, locator)
	if want := truststore.Fingerprint(mustParse(t, der)); err != nil || strings.TrimSpace(printed) != want {
		t.Errorf("printed %q (%v), want the served certificate's %s", printed, err, want)
	}
	for _, args := range [][]string{nil, {"--new-certificate"}} {
		var stderr bytes.Buffer
		err = runInstallCA(args, locator, io.Discard, &stderr)
		if err == nil || !strings.Contains(stderr.String(), served) {
			t.Errorf("install-ca %v: %v; want it refused, naming %s", args, err, served)
		}
	}
	if _, err = os.Stat(filepath.Join(generated, httpserver.DefaultCertFileName)); err != nil {
		t.Errorf("--new-certificate deleted the generated certificate: %v", err)
	}
}

func TestInstallCAIgnoresTheWorkingDirectory(t *testing.T) {
	planted := t.TempDir()
	if err := os.Mkdir(filepath.Join(planted, "certs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeSelfSignedCert(t, filepath.Join(planted, "certs"))
	t.Chdir(planted)

	missing := filepath.Join(t.TempDir(), "certs")
	locator := httpserver.Locator{
		EnvVar:     "STEM_TLS_CERTS_DIR",
		Candidates: []string{missing},
		Getenv:     func(string) string { return "" },
	}
	stdout, stderr, err := printFingerprint(t, locator)
	if err == nil {
		t.Fatalf("install-ca trusted the working directory's certificate: %q", stdout)
	}
	for _, want := range []string{
		filepath.Join(missing, "server.crt"), "stem web", "--cert",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not mention %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, planted) {
		t.Errorf("stderr names the working directory %s, which must not be searched:\n%s", planted, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
}

func TestInstallCAUnreadableCertificateNamesThePath(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("file modes do not stop root or Windows from reading")
	}
	dir := privateCertDir(t)
	path, _ := writeSelfSignedCert(t, dir)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	locator := httpserver.Locator{Candidates: []string{dir}}

	_, stderr, err := printFingerprint(t, locator)
	if err == nil {
		t.Fatal("install-ca succeeded on an unreadable certificate")
	}
	if !strings.Contains(stderr, path) {
		t.Errorf("stderr does not name %s:\n%s", path, stderr)
	}
}

func TestInstallCAHelpIsNotAnError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := runInstallCA([]string{"-h"}, httpserver.Locator{}, &stdout, &stderr); err != nil {
		t.Errorf("install-ca -h = %v, want nil", err)
	}
	for _, want := range []string{"Usage: stem install-ca", "-print-fingerprint"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help does not mention %q:\n%s", want, stdout.String())
		}
	}
}

func TestInstallCARejectsUnknownFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := runInstallCA([]string{"--bogus"}, httpserver.Locator{}, &stdout, &stderr)
	if !errors.Is(err, truststore.ErrUsage) {
		t.Errorf("install-ca --bogus = %v, want ErrUsage", err)
	}
}

func TestInstallCAMissingEnvDirectoryIsNamed(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "certs")
	locator := httpserver.Locator{
		EnvVar: "STEM_TLS_CERTS_DIR",
		Getenv: func(string) string { return missing },
	}
	_, stderr, err := printFingerprint(t, locator)
	if err == nil {
		t.Fatal("install-ca succeeded with STEM_TLS_CERTS_DIR naming an empty directory")
	}
	if want := filepath.Join(missing, "server.crt"); !strings.Contains(stderr, want) {
		t.Errorf("stderr does not name %q:\n%s", want, stderr)
	}
}

// install-ca trusts only stem's own certificate and keeps root's record of it
// where the service cannot write: the two settings that make roots'
// InstallCA and UninstallCA remove what was trusted (roots v0.32.0).
func TestInstallCAOptionsRecordAndConstrainTheTrust(t *testing.T) {
	opts := caOptions(httpserver.Locator{}, "")
	if opts.Cert.CommonName != api.CertOptions("").CommonName {
		t.Errorf("Cert = %+v, want the listener's options", opts.Cert)
	}
	if opts.Record.Dir == "" {
		t.Fatal("no trust record directory on this platform")
	}
	if within(opts.Record.Dir, httpserver.ServiceCertDirs(httpserver.ServiceDirNames{
		Darwin: "stem", Linux: "stem", Windows: "stem",
	})...) {
		t.Errorf("record %s sits under the service-writable certificate directory", opts.Record.Dir)
	}
}

// A daemon run with --host <addr> generates a certificate that names addr;
// install-ca given the same --host trusts exactly that certificate, and
// without it (or with another address) refuses it, as roots'
// CheckTrustAnchor gate does before touching the trust store.
func TestInstallCAHostMatchesTheDaemonCertificate(t *testing.T) {
	const host = "192.0.2.10"
	cert := daemonCertificate(t, host)
	if !slices.ContainsFunc(cert.PermittedIPRanges, func(n *net.IPNet) bool { return n.IP.Equal(net.ParseIP(host)) }) {
		t.Fatalf("the certificate may vouch for %v, want %s among them", cert.PermittedIPRanges, host)
	}

	tests := []struct {
		name  string
		args  []string
		trust bool
	}{
		{"same --host", []string{"--host", host}, true},
		{"no --host", nil, false},
		{"unspecified --host", []string{"--host", "0.0.0.0"}, false},
		{"another --host", []string{"--host", "192.0.2.20"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := installCAOptions(t, tt.args)
			err := httpserver.CheckTrustAnchor(cert, opts.Cert)
			if tt.trust && err != nil {
				t.Errorf("CheckTrustAnchor = %v, want the daemon's certificate trusted", err)
			}
			if !tt.trust && !errors.Is(err, httpserver.ErrNotTrustable) {
				t.Errorf("CheckTrustAnchor = %v, want ErrNotTrustable", err)
			}
		})
	}
}

// daemonCertificate is the certificate to trust for the daemon bound to host.
func daemonCertificate(t *testing.T, host string) *x509.Certificate {
	t.Helper()
	dir := t.TempDir()
	certPath := filepath.Join(dir, httpserver.DefaultCertFileName)
	if _, err := httpserver.EnsureCertificate(slog.New(slog.DiscardHandler), certPath,
		filepath.Join(dir, "server.key"), api.CertOptions(host)); err != nil {
		t.Fatalf("EnsureCertificate: %v", err)
	}
	cert, err := truststore.ValidateCertFile(certPath)
	if err != nil {
		t.Fatalf("read certificate: %v", err)
	}
	return cert
}

// installCAOptions parses args as install-ca does and returns the options it
// hands roots.
func installCAOptions(t *testing.T, args []string) truststore.CAOptions {
	t.Helper()
	f, host, err := parseInstallCA(args, io.Discard)
	if err != nil || f == nil {
		t.Fatalf("parse %v: flags %v, err %v", args, f, err)
	}
	return caOptions(httpserver.Locator{}, host)
}

// --host 127.0.0.1, the bind DEPLOYMENT.md documents, adds nothing beyond
// the loopback addresses every certificate names, so install-ca needs no
// --host for it.
func TestInstallCALoopbackHostNeedsNoFlag(t *testing.T) {
	cert := daemonCertificate(t, "127.0.0.1")
	if err := httpserver.CheckTrustAnchor(cert, installCAOptions(t, nil).Cert); err != nil {
		t.Errorf("CheckTrustAnchor = %v, want a loopback-bound daemon's certificate trusted without --host", err)
	}
}

func TestInstallCAHelpNamesHost(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := runInstallCA([]string{"-h"}, httpserver.Locator{}, &stdout, &stderr); err != nil {
		t.Fatalf("install-ca -h = %v, want nil", err)
	}
	if !strings.Contains(stdout.String(), "-host") {
		t.Errorf("help does not list --host:\n%s", stdout.String())
	}
}

func within(path string, dirs ...string) bool {
	for _, dir := range dirs {
		if rel, err := filepath.Rel(filepath.Dir(dir), path); err == nil && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}
