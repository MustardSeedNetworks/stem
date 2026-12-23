// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn/daemonconntest"
	"github.com/MustardSeedNetworks/stem/internal/report"
)

func signedReport(t *testing.T) ([]byte, string) {
	t.Helper()
	dir := t.TempDir()
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	signer, _, err := report.OpenSigner(dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	unsigned, err := report.Render(report.Document{
		Title:     "Test report",
		PageLabel: func(page, pages int) string { return fmt.Sprintf("Page %d of %d", page, pages) },
	})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(unsigned, "Test")
	if err != nil {
		t.Fatal(err)
	}
	return signed, signer.Fingerprint()
}

func TestReportVerify(t *testing.T) {
	t.Parallel()
	signed, fingerprint := signedReport(t)
	changed := bytes.Clone(signed)
	changed[len(changed)/3] ^= 1

	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good.pdf"), filepath.Join(dir, "bad.pdf")
	for path, data := range map[string][]byte{good: signed, bad: changed} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		args []string
		code int
		out  string
		err  string
	}{
		{"an unchanged report", []string{"verify", good}, exitOK, fingerprint, ""},
		{"one changed byte", []string{"verify", bad}, exitError, "", "has changed since it was signed"},
		{"a missing file", []string{"verify", filepath.Join(dir, "none.pdf")}, exitError, "", "none.pdf"},
		{"no file", []string{"verify"}, exitError, "", "stem report verify FILE"},
		{"another verb", []string{"sign", good}, exitError, "", "stem report verify FILE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			err := reportCmd(tt.args, &stdout, &stderr)
			if exitCodeOf(err) != tt.code {
				t.Errorf("exit status = %d, want %d (%v)", exitCodeOf(err), tt.code, err)
			}
			if !strings.Contains(stdout.String(), tt.out) || (tt.out == "") != (stdout.Len() == 0) {
				t.Errorf("stdout = %q, want %q in it", stdout.String(), tt.out)
			}
			if !strings.Contains(stderr.String(), tt.err) || (tt.err == "") != (stderr.Len() == 0) {
				t.Errorf("stderr = %q, want %q in it", stderr.String(), tt.err)
			}
		})
	}
}

func TestReportKeyAsksTheRunningDaemon(t *testing.T) {
	daemon := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/report-key" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(api.ReportKey{Fingerprint: "AA:BB:CC"})
	}))
	t.Cleanup(daemon.Close)
	dir := t.TempDir()
	if err := daemonconntest.TryPublish(dir, daemonconn.Descriptor{
		URL: daemon.URL, Token: "fake-token", TLSFingerprint: httpserver.Fingerprint(daemon.Certificate().Raw),
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STEM_DATA_DIR", dir)

	var stdout, stderr bytes.Buffer
	if err := reportCmd([]string{"key"}, &stdout, &stderr); err != nil {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "AA:BB:CC") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestReportKeyWithNoDaemonSaysSo(t *testing.T) {
	emptyDataDir(t)
	var stdout, stderr bytes.Buffer
	err := reportCmd([]string{"key"}, &stdout, &stderr)
	if exitCodeOf(err) != exitError || stdout.Len() != 0 || !strings.Contains(stderr.String(), "stem report:") {
		t.Errorf("err = %v, stdout = %q, stderr = %q", err, stdout.String(), stderr.String())
	}
	t.Log(stderr.String())
}
