// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"
	"github.com/MustardSeedNetworks/foundation/pkg/truststore"
)

// writeSelfSignedCert writes a PEM certificate of the shape `stem web`
// generates (a single-tier self-signed root) into dir and returns its path
// alongside the DER bytes the fingerprint is taken over.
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

func TestParseInstallCAFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want installCAFlags
	}{
		{
			name: "defaults",
			args: nil,
			want: installCAFlags{},
		},
		{
			name: "explicit cert path",
			args: []string{"--cert", "/tmp/other.crt"},
			want: installCAFlags{certPath: "/tmp/other.crt"},
		},
		{
			name: "uninstall",
			args: []string{"--uninstall"},
			want: installCAFlags{uninstall: true},
		},
		{
			name: "print fingerprint",
			args: []string{"--print-fingerprint"},
			want: installCAFlags{printFingerprint: true},
		},
		{
			name: "all three together",
			args: []string{"--cert", "a.crt", "--uninstall", "--print-fingerprint"},
			want: installCAFlags{certPath: "a.crt", uninstall: true, printFingerprint: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseInstallCAFlags(tt.args)
			if err != nil {
				t.Fatalf("parseInstallCAFlags(%v) error: %v", tt.args, err)
			}
			if got != tt.want {
				t.Errorf("parseInstallCAFlags(%v) = %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}

// TestParseInstallCAFlagsRejectsUnknownFlags: install-ca parses with
// ContinueOnError so a typo returns to the caller instead of exiting.
func TestParseInstallCAFlagsRejectsUnknownFlags(t *testing.T) {
	if _, err := parseInstallCAFlags([]string{"--not-a-flag"}); err == nil {
		t.Error("parseInstallCAFlags(--not-a-flag) = nil error, want a parse error")
	}
}

func TestParseInstallCAFlagsHelpIsNotAnError(t *testing.T) {
	_, err := parseInstallCAFlags([]string{"-h"})
	if !errors.Is(err, flag.ErrHelp) {
		t.Errorf("parseInstallCAFlags(-h) error = %v, want flag.ErrHelp", err)
	}
}

// privateCertDir is a certificate directory that passes the owner and mode
// check install-ca applies to a certificate it merely discovered.
func privateCertDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "certs")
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
	err := runInstallCA(append([]string{"--print-fingerprint"}, extra...), locator, hostTrustStore(), &stdout, &stderr)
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
	if err := runInstallCA([]string{"-h"}, httpserver.Locator{}, hostTrustStore(), &stdout, &stderr); err != nil {
		t.Errorf("install-ca -h = %v, want nil", err)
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

// fakeTrustStore records which certificate bytes each call named.
type fakeTrustStore struct {
	installed, removed [][]byte
}

func (f *fakeTrustStore) store(t *testing.T) trustStore {
	t.Helper()
	read := func(opts truststore.CAOptions) []byte {
		data, err := os.ReadFile(opts.Locator.CertFile)
		if err != nil {
			t.Fatalf("trust store call named %q: %v", opts.Locator.CertFile, err)
		}
		return data
	}
	return trustStore{
		install: func(_ context.Context, _ io.Writer, opts truststore.CAOptions) error {
			f.installed = append(f.installed, read(opts))
			return nil
		},
		uninstall: func(_ context.Context, _ io.Writer, opts truststore.CAOptions) error {
			f.removed = append(f.removed, read(opts))
			return nil
		},
	}
}

// The trust store holds the bytes that were trusted, and the daemon replaces
// its pair (expiry, the v0.29.2 name-constrained regeneration). Removal and a
// re-trust must name what was trusted, not what is served now.
func TestInstallCARemovesWhatItTrusted(t *testing.T) {
	uninstall := []string{"--uninstall"}
	tests := []struct {
		name        string
		replace     bool // the daemon replaces its pair between the two runs
		second      []string
		wantRemoved int  // certificates removed by the second run
		wantRecord  bool // a record remains after the second run
	}{
		{"uninstall after the pair was replaced removes the trusted one", true, uninstall, 1, false},
		{"uninstall of an unchanged pair removes it", false, uninstall, 1, false},
		{"re-trust after the pair was replaced removes the old one first", true, nil, 1, true},
		{"re-trust of an unchanged pair removes nothing", false, nil, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			first, fake := trustTwice(t, dir, tt.replace, tt.second)
			if len(fake.removed) != tt.wantRemoved {
				t.Fatalf("removed %d certificates, want %d", len(fake.removed), tt.wantRemoved)
			}
			for _, removed := range fake.removed {
				if !bytes.Equal(removed, first) {
					t.Error("removed a certificate other than the one trusted first")
				}
			}
			_, statErr := os.Stat(filepath.Join(dir, trustedRecordName))
			if (statErr == nil) != tt.wantRecord {
				t.Errorf("record present = %v, want %v", statErr == nil, tt.wantRecord)
			}
		})
	}
}

// trustTwice trusts the certificate in dir, optionally replaces the pair, then
// runs install-ca again with second. It returns the first certificate's bytes
// and what the second run did to the trust store.
func trustTwice(t *testing.T, dir string, replace bool, second []string) ([]byte, *fakeTrustStore) {
	t.Helper()
	certPath, _ := writeSelfSignedCert(t, dir)
	first, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeTrustStore{}
	run := func(args ...string) {
		var stdout, stderr bytes.Buffer
		all := append([]string{"--cert", certPath}, args...)
		if runErr := runInstallCA(all, httpserver.Locator{}, fake.store(t), &stdout, &stderr); runErr != nil {
			t.Fatalf("install-ca %v: %v\n%s", args, runErr, stderr.String())
		}
	}
	run()
	if replace {
		writeSelfSignedCert(t, dir)
	}
	fake.removed = nil
	run(second...)
	return first, fake
}
