// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/MustardSeedNetworks/foundation/pkg/httpserver"
	"github.com/MustardSeedNetworks/foundation/pkg/truststore"
)

// handleCertificateDownload is Trust this certificate: the browser downloads
// the certificate stem generated for this host (?format=macos for a
// configuration profile, ?format=crt for Windows and Linux) and its own
// operating system installs it, with the person approving there. Nothing runs
// on the stem host, so it works from a remote browser. The route is public,
// like /__version: the certificate is what every TLS handshake already sends,
// and the warning it clears comes before anyone signs in.
func (s *Server) handleCertificateDownload(w http.ResponseWriter, r *http.Request) {
	download, err := truststore.NewDownload(
		s.activeCertPath(), s.listenConfig.Cert, r.URL.Query().Get("format"), "Stem")
	switch {
	case errors.Is(err, truststore.ErrDownloadFormat):
		writeError(w, r, apierr.Wrap(err, apierr.InvalidInput, "Choose which download you want.",
			"Ask for format=macos (a profile for macOS) or format=crt (a certificate for Windows and Linux).").
			WithField("format"))
	case errors.Is(err, httpserver.ErrNotTrustable):
		writeError(w, r, apierr.Wrap(
			err,
			apierr.Precondition,
			"This Stem serves a certificate it did not generate, so there is nothing for this download to trust.",
			"Trust the authority that issued that certificate instead; your browser already does if it is a public one.",
		))
	case err != nil:
		writeError(w, r, apierr.Wrap(err, apierr.Internal, "Stem could not read the certificate it serves.",
			"Check the service log (`stem logs`) for the cause."))
	default:
		download.Write(w)
	}
}
