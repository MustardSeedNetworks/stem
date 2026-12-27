// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// fakeReleases is a release source that counts every request, so a test can
// prove the daemon made none.
type fakeReleases struct {
	latest   string
	requests atomic.Int64
}

func (f *fakeReleases) Latest(context.Context) (string, error) {
	f.requests.Add(1)
	return f.latest, nil
}

func (f *fakeReleases) Open(context.Context, string, string) (io.ReadCloser, error) {
	f.requests.Add(1)
	return nil, errors.New("the daemon never opens a release asset")
}

// fakeChangelog is a fake source that also publishes release notes, as
// GitHub does.
type fakeChangelog struct {
	fakeReleases
}

func (f *fakeChangelog) NotesBetween(_ context.Context, _, to string) ([]release.Notes, error) {
	f.requests.Add(1)
	return []release.Notes{{Tag: to, Body: "<script>alert(1)</script> fixes", PublishedAt: time.Time{}}}, nil
}

// updateServer is a signed-in browser session on a daemon whose checker asks
// a fake source whose newest release is v9.0.0.
func updateServer(t *testing.T) (*Server, string, *fakeReleases) {
	t.Helper()
	src := &fakeReleases{latest: "v9.0.0"}
	s, bearer := updateServerWith(t, src)
	return s, bearer, src
}

func updateServerWith(t *testing.T, src release.Source) (*Server, string) {
	t.Helper()
	s, bearer := stepUpServer(t)
	checker, err := update.NewChecker(updatepolicy.Product(), s.dataDir, "0.45.1", s.authManager.Claimed)
	if err != nil {
		t.Fatal(err)
	}
	s.updates = checker
	useStarter(s, &fakeStarter{})
	s.updates.NewSource = func(string, string, *http.Client) (release.Source, error) { return src, nil }
	return s, bearer
}

// send serves one request as the bearer with a CSRF token for its session.
func send(
	t *testing.T,
	s *Server,
	method, path, bearer, body string,
	headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	if key, ok := s.csrfSessionKey(req); ok {
		token, err := s.csrfManager.GetOrCreate(key)
		if err != nil {
			t.Fatalf("CSRF token: %v", err)
		}
		req.Header.Set(csrf.HeaderName, token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func decodeUpdateState(t *testing.T, w *httptest.ResponseRecorder, want int) UpdateState {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status %d, want %d, body %q", w.Code, want, w.Body.String())
	}
	var got UpdateState
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return got
}

// TestUpdateDefaultIsCheck: a fresh install checks for updates (§36), and a
// GET writes nothing.
func TestUpdateDefaultIsCheck(t *testing.T) {
	s, bearer, _ := updateServer(t)

	got := decodeUpdateState(t, send(t, s, http.MethodGet, "/api/v1/update", bearer, "", nil), http.StatusOK)
	if got.Settings.Mode == nil || *got.Settings.Mode != update.ModeCheck ||
		got.Settings.Source != update.DefaultSource || got.Availability != nil || got.LastAttempt != nil || got.Rollback != nil ||
		got.PendingAction != nil || got.RunActive {
		t.Fatalf("fresh install = %+v, want check and nothing else", got)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, update.SettingsName)); !os.IsNotExist(err) {
		t.Fatalf("a GET wrote the settings: %v", err)
	}
}

// The updater goes on with a waiting update by itself, however long that takes, so
// the page must not ask anybody to finish it.
func TestAnUpdateThatWaitsIsNotCutShort(t *testing.T) {
	for name, tt := range map[string]struct {
		why     string
		waiting bool
	}{
		"waits":     {why: "process 812 apt-get holds /var/lib/dpkg/lock", waiting: true},
		"cut short": {},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := updateServer(t)
			if err := update.SaveStatus(s.dataDir, update.Status{
				At: time.Now().Add(-24 * time.Hour), Outcome: update.OutcomeUnsettled,
				From: "0.45.1", To: "0.46.0", Error: tt.why,
			}); err != nil {
				t.Fatal(err)
			}
			got, err := s.updateState(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if got.Waiting != tt.waiting || got.CutShort == tt.waiting || got.LastAttempt.Error != tt.why {
				t.Errorf("waiting %v, cut short %v, reason %q; want waiting %v and %q",
					got.Waiting, got.CutShort, got.LastAttempt.Error, tt.waiting, tt.why)
			}
		})
	}
}

// TestUpdateOffMakesNoRequest is the air-gapped contract (ADR-0012): with
// updates off the daemon refuses a check, an install and the changelog, and
// its checker never asks the release source.
func TestUpdateOffMakesNoRequest(t *testing.T) {
	s, bearer, src := updateServer(t)
	if err := update.SaveSettings(s.dataDir, update.Settings{Mode: update.ModeOff}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/update/check", "/api/v1/update/install"} {
		stepUp := map[string]string{StepUpHeader: grantedToken(t, s, bearer)}
		w := send(t, s, http.MethodPost, path, bearer, "{}", stepUp)
		if w.Code != http.StatusConflict {
			t.Fatalf("%s while off = %d %s, want 409", path, w.Code, w.Body.String())
		}
	}
	if w := send(t, s, http.MethodGet, "/api/v1/update/changelog", bearer, "", nil); w.Code != http.StatusConflict {
		t.Fatalf("changelog while off = %d %s, want 409", w.Code, w.Body.String())
	}
	if _, err := s.updates.Check(t.Context()); !errors.Is(err, update.ErrCheckOff) {
		t.Fatalf("Check while off = %v, want ErrCheckOff", err)
	}
	if n := src.requests.Load(); n != 0 {
		t.Fatalf("the daemon made %d update requests with updates off", n)
	}
}

// TestUpdateRefusedSettings: a settings file roots refuses (one written
// before update modes, or hand-edited) leaves Settings usable. The state
// loads with no mode, every action that would call out says the settings
// must be chosen again, nothing calls out, and choosing a mode replaces it.
func TestUpdateRefusedSettings(t *testing.T) {
	for _, before := range []string{`{"check":true,"automatic":true}`, `{}`, `{"mode":"on"}`, `not json`} {
		t.Run(before, func(t *testing.T) {
			s, bearer, src := updateServer(t)
			path := filepath.Join(s.dataDir, update.SettingsName)
			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}

			state := decodeUpdateState(t, send(t, s, http.MethodGet, "/api/v1/update", bearer, "", nil), http.StatusOK)
			if state.Settings.Mode != nil || state.Availability != nil {
				t.Fatalf("state = %+v, want no mode and no availability", state)
			}
			stepUp := map[string]string{StepUpHeader: grantedToken(t, s, bearer)}
			assertSettingsRefused(t, send(t, s, http.MethodPost, "/api/v1/update/check", bearer, "{}", nil), "check")
			assertSettingsRefused(
				t,
				send(t, s, http.MethodGet, "/api/v1/update/changelog", bearer, "", nil),
				"changelog",
			)
			assertSettingsRefused(t,
				send(t, s, http.MethodPost, "/api/v1/update/install", bearer, "{}", stepUp), "install")
			if _, err := s.updates.Check(t.Context()); err == nil {
				t.Fatal("the checker ran with refused settings")
			}
			if n := src.requests.Load(); n != 0 {
				t.Fatalf("the daemon made %d update requests with refused settings", n)
			}

			w := send(t, s, http.MethodPut, "/api/v1/update/settings", bearer, `{"mode":"off"}`, nil)
			if saved := decodeUpdateState(t, w, http.StatusOK); saved.Settings.Mode == nil ||
				*saved.Settings.Mode != update.ModeOff {
				t.Fatalf("after choosing off: %+v", saved.Settings)
			}
		})
	}
}

func assertSettingsRefused(t *testing.T, w *httptest.ResponseRecorder, what string) {
	t.Helper()
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "chosen again") {
		t.Fatalf("%s with refused settings = %d %s, want 422 asking for a mode", what, w.Code, w.Body.String())
	}
}

func TestUpdateSettingsValidates(t *testing.T) {
	tests := []struct {
		name   string
		before string // update.json as found; empty for none
		body   string
		want   int
		saved  update.Settings
	}{
		{name: "off", body: `{"mode":"off"}`, want: http.StatusOK, saved: update.Settings{Mode: update.ModeOff}},
		{
			name: "automatic", body: `{"mode":"automatic"}`, want: http.StatusOK,
			saved: update.Settings{Mode: update.ModeAutomatic},
		},
		{
			name: "the source is kept", before: `{"mode":"off","source":"/srv/stem-releases"}`,
			body: `{"mode":"check"}`, want: http.StatusOK,
			saved: update.Settings{Mode: update.ModeCheck, Source: "/srv/stem-releases"},
		},
		{
			name: "a file from before modes is replaced", before: `{"check":true,"automatic":false}`,
			body: `{"mode":"check"}`, want: http.StatusOK, saved: update.Settings{Mode: update.ModeCheck},
		},
		{name: "not a mode", body: `{"mode":"on"}`, want: http.StatusBadRequest, saved: update.DefaultSettings()},
		{name: "missing mode", body: `{}`, want: http.StatusBadRequest, saved: update.DefaultSettings()},
		{
			name: "unknown field", body: `{"mode":"check","source":"https://evil"}`,
			want: http.StatusBadRequest, saved: update.DefaultSettings(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, bearer, _ := updateServer(t)
			if tc.before != "" {
				path := filepath.Join(s.dataDir, update.SettingsName)
				if err := os.WriteFile(path, []byte(tc.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			w := send(t, s, http.MethodPut, "/api/v1/update/settings", bearer, tc.body, nil)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d, body %q", w.Code, tc.want, w.Body.String())
			}
			if tc.want != http.StatusOK {
				return
			}
			saved, err := update.LoadSettings(s.dataDir)
			if err != nil {
				t.Fatal(err)
			}
			if saved != tc.saved {
				t.Fatalf("the update timer would read %+v, want %+v", saved, tc.saved)
			}
		})
	}
}

// TestUpdateInstallNeedsANewerReleaseAndTheStepUp: Install writes the
// request the root-owned trigger watches only once a check found a newer
// release, and only for a session that re-entered the password.
func TestUpdateInstallNeedsANewerReleaseAndTheStepUp(t *testing.T) {
	s, bearer, src := updateServer(t)
	install := func(stepUpToken string) *httptest.ResponseRecorder {
		return send(t, s, http.MethodPost, "/api/v1/update/install", bearer, "{}",
			map[string]string{StepUpHeader: stepUpToken})
	}
	if w := install(grantedToken(t, s, bearer)); w.Code != http.StatusConflict {
		t.Fatalf("install before a check = %d %s, want 409", w.Code, w.Body.String())
	}

	got := decodeUpdateState(t, send(t, s, http.MethodPost, "/api/v1/update/check", bearer, "{}", nil), http.StatusOK)
	if got.Availability == nil || !got.Availability.Available || got.Availability.Latest != "9.0.0" {
		t.Fatalf("availability = %+v, want 9.0.0 available", got.Availability)
	}
	if src.requests.Load() == 0 {
		t.Fatal("the check never asked the source")
	}

	if w := install(""); w.Code != http.StatusForbidden {
		t.Fatalf("install without the step-up = %d %s, want 403", w.Code, w.Body.String())
	}
	if _, pending, _ := update.PendingRequest(s.dataDir); pending {
		t.Fatal("a refused install wrote the request")
	}
	got = decodeUpdateState(t, install(grantedToken(t, s, bearer)), http.StatusAccepted)
	if got.PendingAction == nil || *got.PendingAction != update.ActionInstall {
		t.Fatalf("state after Install = %+v, want the install pending", got)
	}
	req, found, err := update.TakeRequest(s.dataDir)
	if err != nil || !found || req.By != stepUpAdmin || req.Action != update.ActionInstall ||
		req.Trigger != update.TriggerRequest {
		t.Fatalf("request = %+v found=%v err=%v, want an install by %s", req, found, err, stepUpAdmin)
	}
}

// TestUpdateRollbackNeedsAPointAndTheStepUp: Roll back writes the request
// only while the verb kept a rollback point, and only for a session that
// re-entered the password. It calls out nowhere, so it works with updates
// off.
func TestUpdateRollbackNeedsAPointAndTheStepUp(t *testing.T) {
	s, bearer, src := updateServer(t)
	if err := update.SaveSettings(s.dataDir, update.Settings{Mode: update.ModeOff}); err != nil {
		t.Fatal(err)
	}
	shown := "0.45.0"
	rollback := func(stepUpToken string) *httptest.ResponseRecorder {
		return send(t, s, http.MethodPost, "/api/v1/update/rollback", bearer, `{"version":"`+shown+`"}`,
			map[string]string{StepUpHeader: stepUpToken})
	}
	if w := rollback(grantedToken(t, s, bearer)); w.Code != http.StatusConflict {
		t.Fatalf("rollback with no point = %d %s, want 409", w.Code, w.Body.String())
	}

	// Another release was installed by hand since that update.
	stale := `{"version":"0.45.0","replacedBy":"0.45.1","at":"2026-12-19T10:00:00Z"}`
	if err := os.WriteFile(filepath.Join(s.dataDir, update.RollbackName), []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := rollback(grantedToken(t, s, bearer)); w.Code != http.StatusConflict {
		t.Fatalf("rollback after a release installed by hand = %d %s, want 409", w.Code, w.Body.String())
	}

	point := `{"version":"0.45.0","replacedBy":"` + version.GetVersion() + `","at":"2026-12-19T10:00:00Z"}`
	if err := os.WriteFile(filepath.Join(s.dataDir, update.RollbackName), []byte(point), 0o600); err != nil {
		t.Fatal(err)
	}
	got := decodeUpdateState(t, send(t, s, http.MethodGet, "/api/v1/update", bearer, "", nil), http.StatusOK)
	if got.Rollback == nil || got.Rollback.Version != "0.45.0" || got.Rollback.ReplacedBy != version.GetVersion() {
		t.Fatalf("rollback point = %+v, want 0.45.0 replaced by the running release", got.Rollback)
	}
	if w := rollback(""); w.Code != http.StatusForbidden {
		t.Fatalf("rollback without the step-up = %d %s, want 403", w.Code, w.Body.String())
	}
	// An update has made another point since the page was loaded.
	shown = "0.44.0"
	if w := rollback(grantedToken(t, s, bearer)); w.Code != http.StatusConflict {
		t.Fatalf("rollback to a version no longer kept = %d %s, want 409", w.Code, w.Body.String())
	}
	shown = "0.45.0"
	if _, pending, _ := update.PendingRequest(s.dataDir); pending {
		t.Fatal("a refused rollback wrote the request")
	}
	got = decodeUpdateState(t, rollback(grantedToken(t, s, bearer)), http.StatusAccepted)
	if got.PendingAction == nil || *got.PendingAction != update.ActionRollback {
		t.Fatalf("state after Roll back = %+v, want the rollback pending", got)
	}
	req, found, err := update.TakeRequest(s.dataDir)
	if err != nil || !found || req.Action != update.ActionRollback || req.By != stepUpAdmin ||
		req.Version != "0.45.0" {
		t.Fatalf("request = %+v found=%v err=%v, want a rollback to 0.45.0 by %s", req, found, err, stepUpAdmin)
	}
	if n := src.requests.Load(); n != 0 {
		t.Fatalf("a rollback made %d update requests", n)
	}
}

// TestUpdateChangelog: the notes are those of the release the last check
// found, fetched once per target, and passed on as the source wrote them.
func TestUpdateChangelog(t *testing.T) {
	src := &fakeChangelog{fakeReleases{latest: "v9.0.0"}}
	s, bearer := updateServerWith(t, src)
	changelog := func() *httptest.ResponseRecorder {
		return send(t, s, http.MethodGet, "/api/v1/update/changelog", bearer, "", nil)
	}
	if w := changelog(); w.Code != http.StatusConflict {
		t.Fatalf("changelog before a check = %d %s, want 409", w.Code, w.Body.String())
	}
	send(t, s, http.MethodPost, "/api/v1/update/check", bearer, "{}", nil)
	before := src.requests.Load()

	for range 2 {
		w := changelog()
		got := decodeChangelog(t, w)
		if got.Target != "9.0.0" || len(got.Notes) != 1 || got.Notes[0].Body != "<script>alert(1)</script> fixes" {
			t.Fatalf("changelog = %+v, want the 9.0.0 notes as sent", got)
		}
		if strings.Contains(w.Body.String(), "<script>") {
			t.Fatalf("the notes reached the response unescaped: %s", w.Body.String())
		}
	}
	if n := src.requests.Load() - before; n != 1 {
		t.Fatalf("two changelog views made %d requests, want 1", n)
	}
}

// TestUpdateChangelogWithoutNotes: a source that publishes no notes (a
// mirror or a directory) answers an empty list, not a failure.
func TestUpdateChangelogWithoutNotes(t *testing.T) {
	s, bearer, _ := updateServer(t)
	send(t, s, http.MethodPost, "/api/v1/update/check", bearer, "{}", nil)
	got := decodeChangelog(t, send(t, s, http.MethodGet, "/api/v1/update/changelog", bearer, "", nil))
	if got.Target != "9.0.0" || got.Notes == nil || len(got.Notes) != 0 {
		t.Fatalf("changelog = %+v, want an empty list for 9.0.0", got)
	}
}

func decodeChangelog(t *testing.T, w *httptest.ResponseRecorder) UpdateChangelog {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("changelog = %d %s, want 200", w.Code, w.Body.String())
	}
	var got UpdateChangelog
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// askedAt is when the requests that wait for a run in these tests were made.
func askedAt() time.Time { return time.Date(2026, time.December, 1, 3, 0, 0, 0, time.UTC) }

// raiseAfterRun saves waiting during a run and returns the request the daemon
// wrote when the run ended.
func raiseAfterRun(t *testing.T, waiting update.Request) update.Request {
	t.Helper()
	s, _, _ := updateServer(t)
	release, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	if err = update.SaveRequest(s.dataDir, waiting); err != nil {
		t.Fatal(err)
	}
	release()
	raised, found := readRequest(t, s.dataDir)
	if !found || !raised.RequestedAt.After(askedAt()) {
		t.Fatalf("request after the run = %+v (found %v), want it raised again", raised, found)
	}
	return raised
}

// TestRunEndRaisesTheWaitingRequest: a request that waited for a run is
// written again when the run ends, so the trigger watching the file runs it
// then. Only its time changes: a kept automatic install must not come back as an
// administrator's, which would override a rollback hold.
func TestRunEndRaisesTheWaitingRequest(t *testing.T) {
	for name, waiting := range map[string]update.Request{
		"install": {
			Action: update.ActionInstall, Trigger: update.TriggerRequest, RequestedAt: askedAt(), By: stepUpAdmin,
		},
		"kept automatic install": {
			Action: update.ActionInstall, Trigger: update.TriggerAutomatic, RequestedAt: askedAt(),
			By: "stem (scheduled)", Version: "9.0.0",
		},
	} {
		t.Run(name, func(t *testing.T) {
			raised := raiseAfterRun(t, waiting)
			raised.RequestedAt = askedAt()
			if raised != waiting {
				t.Fatalf("request raised as %+v, want %+v", raised, waiting)
			}
		})
	}
}

// TestOnlyTheLastHoldRaisesTheRequest: a run is over once every hold on the
// run lock is released, and releasing one twice counts once.
func TestOnlyTheLastHoldRaisesTheRequest(t *testing.T) {
	s, _, _ := updateServer(t)
	first, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	if !s.runActive() {
		t.Fatal("runActive = false with two holds out")
	}
	waiting := update.Request{
		Action: update.ActionInstall, Trigger: update.TriggerRequest, RequestedAt: askedAt(), By: stepUpAdmin,
	}
	if err = update.SaveRequest(s.dataDir, waiting); err != nil {
		t.Fatal(err)
	}

	first()
	first()
	if req, _ := readRequest(t, s.dataDir); req != waiting {
		t.Fatalf("request raised again with a hold still out: %+v", req)
	}
	second()
	if s.runActive() {
		t.Fatal("runActive = true after the last hold")
	}
	if req, _ := readRequest(t, s.dataDir); !req.RequestedAt.After(askedAt()) {
		t.Fatalf("request after the last hold = %+v, want it raised again", req)
	}
}

func readRequest(t *testing.T, dataDir string) (update.Request, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dataDir, update.RequestName))
	if os.IsNotExist(err) {
		return update.Request{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var req update.Request
	if err = json.Unmarshal(data, &req); err != nil {
		t.Fatal(err)
	}
	return req, true
}

// TestUpdateCheckerWaitsForSetup: an unclaimed daemon asks no release source,
// even with checking on (FR-F1: nothing calls out before setup completes).
func TestUpdateCheckerWaitsForSetup(t *testing.T) {
	dir := t.TempDir()
	if err := update.SaveSettings(dir, update.Settings{Mode: update.ModeCheck}); err != nil {
		t.Fatal(err)
	}
	checker, err := newUpdateChecker(dir, func() (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	src := &fakeReleases{latest: "v9.0.0"}
	checker.NewSource = func(string, string, *http.Client) (release.Source, error) { return src, nil }
	_, _ = checker.Check(t.Context())
	if n := src.requests.Load(); n != 0 {
		t.Fatalf("unclaimed daemon made %d release requests", n)
	}
}

// plantUndone puts what the updater leaves in the data directory there: the
// record of an update it undid, and the log lines of the same time.
func plantUndone(t *testing.T, s *Server, release string, cause update.Cause, until time.Time) {
	t.Helper()
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	record := update.UndoneUpdate{Version: release, At: at, Reason: "it did not come up", Cause: cause, Until: until}
	if cause == update.CauseNoRoom {
		record.Room = 1 << 30
	}
	for name, v := range map[string]any{
		update.UndoneName:    record,
		update.UndoneLogName: map[string]any{"at": at, "lines": []string{"opening the database", "<b>out of memory</b>"}},
	} {
		data, err := json.Marshal(v)
		if err == nil {
			err = os.WriteFile(filepath.Join(s.dataDir, name), data, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func runningVersion(t *testing.T, v string) {
	t.Helper()
	t.Cleanup(version.SetForTesting(v, version.Commit, version.BuildTime, version.UIBuildHash))
}

func TestUpdateStateShowsAnUndoneRelease(t *testing.T) {
	runningVersion(t, "v0.45.1")
	ahead, passed := time.Now().Add(48*time.Hour).UTC(), time.Now().Add(-time.Minute).UTC()
	for name, tc := range map[string]struct {
		mode    string
		release string
		cause   update.Cause
		until   time.Time
		want    *UndoneUpdate
	}{
		"waits for a newer release": {
			mode: "automatic", release: "0.46.0", cause: update.CauseStartLimit,
			want: &UndoneUpdate{Version: "0.46.0", Cause: "start_limit", Held: true},
		},
		"waits until a date": {
			mode: "check", release: "0.46.0", cause: update.CauseCutShort, until: ahead,
			want: &UndoneUpdate{Version: "0.46.0", Cause: "cut_short", Held: true, Until: &ahead},
		},
		"is tried again": {
			mode: "automatic", release: "0.46.0", cause: update.CauseFailed, until: passed,
			want: &UndoneUpdate{Version: "0.46.0", Cause: "failed", Until: &passed},
		},
		"updates are off": {
			mode: "off", release: "0.46.0", cause: update.CauseFailed, until: ahead,
			want: &UndoneUpdate{Version: "0.46.0", Cause: "failed"},
		},
		"waits for room": {
			mode: "automatic", release: "0.46.0", cause: update.CauseNoRoom,
			want: &UndoneUpdate{Version: "0.46.0", Cause: "no_room", Held: true, Room: 1 << 30},
		},
		"this version runs now": {mode: "automatic", release: "0.45.1", cause: update.CauseFailed, until: ahead},
	} {
		t.Run(name, func(t *testing.T) {
			s, bearer, _ := updateServer(t)
			plantUndone(t, s, tc.release, tc.cause, tc.until)
			w := send(t, s, http.MethodPut, "/api/v1/update/settings", bearer, `{"mode":"`+tc.mode+`"}`, nil)
			got := decodeUpdateState(t, w, http.StatusOK).Undone
			if strings.Contains(w.Body.String(), "out of memory") {
				t.Errorf("the state carries log lines: %s", w.Body.String())
			}
			if got != nil {
				if got.At.IsZero() {
					t.Error("no time given")
				}
				got.At = time.Time{}
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("undone = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The log lines, and why an update failed, go to who may install: the signed-in
// administrator. An API token gets neither, whatever it may read elsewhere.
func TestUpdateDetailsAreForTheAdministrator(t *testing.T) {
	const path = "/api/v1/update/undone/log"
	runningVersion(t, "v0.45.1")
	s, bearer, _ := updateServer(t)
	if w := send(t, s, http.MethodGet, path, bearer, "", nil); w.Code != http.StatusOK ||
		strings.TrimSpace(w.Body.String()) != `{"lines":[]}` {
		t.Errorf("with nothing undone: %d %s", w.Code, w.Body.String())
	}
	plantUndone(t, s, "0.46.0", update.CauseStartSilent, time.Time{})
	if err := update.SaveStatus(s.dataDir, update.Status{
		At: time.Now(), Outcome: update.OutcomeFailed, From: "0.45.1", To: "0.46.0",
		Error: "out of memory", Cause: update.CauseFailed,
	}); err != nil {
		t.Fatal(err)
	}

	refused := func(path, who, credential string, want int) {
		t.Helper()
		w := send(t, s, http.MethodGet, path, credential, "", nil)
		if w.Code != want || strings.Contains(w.Body.String(), "out of memory") {
			t.Errorf("%s read by %s: %d %s, want %d and no reason", path, who, w.Code, w.Body.String(), want)
		}
	}
	refused(path, "nobody", "", http.StatusUnauthorized)
	for _, scope := range []apitoken.Scope{apitoken.Read, apitoken.Run} {
		secret, _, err := s.apiTokens.Create(string(scope), scope, time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		refused(path, "an API token that may "+string(scope), secret, http.StatusForbidden)
		refused("/api/v1/update", "an API token that may "+string(scope), secret, http.StatusForbidden)
	}

	w := send(t, s, http.MethodGet, path, bearer, "", nil)
	var got UpdateUndoneLog
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{
		"opening the database",
		"<b>out of memory</b>",
	}; w.Code != http.StatusOK ||
		!slices.Equal(got.Lines, want) {
		t.Errorf("read by the administrator: %d %q, want %q", w.Code, got.Lines, want)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}
