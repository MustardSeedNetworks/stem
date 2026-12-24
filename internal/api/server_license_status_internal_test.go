// SPDX-License-Identifier: BUSL-1.1

package api

// server_license_status_internal_test.go covers the daemon half of #1312: the
// one place an operator learns that the licence file on disk is not one this
// build can stand behind is the startup log, because the entitlement
// consequence is silent — hasFeature grants the Free set either way. The
// `_internal_test.go` suffix is what the testpackage linter accepts for an
// internal-package test.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// licenseStartupEnv gives NewServer the credentials it requires and a HOME of
// this case's own, so the licence file under test is the one the daemon reads.
func licenseStartupEnv(t *testing.T) {
	t.Helper()
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	SeedAdminForTest(t, "licensetest", "licensepass123")

	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".config", "stem"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
}

// startupLog runs NewServer with the default logger writing into a buffer and
// returns what it wrote.
func startupLog(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := logging.InitWithWriter(logging.DefaultConfig(), &buf); err != nil {
		t.Fatalf("InitWithWriter: %v", err)
	}
	t.Cleanup(logging.Reset)

	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })

	return buf.String()
}

// TestNewServerReportsAnUnusableLicenceFile: a licence file the process cannot
// read is named once at startup, with the status and the path to replace.
func TestNewServerReportsAnUnusableLicenceFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file; the case cannot be built")
	}
	licenseStartupEnv(t)

	mgr, err := loadLicense()
	if err != nil {
		t.Fatalf("license.Load: %v", err)
	}
	if result := mgr.StartTrial(); !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}
	path := license.DefaultLicensePath()
	if chmodErr := os.Chmod(path, 0o000); chmodErr != nil {
		t.Fatalf("chmod: %v", chmodErr)
	}

	out := startupLog(t)

	for _, want := range []string{"license.unusable", "unreadable", path} {
		if !strings.Contains(out, want) {
			t.Errorf("startup log does not report the unusable licence (%q missing):\n%s", want, out)
		}
	}
}

// TestNewServerIsSilentOnAUsableLicence is the control: the event above is a
// signal, so a licence the daemon can use must not raise it.
func TestNewServerIsSilentOnAUsableLicence(t *testing.T) {
	licenseStartupEnv(t)

	mgr, err := loadLicense()
	if err != nil {
		t.Fatalf("license.Load: %v", err)
	}
	if result := mgr.StartTrial(); !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}

	if out := startupLog(t); strings.Contains(out, "license.unusable") {
		t.Errorf("startup log reports an unusable licence on an active trial:\n%s", out)
	}
}

// TestADamagedLicenseIsOnlyAWarning starts the daemon on a license it cannot use:
// it runs with the Free features and is ready, and the log, the health check and
// the support bundle each warn, without the file's content.
func TestADamagedLicenseIsOnlyAWarning(t *testing.T) {
	const content = "SENTINEL-DAMAGED-LICENSE-5e5e"
	for name, damage := range map[string]func(path string) error{
		"not a license": func(path string) error { return os.WriteFile(path, []byte(content), 0o600) },
		"empty":         func(path string) error { return os.WriteFile(path, nil, 0o600) },
		"cut off": func(path string) error {
			return os.WriteFile(path, []byte(`{"removed":tr`), 0o600)
		},
		"a directory": func(path string) error { return os.Mkdir(path, 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			licenseStartupEnv(t)
			if err := damage(license.DefaultLicensePath()); err != nil {
				t.Fatal(err)
			}
			log := captureLog(t)
			s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
			if err != nil {
				t.Fatalf("the daemon does not start: %v", err)
			}
			t.Cleanup(func() { _ = s.Shutdown() })

			if !strings.Contains(log.String(), "license.unusable") || len(errorLines(log.String())) != 0 {
				t.Errorf("the startup log should warn, and not report an error:\n%s", log)
			}

			warning := readinessWarningAboutTheLicense(t, s)
			requireBundleWarns(t, s, warning, content)

			status := LicenseStatusOf(s.licenseManager)
			if status.Activated || status.TrialAvailable || status.Message == "" || status.Hint == "" {
				t.Errorf("license status: %+v", status)
			}
		})
	}
}

// requireBundleWarns checks that the support bundle carries warning and lists the
// license file, without the file's content.
func requireBundleWarns(t *testing.T, s *Server, warning, content string) {
	t.Helper()
	bundle := downloadSupportBundle(t, s)
	if !strings.Contains(bundle["status.json"], warning) ||
		!strings.Contains(bundle["manifest.json"], license.FileName) {
		t.Errorf("the support bundle does not warn: %v", bundle)
	}
	for member, text := range bundle {
		if strings.Contains(text, content) {
			t.Errorf("%s holds what is in the license file", member)
		}
	}
}

// readinessWarningAboutTheLicense returns the warning of a daemon that is ready.
func readinessWarningAboutTheLicense(t *testing.T, s *Server) string {
	t.Helper()
	w := serveOn(s, http.MethodGet, "/health/ready", "")
	var ready ReadinessResponse
	if err := json.Unmarshal(w.Body.Bytes(), &ready); err != nil {
		t.Fatal(err)
	}
	check := ready.Checks["license"]
	if w.Code != http.StatusOK || check.Status != readinessWarning || check.Error == "" {
		t.Fatalf("/health/ready = %d %s", w.Code, w.Body)
	}
	return check.Error
}
