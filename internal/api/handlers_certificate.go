// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/roots/pkg/truststore"
)

// handleCertificateDownload is Trust this certificate: the browser downloads
// the certificate stem generated for this host (?format=macos for a
// configuration profile, ?format=crt for Windows and Linux) and its own
// operating system installs it, with the person approving there. Nothing runs
// on the stem host, so it works from a remote browser. The route is public,
// like /__version: the certificate is what every TLS handshake already sends,
// and the warning it clears comes before anyone signs in.
func (s *Server) handleCertificateDownload(w http.ResponseWriter, r *http.Request) {
	truststore.DownloadHandler(truststore.DownloadRoute{
		Product:    "Stem",
		CertPath:   s.activeCertPath,
		Options:    s.listenConfig.Cert,
		WriteError: writeError,
		LogHint:    "Check the service log (`stem logs`) for the cause.",
	}).ServeHTTP(w, r)
}
