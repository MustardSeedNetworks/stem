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
	"flag"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"
	"github.com/MustardSeedNetworks/foundation/pkg/truststore"

	"github.com/MustardSeedNetworks/stem/internal/api"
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
// where the service cannot write: the two settings that make foundation's
// InstallCA and UninstallCA remove what was trusted (foundation v0.32.0).
func TestInstallCAOptionsRecordAndConstrainTheTrust(t *testing.T) {
	opts := caOptions(httpserver.Locator{})
	if opts.Cert.CommonName != api.CertOptions().CommonName {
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

func within(path string, dirs ...string) bool {
	for _, dir := range dirs {
		if rel, err := filepath.Rel(filepath.Dir(dir), path); err == nil && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}
