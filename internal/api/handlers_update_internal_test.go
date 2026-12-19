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
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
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

// updateServer is a signed-in browser session on a daemon whose checker asks
// a fake source whose newest release is v9.0.0.
func updateServer(t *testing.T) (*Server, string, *fakeReleases) {
	t.Helper()
	s, bearer := stepUpServer(t)
	src := &fakeReleases{latest: "v9.0.0"}
	checker, err := update.NewChecker(updatepolicy.Product(), s.dataDir, "0.45.1", s.authManager.Claimed)
	if err != nil {
		t.Fatal(err)
	}
	s.updates = checker
	s.updates.NewSource = func(string, string, *http.Client) (release.Source, error) { return src, nil }
	return s, bearer, src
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

// TestUpdateOffMakesNoRequest is the opt-in contract (ADR-0012): a fresh
// install reads both opt-ins off, writes nothing on a GET, refuses a check
// and an install, and its checker never asks the release source.
func TestUpdateOffMakesNoRequest(t *testing.T) {
	s, bearer, src := updateServer(t)

	got := decodeUpdateState(t, send(t, s, http.MethodGet, "/api/v1/update", bearer, "", nil), http.StatusOK)
	if got.Settings != (UpdateSettings{Source: update.DefaultSource}) || got.Availability != nil ||
		got.LastAttempt != nil || got.RequestPending || got.RunActive {
		t.Fatalf("fresh install = %+v, want everything off", got)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, update.SettingsName)); !os.IsNotExist(err) {
		t.Fatalf("a GET wrote the opt-in: %v", err)
	}
	if w := send(t, s, http.MethodPost, "/api/v1/update/check", bearer, "{}", nil); w.Code != http.StatusConflict {
		t.Fatalf("check while off = %d %s, want 409", w.Code, w.Body.String())
	}
	if _, err := s.updates.Check(t.Context()); !errors.Is(err, update.ErrCheckOff) {
		t.Fatalf("Check while off = %v, want ErrCheckOff", err)
	}
	if n := src.requests.Load(); n != 0 {
		t.Fatalf("the daemon made %d update requests with checking off", n)
	}
}

func TestUpdateSettingsValidates(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		want  int
		saved update.Settings
	}{
		{
			name: "check on", body: `{"check":true,"automatic":false}`, want: http.StatusOK,
			saved: update.Settings{Check: true},
		},
		{
			name: "both on", body: `{"check":true,"automatic":true}`, want: http.StatusOK,
			saved: update.Settings{Check: true, Automatic: true},
		},
		{name: "automatic without check", body: `{"check":false,"automatic":true}`, want: http.StatusBadRequest},
		{name: "missing check", body: `{"automatic":false}`, want: http.StatusBadRequest},
		{
			name: "unknown field", body: `{"check":true,"automatic":false,"source":"https://evil"}`,
			want: http.StatusBadRequest,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, bearer, _ := updateServer(t)
			w := send(t, s, http.MethodPut, "/api/v1/update/settings", bearer, tc.body, nil)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d, body %q", w.Code, tc.want, w.Body.String())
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
	if err := update.SaveSettings(s.dataDir, update.Settings{Check: true}); err != nil {
		t.Fatal(err)
	}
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
	if !got.RequestPending {
		t.Fatalf("state after Install = %+v, want the request pending", got)
	}
	req, found, err := update.TakeRequest(s.dataDir)
	if err != nil || !found || req.By != stepUpAdmin {
		t.Fatalf("request = %+v found=%v err=%v, want one by %s", req, found, err, stepUpAdmin)
	}
}

// TestRunEndRaisesTheWaitingRequest: an Install pressed during a run waits
// for it; releasing the last hold on the run lock writes the request again so
// the trigger watching the file installs it then.
func TestRunEndRaisesTheWaitingRequest(t *testing.T) {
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
	if err = update.SaveRequest(s.dataDir, update.Request{By: stepUpAdmin}); err != nil {
		t.Fatal(err)
	}

	first()
	first()
	if req, _ := readRequest(t, s.dataDir); req.By != stepUpAdmin {
		t.Fatalf("request raised again with a hold still out: %+v", req)
	}
	second()
	if s.runActive() {
		t.Fatal("runActive = true after the last hold")
	}
	if req, found := readRequest(t, s.dataDir); !found || req.By != reraisedBy {
		t.Fatalf("request after the run = %+v (found %v), want raised again by %q", req, found, reraisedBy)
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
	if err := update.SaveSettings(dir, update.Settings{Check: true}); err != nil {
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
