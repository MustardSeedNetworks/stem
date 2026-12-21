// SPDX-License-Identifier: BUSL-1.1

package daemonclient_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn/daemonconntest"
)

// operatorCertificate is a leaf issued by a private CA for the host's public
// name only, as step-ca issued CT307's: no loopback name or address, and a
// root the client has never seen.
func operatorCertificate(t *testing.T) tls.Certificate {
	t.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "lab CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create CA: %v", err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse CA: %v", err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate leaf key: %v", err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "stem-reflector.msn.lab"},
		DNSNames:     []string{"stem-reflector.msn.lab"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create leaf: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{leafDER, caDER}, PrivateKey: key}
}

func serveTLS(t *testing.T, cert tls.Certificate, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// D-STEM-118: with an operator certificate the CLI dialled loopback, checked
// the chain and hostname, and failed every command. Pinning the leaf the
// daemon published reaches it.
func TestLocalClientReachesADaemonServingAnOperatorCertificate(t *testing.T) {
	cert := operatorCertificate(t)
	srv := serveTLS(t, cert, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/__version":
			writeJSON(t, w, map[string]string{"version": "1.2.3"})
		case "/health/ready":
			writeJSON(t, w, map[string]any{"status": "ready"})
		default:
			http.NotFound(w, r)
		}
	}))
	descriptor := daemonconn.Descriptor{
		URL:            srv.URL,
		Token:          testToken,
		TLSFingerprint: httpserver.Fingerprint(cert.Certificate[0]),
	}

	health, err := daemonclient.Probe(context.Background(), daemonclient.LocalTarget(descriptor))
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if health.Build["version"] != "1.2.3" || !health.Healthy() {
		t.Errorf("health = %+v, want version 1.2.3 and ready", health)
	}

	// The same daemon named explicitly is checked the ordinary way, so its
	// loopback address still fails the hostname check: the pin is the local
	// descriptor's privilege, not a general way around verification.
	if _, err = daemonclient.Probe(context.Background(), daemonclient.Target{URL: srv.URL}); err == nil {
		t.Error("an unpinned probe accepted a certificate that names another host")
	}
}

// A restarted daemon may serve a new certificate. A client opened before the
// restart picks up the new pin from the republished descriptor and retries
// once, as it does for a rotated token.
func TestClientAdoptsARepublishedCertificate(t *testing.T) {
	first := operatorCertificate(t)
	second := operatorCertificate(t)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, map[string]any{"state": "idle"})
	})
	srv := serveTLS(t, second, handler)

	dir := t.TempDir()
	publish := func(cert tls.Certificate) {
		t.Helper()
		if err := daemonconntest.TryPublish(dir, daemonconn.Descriptor{
			URL: srv.URL, Token: testToken, TLSFingerprint: httpserver.Fingerprint(cert.Certificate[0]),
		}); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
	publish(first)
	c, err := daemonclient.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	publish(second)

	if _, err = c.Status(context.Background()); err != nil {
		t.Fatalf("Status after the daemon re-keyed: %v", err)
	}
}
