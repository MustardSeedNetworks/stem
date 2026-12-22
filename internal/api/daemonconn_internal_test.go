// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn/daemonconntest"
)

// The published token is only worth publishing if the daemon's own auth
// middleware accepts it: the CLI presents it on the Bearer path a browser
// session uses, so this is the whole contract of #1166's credential.
const testDaemonURL = "https://localhost:8444"

func TestPublishConnectionIsAcceptedByAuth(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "clitokentest", "clitokenpass123")
	s := newTestServer(t)
	s.dataDir = dir
	serveTestCertificate(t, s)

	if err := s.publishConnection(testDaemonURL); err != nil {
		t.Fatalf("publishConnection: %v", err)
	}

	descriptor, err := daemonconn.Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
	req.Header.Set("Authorization", "Bearer "+descriptor.Token)
	if authErr := s.requireAuth(req); authErr != nil {
		t.Errorf("requireAuth with published CLI token: %v", authErr)
	}
}

// A token file surviving the daemon is a credential nothing can revoke, and
// the next thing to bind the port inherits a client that will present it.
func TestShutdownWithdrawsConnection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "clitokentest", "clitokenpass123")
	s := newTestServer(t)
	s.dataDir = dir
	serveTestCertificate(t, s)

	if err := s.publishConnection(testDaemonURL); err != nil {
		t.Fatalf("publishConnection: %v", err)
	}
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if _, err := os.Stat(daemonconn.Path(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("token file after Shutdown: stat err = %v, want ErrNotExist", err)
	}
}

// Shutdown must not delete a token this server never published — the test
// suite and a real daemon can share a data directory.
func TestShutdownLeavesForeignConnection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "clitokentest", "clitokenpass123")
	foreign := daemonconn.Descriptor{URL: testDaemonURL, Token: "another-daemons-token", TLSFingerprint: "AB:CD"}
	if err := daemonconntest.TryPublish(dir, foreign); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	s := newTestServer(t)
	s.dataDir = dir
	serveTestCertificate(t, s)
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	got, err := daemonconn.Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.Token != "another-daemons-token" {
		t.Errorf("token = %q, want the foreign token untouched", got.Token)
	}
}

// Republishing rotates the credential rather than reusing it, so the
// refresher bounds what a copy taken off the host is worth.
func TestPublishConnectionRotatesTheToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "clitokentest", "clitokenpass123")
	s := newTestServer(t)
	s.dataDir = dir
	serveTestCertificate(t, s)

	if err := s.publishConnection(testDaemonURL); err != nil {
		t.Fatalf("publishConnection: %v", err)
	}
	first, err := daemonconn.Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if rotateErr := s.publishConnection(testDaemonURL); rotateErr != nil {
		t.Fatalf("publishConnection (rotate): %v", rotateErr)
	}
	second, err := daemonconn.Read(dir)
	if err != nil {
		t.Fatalf("Read (rotate): %v", err)
	}

	if first.Token == second.Token {
		t.Error("republish reused the same token; the credential never rotates")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
	req.Header.Set("Authorization", "Bearer "+second.Token)
	if authErr := s.requireAuth(req); authErr != nil {
		t.Errorf("requireAuth with rotated token: %v", authErr)
	}
}

// serveTestCertificate gives s a self-signed pair of its own, as
// httpserver.Listen would before the daemon publishes, so the published
// fingerprint never depends on what CertLocator finds on this machine.
func serveTestCertificate(t *testing.T, s *Server) {
	t.Helper()
	dir := t.TempDir()
	if _, err := httpserver.EnsureCertificate(nil,
		filepath.Join(dir, httpserver.DefaultCertFileName),
		filepath.Join(dir, httpserver.DefaultKeyFileName),
		CertOptions("")); err != nil {
		t.Fatalf("EnsureCertificate: %v", err)
	}
	s.listenConfig.CertFile, s.listenConfig.KeyFile, s.listenConfig.CertDir = "", "", dir
	bindTestListener(t, s)
}

// bindTestListener binds s's listener configuration on a loopback port, as
// RunContext does, so the server has a served certificate to publish.
func bindTestListener(t *testing.T, s *Server) *httpserver.Listener {
	t.Helper()
	cfg := s.listenConfig
	cfg.Addr, cfg.Explicit = "127.0.0.1:0", true
	ln, err := httpserver.Listen(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s.listener.Store(ln)
	return ln
}

// A renewed certificate is served to the next handshake without a restart,
// and the descriptor follows it, or every CLI command would be refused by
// its own pin until the daemon restarted (STEM-CERT-RELOAD).
func TestReloadedCertificateIsServedAndRepublished(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "certreload", "certreload123")
	s := newTestServer(t)
	s.dataDir = dir

	certDir := t.TempDir()
	certPath := filepath.Join(certDir, "operator.crt")
	keyPath := filepath.Join(certDir, "operator.key")
	issue := func(name string) string {
		t.Helper()
		staging := t.TempDir()
		pair, err := httpserver.EnsureCertificate(nil,
			filepath.Join(staging, httpserver.DefaultCertFileName),
			filepath.Join(staging, httpserver.DefaultKeyFileName),
			httpserver.CertOptions{CommonName: name, DNSNames: []string{name}})
		if err != nil {
			t.Fatalf("EnsureCertificate: %v", err)
		}
		for src, dst := range map[string]string{
			filepath.Join(staging, httpserver.DefaultCertFileName): certPath,
			filepath.Join(staging, httpserver.DefaultKeyFileName):  keyPath,
		} {
			data, readErr := os.ReadFile(src)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if writeErr := os.WriteFile(dst, data, 0o600); writeErr != nil {
				t.Fatal(writeErr)
			}
		}
		return httpserver.FingerprintChain(pair.Certificate)
	}
	first := issue("stem-a.msn.lab")
	s.listenConfig.CertFile, s.listenConfig.KeyFile, s.listenConfig.CertDir = certPath, keyPath, t.TempDir()
	ln := bindTestListener(t, s)
	go func() { _ = http.Serve(ln, http.NotFoundHandler()) }()

	if err := s.publishConnection(testDaemonURL); err != nil {
		t.Fatalf("publishConnection: %v", err)
	}
	hangup := make(chan os.Signal, 1)
	go s.reloadCertificateOnHangup(t.Context(), ln, hangup)
	renewed := issue("stem-b.msn.lab")
	hangup <- syscall.SIGHUP

	var descriptor daemonconn.Descriptor
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		read, err := daemonconn.Read(dir)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if descriptor = read; descriptor.TLSFingerprint == renewed {
			break
		}
	}
	if descriptor.TLSFingerprint != renewed || renewed == first {
		t.Errorf("after SIGHUP the descriptor pins %q, want the renewed %q (first %q)",
			descriptor.TLSFingerprint, renewed, first)
	}
	if got := s.servedFingerprint(); got != renewed {
		t.Errorf("servedFingerprint = %q, want %q", got, renewed)
	}
	conn, err := tls.Dial("tcp", ln.Addr().String(), httpserver.PinnedClientConfig(renewed))
	if err != nil {
		t.Fatalf("a new handshake does not get the renewed certificate: %v", err)
	}
	_ = conn.Close()
}
