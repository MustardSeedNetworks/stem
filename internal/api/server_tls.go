// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// CertLocator decides where stem's certificate lives. The daemon chooses its
// certificate directory from it and install-ca finds the file to trust from
// it, so the two cannot name different files. STEM_TLS_CERTS_DIR wins, then
// the installed service's directory (the one its unit pins as the working
// directory), and only the daemon falls back to certs under its own working
// directory.
func CertLocator() httpserver.Locator {
	return httpserver.Locator{
		EnvVar: "STEM_TLS_CERTS_DIR",
		Candidates: httpserver.ServiceCertDirs(httpserver.ServiceDirNames{
			Darwin:  "stem",
			Linux:   "stem",
			Windows: "stem",
		}),
	}
}

// CertOptions is how the daemon bound to host generates its self-signed
// certificate. install-ca trusts only exactly the certificate these options
// produce (foundation httpserver.CheckTrustAnchor), so the listener and the
// CLI share them and must be given the same host. A host that is one specific
// IP address is the address the daemon publishes, so the certificate names it
// too; an empty, unspecified or named host binds no single address and adds
// nothing beyond loopback.
func CertOptions(host string) httpserver.CertOptions {
	opts := httpserver.CertOptions{
		CommonName: "The Stem Self-Signed",
		DNSNames:   []string{"localhost", "stem.local"},
	}
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		opts.IPAddresses = []net.IP{ip}
	}
	return opts
}

// initTransport sets where the daemon's one HTTPS listener binds, which
// certificate it serves, and how its cross-origin policy behaves.
func (s *Server) initTransport(listen ListenAddr) {
	certDir := CertLocator().Resolve().Dir
	s.corsAllowPrivate = corsAllowPrivateEnabled()
	s.listenConfig = httpserver.Config{
		Addr:     net.JoinHostPort(listen.Host, strconv.Itoa(listen.Port)),
		Explicit: listen.Explicit,
		CertFile: os.Getenv("STEM_TLS_CERT"),
		KeyFile:  os.Getenv("STEM_TLS_KEY"),
		CertDir:  certDir,
		Cert:     CertOptions(listen.Host),
		Logger:   logging.Get(),
	}
}

// activeCertPath returns the certificate file the listener serves: the
// operator's STEM_TLS_CERT when both it and STEM_TLS_KEY are set, otherwise
// the self-signed pair httpserver.Listen keeps in the directory CertLocator
// chose. It mirrors httpserver's own choice so /__version fingerprints the
// certificate that is actually served.
func (s *Server) activeCertPath() string {
	if s.listenConfig.CertFile != "" && s.listenConfig.KeyFile != "" {
		return s.listenConfig.CertFile
	}
	return filepath.Join(s.listenConfig.CertDir, httpserver.DefaultCertFileName)
}

// tlsFingerprintForResponse is the active certificate's fingerprint, or empty
// when it is missing or unreadable, so /__version keeps one shape and an empty
// value tells the operator to investigate.
func (s *Server) tlsFingerprintForResponse() string {
	fp, err := s.tlsFingerprint.Get(s.activeCertPath())
	if err != nil {
		return ""
	}
	return fp
}
