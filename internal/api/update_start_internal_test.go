// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/version"
)

// countStarts replaces what starts the updater, answers with err, and records
// the action waiting at each start.
func countStarts(s *Server, err error) *[]update.Action {
	var starts []update.Action
	s.startUpdate = func(context.Context) error {
		if req, pending, _ := update.PendingRequest(s.dataDir); pending {
			starts = append(starts, req.Action)
		}
		return err
	}
	return &starts
}

// pressable is a daemon on which Install and Roll back can both be pressed.
func pressable(t *testing.T) (*Server, func(action string) *httptest.ResponseRecorder) {
	t.Helper()
	s, bearer, _ := updateServer(t)
	send(t, s, http.MethodPost, "/api/v1/update/check", bearer, "{}", nil)
	point := `{"version":"0.45.0","replacedBy":"` + version.GetVersion() + `","at":"2026-12-19T10:00:00Z"}`
	if err := os.WriteFile(filepath.Join(s.dataDir, update.RollbackName), []byte(point), 0o600); err != nil {
		t.Fatal(err)
	}
	return s, func(action string) *httptest.ResponseRecorder {
		body := "{}"
		if action == string(update.ActionRollback) {
			body = `{"version":"0.45.0"}`
		}
		return send(t, s, http.MethodPost, "/api/v1/update/"+action, bearer, body,
			map[string]string{StepUpHeader: grantedToken(t, s, bearer)})
	}
}

// Windows has no watch on the request file, so a press that starts nothing
// waits for the daily run (#2630).
func TestAPressStartsTheUpdater(t *testing.T) {
	for _, action := range []update.Action{update.ActionInstall, update.ActionRollback} {
		t.Run(string(action), func(t *testing.T) {
			s, press := pressable(t)
			starts := countStarts(s, nil)
			if w := press(string(action)); w.Code != http.StatusAccepted {
				t.Fatalf("%s = %d %s, want 202", action, w.Code, w.Body.String())
			}
			if len(*starts) != 1 || (*starts)[0] != action {
				t.Fatalf("starts = %v, want one with the %s saved", *starts, action)
			}
		})
	}
}

func TestAPressThatStartsNothingIsWithdrawn(t *testing.T) {
	for _, action := range []update.Action{update.ActionInstall, update.ActionRollback} {
		t.Run(string(action), func(t *testing.T) {
			s, press := pressable(t)
			countStarts(s, errors.New("access denied"))
			w := press(string(action))
			if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "could not be started") {
				t.Fatalf("%s = %d %s, want a 500 that says so", action, w.Code, w.Body.String())
			}
			if _, pending, err := update.PendingRequest(s.dataDir); pending || err != nil {
				t.Fatalf("the request still waits (%v, %v)", pending, err)
			}
		})
	}
}

// During a run the updater would only find the run lock held. A start then can
// also swallow the one at the end of the run: Windows runs a task once at a time.
func TestAPressDuringARunStartsTheUpdaterWhenItEnds(t *testing.T) {
	s, press := pressable(t)
	starts := countStarts(s, nil)
	release, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	if w := press("install"); w.Code != http.StatusAccepted {
		t.Fatalf("install during a run = %d %s, want 202", w.Code, w.Body.String())
	}
	if len(*starts) != 0 {
		t.Fatalf("starts during the run = %v, want none", *starts)
	}
	release()
	if len(*starts) != 1 || (*starts)[0] != update.ActionInstall {
		t.Fatalf("starts after the run = %v, want the install", *starts)
	}
}

// Run later, a rollback would discard what the run saved.
func TestARollbackDuringARunIsRefused(t *testing.T) {
	s, press := pressable(t)
	starts := countStarts(s, nil)
	release, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	if w := press("rollback"); w.Code != http.StatusConflict {
		t.Fatalf("roll back during a run = %d %s, want 409", w.Code, w.Body.String())
	}
	release()
	if _, pending, readErr := update.PendingRequest(s.dataDir); pending || readErr != nil || len(*starts) != 0 {
		t.Fatalf("after the run: waiting %v (%v), starts %v; want nothing", pending, readErr, *starts)
	}
}

func TestARollbackOnARunningReflectorSaysHowToStopIt(t *testing.T) {
	s, press := pressable(t)
	s.reflectorHooks.current = func() pausableReflector { return &fakeReflector{running: true} }
	release, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	w := press("rollback")
	if body := w.Body.String(); w.Code != http.StatusConflict ||
		!strings.Contains(body, "Stop the reflector first") || !strings.Contains(body, "`stem reflect`") {
		t.Fatalf("roll back = %d %s, want 409 with how to stop the reflector", w.Code, body)
	}
}

// Both write one request file, so the second would replace the first.
func TestAPressDoesNotReplaceAWaitingRequest(t *testing.T) {
	for _, first := range []update.Action{update.ActionInstall, update.ActionRollback} {
		for _, second := range []update.Action{update.ActionInstall, update.ActionRollback} {
			t.Run(string(first)+" then "+string(second), func(t *testing.T) {
				s, press := pressable(t)
				starts := countStarts(s, nil)
				if w := press(string(first)); w.Code != http.StatusAccepted {
					t.Fatalf("%s = %d %s, want 202", first, w.Code, w.Body.String())
				}
				waiting, _ := readRequest(t, s.dataDir)
				if w := press(string(second)); w.Code != http.StatusConflict {
					t.Fatalf("%s = %d %s, want 409", second, w.Code, w.Body.String())
				}
				if now, found := readRequest(t, s.dataDir); !found || now != waiting || len(*starts) != 1 {
					t.Fatalf("waiting: %+v (found %v), %d starts; want %+v and one", now, found, len(*starts), waiting)
				}
			})
		}
	}
}

func TestPausingTheReflectorStartsTheUpdater(t *testing.T) {
	f := newPauseFixture(t)
	starts := countStarts(f.s, nil)
	saveInstallRequest(t, f.s)
	start := time.Now()
	f.tick(start)
	if len(*starts) != 0 {
		t.Fatal("the updater started while the reflector ran")
	}
	f.tick(start.Add(reflectorIdleWindow))
	if f.fake.IsRunning() || len(*starts) != 1 {
		t.Fatalf("running = %v, starts = %v; want it paused and the updater started", f.fake.IsRunning(), *starts)
	}
}

// Nobody waits for an answer when a run ends, so a start that fails then shows
// as the last attempt, and the reflector that was paused for it runs again.
func TestAPauseThatStartsNothingIsReportedAndUndone(t *testing.T) {
	f := newPauseFixture(t)
	countStarts(f.s, errors.New("access denied"))
	saveInstallRequest(t, f.s)
	start := time.Now()
	f.tick(start)
	f.tick(start.Add(reflectorIdleWindow))

	if _, pending, err := update.PendingRequest(f.s.dataDir); pending || err != nil {
		t.Fatalf("the request still waits (%v, %v)", pending, err)
	}
	status, found, err := update.LoadStatus(f.s.dataDir)
	if err != nil || !found || status.Outcome != update.OutcomeFailed ||
		!strings.Contains(status.Error, "could not be started") {
		t.Fatalf("last attempt = %+v (%v, %v), want the failure", status, found, err)
	}
	f.tick(start.Add(reflectorIdleWindow + reflectorPauseTick))
	if len(f.starts) != 1 {
		t.Fatalf("reflector starts = %d, want 1", len(f.starts))
	}
}
