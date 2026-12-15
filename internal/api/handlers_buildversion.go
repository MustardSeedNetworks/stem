package api

import (
	"net/http"

	"github.com/MustardSeedNetworks/foundation/pkg/buildinfo"

	"github.com/MustardSeedNetworks/stem/internal/version"
)

// buildVersionHandler serves GET /__version, unauthenticated by design so
// operators verify which binary is running without a session. Beyond the
// contract keys it carries releaseTrain and tlsFingerprint, the SHA-256
// fingerprint of the active certificate in the form browsers show (empty in
// HTTP mode or before the certificate is on disk), so an operator can check
// that what `stem install-ca` trusted is what is being served, and startedAt,
// which changes when the daemon restarts.
func (s *Server) buildVersionHandler() http.Handler {
	return buildinfo.Handler(version.Build, func() map[string]string {
		return map[string]string{
			"releaseTrain":   version.GetReleaseTrain(),
			"tlsFingerprint": s.tlsFingerprintForResponse(),
			// A restarted daemon answers with a different startedAt
			// (handleServiceRestart).
			buildinfo.StartedAtKey: buildinfo.StartedAt(s.startTime),
		}
	})
}
