// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// countStarts replaces what starts the updater, answers with err, and records
// the action waiting at each start.
func countStarts(s *Server, err error) *[]update.Action {
	var starts []update.Action
	useStarter(s, &fakeStarter{start: func() error {
		if req, pending, _ := update.PendingRequest(s.dataDir); pending {
			starts = append(starts, req.Action)
		}
		return err
	}})
	return &starts
}

// fakeStarter is the updater's starter on the host. down is why it would not take
// a request; start, if set, is what happens on one.
type fakeStarter struct {
	down  error
	start func() error
}

func (f *fakeStarter) Check(context.Context) error { return f.down }

func (f *fakeStarter) Start(context.Context) error {
	if f.start == nil {
		return nil
	}
	return f.start()
}

func useStarter(s *Server, starter *fakeStarter) {
	s.requests = update.NewRequests(s.dataDir, version.GetVersion(), starter, slog.New(slog.DiscardHandler))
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
			countStarts(s, &update.StarterError{
				State: update.StarterFailed, Name: updatepolicy.WindowsUpdateTask,
				Fix: `schtasks /Run /TN "Stem Update"`, Log: `schtasks /Query /TN "Stem Update" /V /FO LIST`,
			})
			w := press(string(action))
			if w.Code != http.StatusConflict || !says(w, "did not start") {
				t.Fatalf("%s = %d %s, want a 409 that says so", action, w.Code, w.Body.String())
			}
			if _, pending, err := update.PendingRequest(s.dataDir); pending || err != nil {
				t.Fatalf("the request still waits (%v, %v)", pending, err)
			}
		})
	}
}

// The commands of each system reach the answer whole, in the words and as values.
func TestTheAnswerHoldsTheCommandsOfTheSystem(t *testing.T) {
	for system, down := range map[string]*update.StarterError{
		"systemd, off": {
			State: update.StarterOff, Name: "stem-update.path",
			Fix: "sudo systemctl unmask stem-update.path && sudo systemctl enable --now stem-update.path",
		},
		"systemd, failed": {
			State: update.StarterFailed, Name: "stem-update.path",
			Fix: "sudo systemctl reset-failed stem-update.path stem-update.service && sudo systemctl restart stem-update.path",
			Log: "sudo journalctl -u stem-update.path -u stem-update.service",
		},
		"launchd, off": {
			State: update.StarterOff, Name: "com.stem.update",
			Fix: "sudo launchctl enable system/com.stem.update && " +
				"sudo launchctl bootstrap system /Library/LaunchDaemons/com.stem.update.plist",
		},
		"task, off": {
			State: update.StarterOff, Name: "Stem Update", Fix: `schtasks /Change /TN "Stem Update" /ENABLE`,
		},
		"task, failed": {
			State: update.StarterFailed, Name: "Stem Update",
			Fix: `schtasks /Run /TN "Stem Update"`, Log: `schtasks /Query /TN "Stem Update" /V /FO LIST`,
		},
	} {
		t.Run(system, func(t *testing.T) {
			s, press := pressable(t)
			useStarter(s, &fakeStarter{down: down})
			var got struct {
				Hint string
				Text struct{ Values map[string]string }
			}
			if err := json.Unmarshal(press(string(update.ActionInstall)).Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"name": down.Name, "fix": down.Fix}
			if down.Log != "" {
				want["log"] = down.Log
			}
			if !maps.Equal(got.Text.Values, want) {
				t.Errorf("values = %q, want %q", got.Text.Values, want)
			}
			if !strings.Contains(got.Hint, "`"+down.Fix+"`") || !strings.Contains(got.Hint, down.Log) {
				t.Errorf("hint = %q", got.Hint)
			}
		})
	}
}

func updateStateOf(t *testing.T, s *Server) UpdateState {
	t.Helper()
	state, err := s.updateState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// A request the updater would not take is refused before it is saved, the answer
// and the page say what helps, and it can be asked for again once that is done.
func TestAPressThatNothingWouldTakeIsRefused(t *testing.T) {
	for _, down := range []*update.StarterError{
		{State: update.StarterMissing, Name: "stem-update.path"},
		{State: update.StarterOff, Name: "stem-update.path", Fix: "sudo enable-it", Shell: "posix"},
		{State: update.StarterFailed, Name: "stem-update.path", Fix: "sudo restart-it", Log: "sudo show-log", Shell: "posix"},
	} {
		for _, action := range []update.Action{update.ActionInstall, update.ActionRollback} {
			t.Run(string(down.State)+" "+string(action), func(t *testing.T) {
				s, press := pressable(t)
				useStarter(s, &fakeStarter{down: down})
				w := press(string(action))
				if w.Code != http.StatusConflict || !says(w, "Nothing was changed.", down.Name, down.Fix, down.Log) {
					t.Errorf("%s = %d %s, want 409 with what helps", action, w.Code, w.Body.String())
				}
				want := UpdaterDown{
					State: string(down.State), Name: down.Name, Fix: down.Fix, Log: down.Log, Shell: string(down.Shell),
				}
				wantUpdater(t, s, &want)

				starts := countStarts(s, nil)
				wantUpdater(t, s, nil)
				if w = press(string(action)); w.Code != http.StatusAccepted || len(*starts) != 1 {
					t.Errorf("asked again = %d %s, %d starts", w.Code, w.Body.String(), len(*starts))
				}
			})
		}
	}
}

// wantUpdater fails unless no request waits and the page gets want.
func wantUpdater(t *testing.T, s *Server, want *UpdaterDown) {
	t.Helper()
	if got := updateStateOf(t, s); got.PendingAction != nil || !reflect.DeepEqual(got.Updater, want) {
		t.Errorf("waiting %v, updater %+v; want nothing and %+v", got.PendingAction, got.Updater, want)
	}
}

func says(w *httptest.ResponseRecorder, all ...string) bool {
	return !slices.ContainsFunc(all, func(text string) bool { return !strings.Contains(w.Body.String(), text) })
}

// The answer must not say that nothing was changed while the request is still there.
func TestAPressWhoseRequestIsStillThere(t *testing.T) {
	s, press := pressable(t)
	useStarter(s, &fakeStarter{start: func() error {
		if err := os.WriteFile(filepath.Join(s.dataDir, update.RequestName), []byte("{"), 0o600); err != nil {
			t.Error(err)
		}
		return &update.StarterError{State: update.StarterFailed, Name: updatepolicy.WindowsUpdateTask}
	}})
	if w := press("install"); w.Code != http.StatusInternalServerError || !says(w, "may still take it") {
		t.Fatalf("install = %d %s, want a 500 that says so", w.Code, w.Body.String())
	}
}

// Windows can take half a minute to start the updater. The page does not wait for that.
func TestAPressHoldsNoPageUp(t *testing.T) {
	s, press := pressable(t)
	useStarter(s, &fakeStarter{start: func() error {
		shown := make(chan error, 1)
		go func() {
			_, err := s.updateState(context.WithoutCancel(t.Context()))
			shown <- err
		}()
		select {
		case err := <-shown:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the press holds the page up")
		}
		return nil
	}})
	if w := press("install"); w.Code != http.StatusAccepted {
		t.Fatalf("install = %d %s, want 202", w.Code, w.Body.String())
	}
}

// The page says that nothing took a rollback, and it can be asked for again.
func TestARollbackThatNothingTookExpires(t *testing.T) {
	s, press := pressable(t)
	countStarts(s, nil)
	if err := update.SaveRequest(s.dataDir, update.Request{
		Action: update.ActionRollback, Trigger: update.TriggerRequest, Version: "0.45.0",
		RequestedAt: time.Now().Add(-time.Hour), By: stepUpAdmin,
	}); err != nil {
		t.Fatal(err)
	}
	got := updateStateOf(t, s)
	if got.PendingAction != nil || got.LastAttempt == nil || got.LastAttempt.Outcome != update.OutcomeRollbackRefused {
		t.Fatalf("waiting %v, last attempt %+v; want a refused rollback", got.PendingAction, got.LastAttempt)
	}
	if w := press("rollback"); w.Code != http.StatusAccepted {
		t.Fatalf("asked again = %d %s, want 202", w.Code, w.Body.String())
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
	useStarter(f.s, &fakeStarter{down: &update.StarterError{State: update.StarterOff, Name: "stem-update.path"}})
	saveInstallRequest(t, f.s)
	start := time.Now()
	f.tick(start)
	f.tick(start.Add(reflectorIdleWindow))

	if _, pending, err := update.PendingRequest(f.s.dataDir); pending || err != nil {
		t.Fatalf("the request still waits (%v, %v)", pending, err)
	}
	status, found, err := update.LoadStatus(f.s.dataDir)
	if err != nil || !found || status.Outcome != update.OutcomeFailed ||
		!strings.Contains(status.Error, "stem-update.path is off") {
		t.Fatalf("last attempt = %+v (%v, %v), want the failure", status, found, err)
	}
	f.tick(start.Add(reflectorIdleWindow + reflectorPauseTick))
	if len(f.starts) != 1 {
		t.Fatalf("reflector starts = %d, want 1", len(f.starts))
	}
}
