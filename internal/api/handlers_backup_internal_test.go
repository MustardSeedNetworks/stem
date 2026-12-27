// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"
)

func backupServer(t *testing.T) *Server {
	t.Helper()
	s, _ := newReflectorStateServer(t)
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	if err := update.SaveSettings(s.dataDir, update.Settings{Mode: update.ModeAutomatic, Source: ""}); err != nil {
		t.Fatal(err)
	}
	return s
}

func downloadBackup(t *testing.T, s *Server) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.handleSettingsBackup(w, httptest.NewRequest(http.MethodGet, "/api/v1/settings/backup", http.NoBody))
	if w.Code != http.StatusOK {
		t.Fatalf("backup = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="stem-settings-`) {
		t.Errorf("Content-Disposition = %q", got)
	}
	return w.Body.String()
}

func restoreBackup(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	s.handleSettingsRestore(w,
		httptest.NewRequest(http.MethodPost, "/api/v1/settings/restore", strings.NewReader(body)))
	return w
}

func updateMode(t *testing.T, s *Server) update.Mode {
	t.Helper()
	settings, err := update.LoadSettings(s.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return settings.Mode
}

// What a backup took comes back on another daemon, now and after its restart.
func TestSettingsBackupRestoresOnAnotherDaemon(t *testing.T) {
	iface := anyHostInterface(t)
	from := backupServer(t)
	from.bootMode = modeReflector
	from.reflectorConfig = ReflectorConfig{
		Profile: "custom", SignatureFilter: []string{"all"}, OUIFilter: "00:c0:17", PortFilter: 4000,
		Interface: iface, Autostart: true,
	}
	backup := downloadBackup(t, from)

	to := backupServer(t)
	if err := update.SaveSettings(to.dataDir, update.Settings{Mode: update.ModeOff, Source: ""}); err != nil {
		t.Fatal(err)
	}
	w := restoreBackup(t, to, backup)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "warning") {
		t.Fatalf("restore = %d %s", w.Code, w.Body)
	}
	if again := downloadBackup(t, to); again != backup {
		t.Errorf("restored settings:\n%s\nwant\n%s", again, backup)
	}
	if to.mode != modeReflector {
		t.Errorf("mode = %q, want the restored role in effect", to.mode)
	}

	restarted := backupServer(t)
	restarted.dataDir = to.dataDir
	if err := restarted.loadReflectorState(); err != nil {
		t.Fatal(err)
	}
	if !restarted.reflectorConfig.shouldAutostart() || restarted.bootMode != modeReflector {
		t.Errorf("after a restart: %+v role %q", restarted.reflectorConfig, restarted.bootMode)
	}
}

// Settings the daemon could not read must not be backed up as the defaults. A
// restore replaces them, and a backup works again.
func TestSettingsBackupRefusesUnreadableSettings(t *testing.T) {
	backup := downloadBackup(t, backupServer(t))

	s := backupServer(t)
	s.reportUnreadableState(errors.New("decode reflector state"))
	w := httptest.NewRecorder()
	s.handleSettingsBackup(w, httptest.NewRequest(http.MethodGet, "/api/v1/settings/backup", http.NoBody))
	if w.Code != http.StatusUnprocessableEntity || w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("backup = %d %s, want it refused", w.Code, w.Body)
	}

	if w = restoreBackup(t, s, backup); w.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", w.Code, w.Body)
	}
	downloadBackup(t, s)
}

// Another host's interface turns start at boot off and says so; the rest of
// the backup applies.
func TestSettingsRestoreFromAnotherHost(t *testing.T) {
	s := backupServer(t)
	w := restoreBackup(t, s, `{"product":"stem","version":1,"mode":"reflector","updates":"off",
		"reflector":{"profile":"all","signatureFilter":["all"],"ouiFilter":"","portFilter":0,
		"interface":"no-such-if0","autostart":true}}`)

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "no-such-if0") {
		t.Fatalf("restore = %d %s, want 200 with a warning naming the interface", w.Code, w.Body)
	}
	if s.reflectorConfig.Autostart || s.reflectorConfig.Profile != "all" || updateMode(t, s) != update.ModeOff {
		t.Errorf("restored %+v updates %q", s.reflectorConfig, updateMode(t, s))
	}
}

func TestSettingsRestoreRefusalsChangeNothing(t *testing.T) {
	const reflector = `"reflector":{"profile":"all","signatureFilter":["all"],"ouiFilter":"","portFilter":0}`
	for name, body := range map[string]string{
		"another product": `{"product":"seed","version":1,"updates":"off",` + reflector + `}`,
		"a later version": `{"product":"stem","version":2,"updates":"off",` + reflector + `}`,
		"unknown role":    `{"product":"stem","version":1,"mode":"both","updates":"off",` + reflector + `}`,
		"no update mode":  `{"product":"stem","version":1,` + reflector + `}`,
		"unknown profile": `{"product":"stem","version":1,"updates":"off","reflector":{"profile":"nope","signatureFilter":["all"],"ouiFilter":"","portFilter":0}}`,
		"port range":      `{"product":"stem","version":1,"updates":"off","reflector":{"profile":"all","signatureFilter":["all"],"ouiFilter":"","portFilter":70000}}`,
		"not a backup":    `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			s := backupServer(t)
			before := downloadBackup(t, s)
			if w := restoreBackup(t, s, body); w.Code != http.StatusBadRequest {
				t.Errorf("restore = %d %s, want 400", w.Code, w.Body)
			}
			if after := downloadBackup(t, s); after != before {
				t.Errorf("a refused restore changed the settings:\n%s\nwas\n%s", after, before)
			}
		})
	}
}

// The reason is the version, not the first field that is new in it.
func TestSettingsRestoreNamesALaterVersion(t *testing.T) {
	w := restoreBackup(t, backupServer(t), `{"product":"stem","version":2,"newField":{"a":1}}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "A later version of Stem") {
		t.Errorf("restore = %d %s, want it to name the version", w.Code, w.Body)
	}
}

func TestSettingsRestoreIsRefusedDuringARun(t *testing.T) {
	s := backupServer(t)
	backup := downloadBackup(t, s)
	s.runHolds = 1
	if w := restoreBackup(t, s, backup); w.Code != http.StatusConflict {
		t.Errorf("restore during a run = %d %s, want 409", w.Code, w.Body)
	}
}

// A restore that cannot be saved in full is not saved in part.
func TestSettingsRestorePutsTheUpdateModeBack(t *testing.T) {
	s := backupServer(t)
	if err := os.Mkdir(filepath.Join(s.dataDir, reflectorStateFile), 0o700); err != nil {
		t.Fatal(err)
	}
	w := restoreBackup(t, s, `{"product":"stem","version":1,"updates":"off",
		"reflector":{"profile":"all","signatureFilter":["all"],"ouiFilter":"","portFilter":0}}`)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "could not be saved") {
		t.Fatalf("restore = %d %s, want it to say that the settings could not be saved", w.Code, w.Body)
	}
	if got := updateMode(t, s); got != update.ModeAutomatic {
		t.Errorf("update mode = %q, want it put back", got)
	}
}

func TestSupportBundleDownload(t *testing.T) {
	members := downloadSupportBundle(t, backupServer(t))
	if !strings.Contains(members["status.json"], `"check": "auth"`) {
		t.Errorf("status.json = %q, want the readiness checks", members["status.json"])
	}
	if members["manifest.json"] == "" || members["state/update.json"] == "" {
		t.Errorf("members = %v, want the manifest and the update settings", members)
	}
}

// downloadSupportBundle returns the bundle's members by name.
func downloadSupportBundle(t *testing.T, s *Server) map[string]string {
	t.Helper()
	w := httptest.NewRecorder()
	s.handleSupportBundle(w, httptest.NewRequest(http.MethodGet, "/api/v1/support-bundle", http.NoBody))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/gzip" {
		t.Fatalf("bundle = %d %q", w.Code, w.Header().Get("Content-Type"))
	}

	gz, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	members := map[string]string{}
	for archive := tar.NewReader(gz); ; {
		header, nextErr := archive.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		content, readErr := io.ReadAll(archive)
		if readErr != nil {
			t.Fatal(readErr)
		}
		members[header.Name] = string(content)
	}
	return members
}
