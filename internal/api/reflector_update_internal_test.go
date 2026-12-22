// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"crypto/tls"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

func newReflectorUpdateServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	SeedAdminForTest(t, "reflectorupdate", "reflectorupdate123")
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	return s
}

// The autostart request arrives through the config endpoint, so it has to
// survive the commit that endpoint performs. The earlier test for this set
// s.reflectorConfig directly and so never exercised the path an operator
// actually uses — the fields were accepted and silently dropped, and the
// daemon never learned it should start the reflector at boot.
func TestReflectorConfigUpdateKeepsInterfaceAndAutostart(t *testing.T) {
	s := newReflectorUpdateServer(t)

	s.commitReflectorConfigUpdate(&ReflectorConfig{
		Profile:    "netally",
		PortFilter: 3842,
		Interface:  "eth0",
		Autostart:  true,
	})

	s.statsMu.RLock()
	got := s.reflectorConfig
	s.statsMu.RUnlock()

	if got.Interface != "eth0" {
		t.Errorf("interface = %q, want eth0 — the daemon cannot autostart without it", got.Interface)
	}
	if !got.Autostart {
		t.Error("autostart was dropped by the config update")
	}
	if got.Profile != "netally" || got.PortFilter != 3842 {
		t.Errorf("profile/port = %s/%d, want netally/3842", got.Profile, got.PortFilter)
	}
}

// An operator turning autostart back off must be able to: a field that only
// ever latches true cannot be switched off through the same endpoint.
func TestReflectorConfigUpdateCanDisableAutostart(t *testing.T) {
	s := newReflectorUpdateServer(t)

	s.commitReflectorConfigUpdate(&ReflectorConfig{Interface: "eth0", Autostart: true})
	s.commitReflectorConfigUpdate(&ReflectorConfig{Interface: "eth0", Autostart: false})

	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	if s.reflectorConfig.Autostart {
		t.Error("autostart could not be turned off")
	}
}

// The descriptor pins the certificate the daemon serves. A local CLI
// accepts exactly that leaf, so a pin of anything else, or none, would fail
// every command's handshake. An operator certificate is the case that broke
// on CT307: it names the host's public name, not the loopback address the
// CLI dials, so only a pin reaches it.
func TestPublishedDescriptorPinsTheServedCertificate(t *testing.T) {
	cases := []struct {
		name     string
		operator bool
	}{
		{name: "self-signed default"},
		{name: "operator certificate", operator: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("STEM_DATA_DIR", dir)
			SeedAdminForTest(t, "descriptorpin", "descriptorpin123")
			s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
			if err != nil {
				t.Fatalf("NewServer: %v", err)
			}
			t.Cleanup(func() { _ = s.Shutdown() })
			s.dataDir = dir

			certDir := t.TempDir()
			s.listenConfig.CertFile, s.listenConfig.KeyFile, s.listenConfig.CertDir = "", "", certDir
			if tc.operator {
				certPath := filepath.Join(certDir, "operator.crt")
				keyPath := filepath.Join(certDir, "operator.key")
				if _, err = httpserver.EnsureCertificate(nil, certPath, keyPath, httpserver.CertOptions{
					CommonName: "stem-reflector.msn.lab",
					DNSNames:   []string{"stem-reflector.msn.lab"},
				}); err != nil {
					t.Fatalf("EnsureCertificate: %v", err)
				}
				s.listenConfig.CertFile, s.listenConfig.KeyFile, s.listenConfig.CertDir = certPath, keyPath, t.TempDir()
			}
			ln := bindTestListener(t, s)
			go func() { _ = http.Serve(ln, http.NotFoundHandler()) }()

			if publishErr := s.publishConnection("https://localhost:8444"); publishErr != nil {
				t.Fatalf("publishConnection: %v", publishErr)
			}
			descriptor, err := daemonconn.Read(dir)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			conn, err := tls.Dial("tcp", ln.Addr().String(), httpserver.PinnedClientConfig(descriptor.TLSFingerprint))
			if err != nil {
				t.Fatalf("a client pinning the descriptor cannot reach the listener: %v", err)
			}
			_ = conn.Close()
		})
	}
}

// A daemon serving no certificate yet has nothing a client could pin, so it
// publishes nothing rather than a descriptor no CLI can use.
func TestPublishRefusesWithoutAServedCertificate(t *testing.T) {
	s := newReflectorUpdateServer(t)
	s.dataDir = t.TempDir()

	if err := s.publishConnection("https://localhost:8444"); err == nil {
		t.Fatal("publishConnection succeeded with no certificate to fingerprint")
	}
	if _, err := os.Stat(daemonconn.Path(s.dataDir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a descriptor was written: stat err = %v", err)
	}
}

// The certificate download serves activeCertPath, and install-ca trusts what the
// Locator finds. They must be the same file, so the daemon and the CLI cannot
// disagree about which certificate is "the certificate".
func TestActiveCertPathIsTheFileTheLocatorResolves(t *testing.T) {
	certDir := filepath.Join(t.TempDir(), "certs")
	t.Setenv("STEM_TLS_CERTS_DIR", certDir)
	t.Setenv("STEM_TLS_CERT", "")
	t.Setenv("STEM_TLS_KEY", "")
	s := newReflectorUpdateServer(t)

	want := CertLocator().Resolve().CertPath
	if got := s.activeCertPath(); got != want {
		t.Errorf("activeCertPath() = %q, want the Locator's %q", got, want)
	}
	if want != filepath.Join(certDir, "server.crt") {
		t.Errorf("Locator resolved %q, want STEM_TLS_CERTS_DIR's server.crt", want)
	}
}
