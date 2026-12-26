// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
)

// certificateServer is a server bound to host whose listener would serve a
// certificate generated with opts: stem's own CertOptions, or an operator's
// certificate (STEM_TLS_CERT/KEY) when operator is set.
func certificateServer(t *testing.T, host string, opts httpserver.CertOptions, operator bool) *Server {
	t.Helper()
	dir := t.TempDir()
	certPath := filepath.Join(dir, httpserver.DefaultCertFileName)
	keyPath := filepath.Join(dir, "server.key")
	if _, err := httpserver.EnsureCertificate(slog.New(slog.DiscardHandler), certPath, keyPath, opts); err != nil {
		t.Fatalf("EnsureCertificate: %v", err)
	}
	t.Setenv("STEM_TLS_CERTS_DIR", dir)
	if operator {
		t.Setenv("STEM_TLS_CERT", certPath)
		t.Setenv("STEM_TLS_KEY", keyPath)
	} else {
		t.Setenv("STEM_TLS_CERT", "")
		t.Setenv("STEM_TLS_KEY", "")
	}
	s := newTestServer(t)
	s.initTransport(ListenAddr{Host: host, Port: 8444}, t.TempDir())
	return s
}

func getCertificate(s *Server, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	// No bearer, no cookie: the browser warning comes before anyone signs in.
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/certificate"+query, nil))
	return rec
}

func TestCertificateDownload(t *testing.T) {
	s := certificateServer(t, "", CertOptions(""), false)
	tests := []struct {
		query, contentType, fileName, body string
	}{
		{"?format=crt", "application/x-x509-ca-cert", "stem.crt", "-----BEGIN CERTIFICATE-----"},
		{"?format=macos", "application/x-apple-aspen-config", "stem.mobileconfig", "com.apple.security.root"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			rec := getCertificate(s, tt.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body)
			}
			h := rec.Header()
			if got := h.Get("Content-Type"); got != tt.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.contentType)
			}
			if got := h.Get("Content-Disposition"); got != `attachment; filename="`+tt.fileName+`"` {
				t.Errorf("Content-Disposition = %q, want attachment %s", got, tt.fileName)
			}
			if got := h.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
			if !strings.Contains(rec.Body.String(), tt.body) {
				t.Errorf("body does not contain %q", tt.body)
			}
		})
	}
}

// A daemon run with --host <addr> publishes https://<addr>:<port>, so its
// certificate names that address and the download hands it out. A certificate
// for some other address is not the one this listener generates.
func TestCertificateDownloadFollowsTheBindAddress(t *testing.T) {
	const host = "192.0.2.10"
	t.Run("its own address", func(t *testing.T) {
		rec := getCertificate(certificateServer(t, host, CertOptions(host), false), "?format=crt")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body)
		}
	})
	t.Run("another address", func(t *testing.T) {
		rec := getCertificate(certificateServer(t, host, CertOptions("192.0.2.20"), false), "?format=crt")
		requireActionable(t, rec, http.StatusUnprocessableEntity, apierr.Precondition)
	})
}

func TestCertificateDownloadRefuses(t *testing.T) {
	tests := []struct {
		name     string
		operator bool
		query    string
		status   int
		code     apierr.Code
		field    string
	}{
		{"no format", false, "", http.StatusBadRequest, apierr.InvalidInput, "format"},
		{"unknown format", false, "?format=pfx", http.StatusBadRequest, apierr.InvalidInput, "format"},
		{"operator certificate", true, "?format=crt", http.StatusUnprocessableEntity, apierr.Precondition, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := CertOptions("")
			if tt.operator {
				opts = httpserver.CertOptions{CommonName: "Operator CA-issued", DNSNames: []string{"stem.example.com"}}
			}
			rec := getCertificate(certificateServer(t, "", opts, tt.operator), tt.query)
			if body := requireActionable(t, rec, tt.status, tt.code); body.Field != tt.field {
				t.Errorf("field = %q, want %q", body.Field, tt.field)
			}
		})
	}
}

// The download is public like /__version (the certificate is what every TLS
// handshake already sends) and rate limited like every metered route.
func TestCertificateRoutePolicy(t *testing.T) {
	s := certificateServer(t, "", CertOptions(""), false)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/__capabilities", nil))
	var views []struct {
		Path        string `json:"path"`
		Auth        bool   `json:"auth"`
		RateLimited bool   `json:"rateLimited"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &views); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	for _, v := range views {
		if v.Path == "/api/v1/certificate" {
			if v.Auth || !v.RateLimited {
				t.Errorf("policy = %+v, want public and rate limited", v)
			}
			return
		}
	}
	t.Fatal("/api/v1/certificate is not in the route manifest")
}
