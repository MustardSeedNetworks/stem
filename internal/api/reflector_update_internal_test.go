// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"path/filepath"
	"strings"
	"testing"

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

// The descriptor is read by a CLI running from wherever the operator
// happens to be, so a relative certificate path — which is what the daemon
// resolves against its own working directory — is unusable to them.
func TestPublishedCertificatePathIsAbsolute(t *testing.T) {
	s := newReflectorUpdateServer(t)
	s.listenConfig.CertFile = ""
	s.listenConfig.CertDir = "certs"

	got := s.publishedCertPath()
	if got == "" {
		t.Fatal("publishedCertPath() = \"\", want a path")
	}
	if !filepath.IsAbs(got) {
		t.Errorf("publishedCertPath() = %q, want an absolute path", got)
	}
	if !strings.HasSuffix(got, filepath.Join("certs", "server.crt")) {
		t.Errorf("publishedCertPath() = %q, want it to end in certs/server.crt", got)
	}
}

// An already-absolute configured certificate is published unchanged.
func TestPublishedCertificatePathKeepsAnAbsoluteSetting(t *testing.T) {
	s := newReflectorUpdateServer(t)
	s.listenConfig.CertFile = "/etc/stem/tls/server.crt"
	s.listenConfig.KeyFile = "/etc/stem/tls/server.key"

	if got := s.publishedCertPath(); got != "/etc/stem/tls/server.crt" {
		t.Errorf("publishedCertPath() = %q, want it unchanged", got)
	}
}

// The path has to be absolute in the descriptor a client actually reads,
// not merely available from a helper: this is the failure that stopped
// `stem reflect` working from an operator's shell on CT307.
func TestPublishedDescriptorCarriesAnAbsoluteCertificatePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "descriptorpath", "descriptorpath123")
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	s.dataDir = dir
	s.listenConfig.CertFile = ""
	s.listenConfig.CertDir = "certs"

	if publishErr := s.publishConnection("https://localhost:8444"); publishErr != nil {
		t.Fatalf("publishConnection: %v", publishErr)
	}

	descriptor, err := daemonconn.Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !filepath.IsAbs(descriptor.CAFile) {
		t.Errorf("published caFile = %q, want an absolute path a client can open from any directory", descriptor.CAFile)
	}
}

// /__version fingerprints activeCertPath, and install-ca trusts what the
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
