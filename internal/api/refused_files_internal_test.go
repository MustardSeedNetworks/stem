// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

const (
	filteredSettings = `{"format":1,"profile":"custom","signatureFilter":["msn"],"ouiFilter":"00:c0:17",` +
		`"portFilter":4000,"interface":"eth0","autostart":true,"mode":"reflector"}`
	pausedReflector = `{"format":1,"profile":"all","signatureFilter":null,"ouiFilter":"","portFilter":0,` +
		`"interface":"eth0","updateId":"abc","from":"1.0.0","to":"1.1.0","pausedAt":"2026-12-26T00:00:00Z"}`
)

// serverWithSettings is a daemon that starts with content as its reflector settings.
func serverWithSettings(t *testing.T, content []byte) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	SeedAdminForTest(t, "refusedfiles", "refusedfiles123")
	path := reflectorStatePath(dir)
	storedfiletest.Put(t, path, content)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("the daemon must still serve: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	return s, path
}

func postTo(handle http.HandlerFunc, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handle(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return w
}

func assertRefused(t *testing.T, what string, w *httptest.ResponseRecorder) {
	t.Helper()
	var reply apierr.Error
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || reply.Code != apierr.Precondition ||
		reply.Hint == "" {
		t.Errorf("%s = %d %s, want a refusal with a way on", what, w.Code, w.Body)
	}
}

// The settings may have kept frames out that the defaults answer. So nothing starts a
// reflector until a person has entered all of them again.
func TestNoReflectorStartsWithRefusedSettings(t *testing.T) {
	iface := anyHostInterface(t)
	for name, content := range storedfiletest.Refused(t, []byte(filteredSettings)) {
		t.Run(name, func(t *testing.T) {
			s, path := serverWithSettings(t, content)
			code := i18n.SettingsDamaged
			if name == "a later version" {
				code = i18n.SettingsNewer
			}
			assertNoStart(t, s, iface, code)

			assertRefused(t, "turning start at boot off", postTo(s.handleReflectorAutostart, `{"enabled":false}`))
			assertRefused(t, "a filter alone", postTo(s.handleReflectorConfig, `{"portFilter":5000}`))
			if w := postTo(
				s.handleModeUpdate,
				`{"mode":"reflector"}`,
			); w.Code != http.StatusOK ||
				s.mode != modeReflector {
				t.Errorf("the role = %d %s, now %s; the way to new settings is behind it", w.Code, w.Body, s.mode)
			}
			storedfiletest.Unchanged(t, path, content)

			enterSettings(t, s, iface)
			storedfiletest.SetAside(t, path, content)
		})
	}
}

func assertNoStart(t *testing.T, s *Server, iface string, code i18n.Code) {
	t.Helper()
	released := 0
	err := s.startDaemonReflector(ReflectorConfig{Interface: iface, Profile: "all"}, func() { released++ })
	if err == nil || released != 1 {
		t.Errorf("start = %v, run lock let go %d times; want it refused and once", err, released)
	}
	if failure := s.testError.Failure; failure == nil || failure.Code != code {
		t.Errorf("the status says %+v, want %s", s.testError, code)
	}
	if e, ok := errors.AsType[*apierr.Error](mapStartError(err)); !ok || e.Code != apierr.Precondition {
		t.Errorf("a person's start answers %v, want a refusal", mapStartError(err))
	}
}

func enterSettings(t *testing.T, s *Server, iface string) {
	t.Helper()
	w := postTo(s.handleReflectorAutostart, `{"enabled":true,"interface":"`+iface+`","profile":"msn"}`)
	if w.Code != http.StatusOK || s.refusedSettings() != nil {
		t.Fatalf("new settings = %d %s, still refused: %v", w.Code, w.Body, s.refusedSettings())
	}
	err := s.loadReflectorState()
	if got := s.reflectorConfig; err != nil || got.Profile != "msn" || len(got.SignatureFilter) != 1 {
		t.Errorf("read again: %+v, %v", got, err)
	}
}

func TestAWholeConfigurationReplacesRefusedSettings(t *testing.T) {
	content := []byte(strings.Replace(filteredSettings, `"format":1`, `"format":2`, 1))
	s, path := serverWithSettings(t, content)
	if w := postTo(
		s.handleReflectorConfig,
		`{"profile":"msn"}`,
	); w.Code != http.StatusOK ||
		s.refusedSettings() != nil {
		t.Errorf("configuration = %d %s, still refused: %v", w.Code, w.Body, s.refusedSettings())
	}
	storedfiletest.SetAside(t, path, content)
}

// The file can change under a running daemon, by a copy that is put back for example.
func TestAChangeLooksAtTheSettingsFileFirst(t *testing.T) {
	iface := anyHostInterface(t)
	for name, content := range storedfiletest.Refused(t, []byte(filteredSettings)) {
		t.Run(name, func(t *testing.T) {
			s, path := serverWithSettings(t, []byte(filteredSettings))
			if err := s.refusedSettings(); err != nil {
				t.Fatal(err)
			}
			storedfiletest.Put(t, path, content)

			assertRefused(t, "a filter alone", postTo(s.handleReflectorConfig, `{"portFilter":5000}`))
			assertRefused(t, "turning start at boot off", postTo(s.handleReflectorAutostart, `{"enabled":false}`))
			storedfiletest.Unchanged(t, path, content)

			enterSettings(t, s, iface)
			storedfiletest.SetAside(t, path, content)
		})
	}
}

// The new settings may not get to the disk. The old file then still keeps the reflector off,
// where a missing one would let the defaults answer.
func TestAFailedReplacementLeavesTheRefusedSettings(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("this account can write to a folder without the permission")
	}
	content := []byte(strings.Replace(filteredSettings, `"format":1`, `"format":2`, 1))
	s, path := serverWithSettings(t, content)
	folder := filepath.Dir(path)
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	iface := anyHostInterface(t)
	if w := postTo(
		s.handleReflectorAutostart,
		`{"enabled":true,"interface":"`+iface+`","profile":"msn"}`,
	); w.Code < 400 {
		t.Errorf("new settings = %d %s, want an error", w.Code, w.Body)
	}
	storedfiletest.Unchanged(t, path, content)
	assertNoStart(t, s, iface, i18n.SettingsNewer)
}

// It says nothing of the content, so nothing a person enters replaces it.
func TestSettingsOfAnotherAccountAreNotCalledDamaged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the permission bits say nothing on Windows")
	}
	s, path := serverWithSettings(t, []byte(filteredSettings))
	if err := os.Chmod(path, 0o666); err != nil { // others could have changed it
		t.Fatal(err)
	}
	iface := anyHostInterface(t)
	w := postTo(s.handleReflectorAutostart, `{"enabled":true,"interface":"`+iface+`","profile":"msn"}`)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "owner") {
		t.Errorf("new settings = %d %s, want it to name the account", w.Code, w.Body)
	}
	storedfiletest.Unchanged(t, path, []byte(filteredSettings))
	assertNoStart(t, s, iface, i18n.SettingsUnreadable)
}

func TestARoleThatIsNotSavedSaysSo(t *testing.T) {
	for name, content := range map[string]string{
		"settings in use":  filteredSettings,
		"settings refused": strings.Replace(filteredSettings, `"format":1`, `"format":2`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := serverWithSettings(t, []byte(content))
			w := postTo(s.handleModeUpdate, `{"mode":"test_master"}`)
			var reply ModeUpdateResponse
			if err := json.Unmarshal(
				w.Body.Bytes(),
				&reply,
			); err != nil ||
				reply.NotSaved != (name == "settings refused") {
				t.Errorf("the role = %d %s", w.Code, w.Body)
			}
		})
	}
}

// What clears the page's notice about the role has to save the role too.
func TestSettingsEnteredLaterSaveTheRoleWithThem(t *testing.T) {
	s, _ := serverWithSettings(t, []byte(strings.Replace(filteredSettings, `"format":1`, `"format":2`, 1)))
	postTo(s.handleModeUpdate, `{"mode":"reflector"}`)
	enterSettings(t, s, anyHostInterface(t))
	if s.bootMode != modeReflector {
		t.Errorf("the saved role = %q", s.bootMode)
	}
}

// The file says nothing about a reflector that already runs.
func TestARunningReflectorKeepsTheDaemonReady(t *testing.T) {
	iface := anyHostInterface(t)
	s, path := serverWithSettings(t, []byte(filteredSettings))
	running := &fakeReflector{running: true}
	s.reflectorHooks.current = func() pausableReflector {
		if running.IsRunning() {
			return running
		}
		return nil
	}
	storedfiletest.Put(t, path, []byte(`{"format":1,`))
	assertRefused(t, "start at boot off", postTo(s.handleReflectorAutostart, `{"enabled":false}`))

	got := s.readiness()
	if check := got.Checks["reflector"]; got.Status != readinessReady || check.Status != "ok" ||
		!strings.Contains(check.Error, "keeps its settings") {
		t.Errorf("with a running reflector: %s, %+v", got.Status, check)
	}

	running.Stop()
	got = s.readiness()
	if check := got.Checks["reflector"]; got.Status == readinessReady ||
		!strings.Contains(check.Error, "is not running") {
		t.Errorf("without one: %s, %+v", got.Status, check)
	}
	enterSettings(t, s, iface)
	if got = s.readiness(); got.Status != readinessReady {
		t.Errorf("after new settings: %+v", got)
	}
}

// The marker holds nothing a person entered: it is ignored at the start, and the next
// update replaces it.
func TestARefusedResumeMarkerIsReplacedByTheNextUpdate(t *testing.T) {
	for name, content := range storedfiletest.Refused(t, []byte(pausedReflector)) {
		t.Run(name, func(t *testing.T) {
			s := newReflectorUpdateServer(t)
			path := filepath.Join(s.dataDir, resumeMarkerFile)
			storedfiletest.Put(t, path, content)
			if marker, ok := s.takeResumeMarker("1.1.0", time.Date(2026, 12, 26, 0, 1, 0, 0, time.UTC)); ok {
				t.Errorf("it was honored: %+v", marker)
			}
			storedfiletest.Unchanged(t, path, content)

			if err := s.writeResumeMarker(resumeMarker{UpdateID: "new"}); err != nil {
				t.Fatal(err)
			}
			storedfiletest.SetAside(t, path, content)
			if marker, found, err := s.readResumeMarker(); err != nil || !found || marker.UpdateID != "new" {
				t.Errorf("read again: %+v, %v, %v", marker, found, err)
			}
		})
	}
}

func TestATestIsRefusedWhileTheEnteredSpeedsCannotBeRead(t *testing.T) {
	s, dir := newReflectorStateServer(t)
	s.linkSpeeds = linkspeed.NewStore(dir, s.stateTrust)
	path := filepath.Join(dir, linkspeed.FileName)
	storedfiletest.Put(t, path, []byte(`{"format":2,"speeds":{"eth0":{"mbps":50}}}`))
	_, err := s.linkSpeed("eth0")
	if e, ok := errors.AsType[*apierr.Error](err); !ok || e.Code != apierr.Precondition || e.Field != "interface" {
		t.Errorf("linkSpeed = %v, want a refusal at the interface", err)
	}
}

// An empty list is not the same as one whose files were left out.
func TestAListSaysWhatItLeavesOut(t *testing.T) {
	s, dir := newReflectorStateServer(t)
	for name, id := range map[string]string{runstore.DirName: "stem-0a-1", campaign.DirName: "OLD"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
		storedfiletest.Put(t, filepath.Join(dir, name, id+".json"), []byte(`{"id":"`+id+`"}`))
	}
	if err := s.initStateFromDataDir(); err != nil {
		t.Fatal(err)
	}
	for name, handle := range map[string]http.HandlerFunc{
		runstore.DirName: s.handleRuns, campaign.DirName: s.handleCampaigns,
	} {
		w := httptest.NewRecorder()
		handle(w, httptest.NewRequest(http.MethodGet, "/", nil))
		var list struct {
			LeftOut *LeftOut `json:"leftOut"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || list.LeftOut == nil ||
			list.LeftOut.Count != 1 || filepath.Base(list.LeftOut.Folder) != name {
			t.Errorf("%s = %s, want one left out and its folder", name, w.Body)
		}
	}
}
