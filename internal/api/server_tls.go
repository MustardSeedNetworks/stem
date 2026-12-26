// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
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
		// The Linux package's account owns that directory (User= in
		// deploy/systemd/stem.service).
		ServiceAccount: "stem",
	}
}

// CertOptions is how the daemon bound to host generates its self-signed
// certificate. install-ca trusts only exactly the certificate these options
// produce (roots httpserver.CheckTrustAnchor), so the listener and the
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
// certificate it serves, and how its cross-origin policy behaves. Before it serves it
// takes back the updater's mark in dataDir that this release has not answered yet.
func (s *Server) initTransport(listen ListenAddr, dataDir string) {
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

		BeforeServing: updatepolicy.Product().Answering(dataDir),
	}
}

// activeCertPath returns the certificate file the listener serves: the
// operator's STEM_TLS_CERT when both it and STEM_TLS_KEY are set, otherwise
// the self-signed pair httpserver.Listen keeps in the directory CertLocator
// chose. It mirrors httpserver's own choice so the certificate download hands
// out the file that is actually served.
func (s *Server) activeCertPath() string {
	if s.listenConfig.CertFile != "" && s.listenConfig.KeyFile != "" {
		return s.listenConfig.CertFile
	}
	return filepath.Join(s.listenConfig.CertDir, httpserver.DefaultCertFileName)
}

// servedFingerprint is the fingerprint of the certificate the listener serves
// now, which a reload may have changed since startup, or empty before the
// listener is bound.
func (s *Server) servedFingerprint() string {
	ln := s.listener.Load()
	if ln == nil {
		return ""
	}
	return ln.Fingerprint()
}

// reloadCertificateOnHangup reloads the served certificate on SIGHUP, the
// signal a certificate renewer sends (`systemctl reload stem`), and
// republishes the descriptor at once so the CLI's pin follows. The listener
// also picks up changed files on its own poll; the connection refresher
// republishes after that. Windows has no SIGHUP and relies on the poll.
func (s *Server) reloadCertificateOnHangup(ctx context.Context, ln *httpserver.Listener, hangup <-chan os.Signal) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-hangup:
			// Reload logs both outcomes; a failed pair leaves the old one serving.
			if ln.Reload() == nil {
				s.republishOnCertificateChange()
			}
		}
	}
}

// loadLicense opens the license state in the service data directory, owned by
// the account the daemon runs as.
func loadLicense() (*license.Manager, error) {
	trust, err := auth.Trust(daemonconn.ServiceDataDir())
	if err != nil {
		return nil, err
	}
	return license.Load(trust)
}
