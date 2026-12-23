// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// gateServer is a server of release 0.50.0 on a platform that installs at once.
func gateServer(t *testing.T) (*Server, string) {
	t.Helper()
	running := version.Version
	version.Version = "v0.50.0"
	t.Cleanup(func() { version.Version = running })
	s, bearer, _ := updateServer(t)
	s.pausesReflector = true
	return s, bearer
}

func ask(t *testing.T, s *Server, request update.Request) {
	t.Helper()
	if request.RequestedAt.IsZero() {
		request.RequestedAt = time.Now()
	}
	if err := update.SaveRequest(s.dataDir, request); err != nil {
		t.Fatal(err)
	}
}

func rollback() update.Request {
	return update.Request{Action: update.ActionRollback, Trigger: update.TriggerRequest}
}

// No check for a newer release has been made in any of these, as after a
// restart or a check that failed.
func TestWhichRequestsHoldRunsBack(t *testing.T) {
	pressed := update.Request{Action: update.ActionInstall, Trigger: update.TriggerRequest}
	automatic := func(v string) update.Request {
		return update.Request{Action: update.ActionInstall, Trigger: update.TriggerAutomatic, Version: v}
	}
	for name, tt := range map[string]struct {
		mode    update.Mode
		request update.Request
		want    bool
	}{
		"install":                        {update.ModeCheck, pressed, true},
		"install, updates off since":     {update.ModeOff, pressed, false},
		"automatic, newer":               {update.ModeAutomatic, automatic("0.51.0"), true},
		"automatic, the running release": {update.ModeAutomatic, automatic("0.50.0"), false},
		"automatic, no release named":    {update.ModeAutomatic, automatic(""), false},
		"automatic, only checking since": {update.ModeCheck, automatic("0.51.0"), false},
		"automatic, updates off since":   {update.ModeOff, automatic("0.51.0"), false},
		"roll back, updates off":         {update.ModeOff, rollback(), true},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := gateServer(t)
			if s.updateWaits() {
				t.Fatal("an update waits before anyone asked")
			}
			if err := update.SaveSettings(s.dataDir, update.Settings{Mode: tt.mode}); err != nil {
				t.Fatal(err)
			}
			ask(t, s, tt.request)
			if got := s.updateWaits(); got != tt.want {
				t.Errorf("updateWaits = %v, want %v", got, tt.want)
			}
			if _, found := readRequest(t, s.dataDir); !found {
				t.Error("a new request was dropped")
			}
		})
	}
}

// Where only a daily task installs, a refused run would help no update.
func TestARequestForTheDailyTaskHoldsNothingBack(t *testing.T) {
	s, _ := gateServer(t)
	s.pausesReflector = false
	ask(t, s, update.Request{
		Action: update.ActionRollback, Trigger: update.TriggerRequest,
		RequestedAt: time.Now().Add(-time.Hour),
	})
	s.runsFreeSince = time.Now().Add(-time.Hour)
	if s.updateWaits() {
		t.Error("runs are held back")
	}
	if _, found := readRequest(t, s.dataDir); !found {
		t.Error("the request for the daily task was dropped")
	}
}

func TestARequestNothingTakesIsGivenUp(t *testing.T) {
	const short, long = pausedRequestTimeout - time.Minute, pausedRequestTimeout + time.Second
	for name, tt := range map[string]struct {
		asked, free time.Duration // how long ago
		running     bool
		want        bool
	}{
		"not yet":                           {short, long, false, true},
		"given up":                          {long, long, false, false},
		"asked long ago, a run just ended":  {long, 0, false, true},
		"asked long ago, a run is active":   {long, long, true, true},
		"asked in the future, by its clock": {-time.Hour, long, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := gateServer(t)
			if tt.running {
				release, err := s.holdRunLock()
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			request := rollback()
			request.RequestedAt = time.Now().Add(-tt.asked)
			ask(t, s, request)
			s.runHoldsMu.Lock()
			s.runsFreeSince = time.Now().Add(-tt.free)
			s.runHoldsMu.Unlock()
			if got := s.updateWaits(); got != tt.want {
				t.Errorf("updateWaits = %v, want %v", got, tt.want)
			}
			if _, found := readRequest(t, s.dataDir); found != tt.want {
				t.Errorf("the request is there: %v, want %v", found, tt.want)
			}
		})
	}
}

// The end of a run gives the waiting update its time, however old it is.
func TestTheEndOfARunGivesTheUpdateItsTime(t *testing.T) {
	s, _ := gateServer(t)
	s.runsFreeSince = time.Now().Add(-time.Hour)
	release, err := s.holdRunLock()
	if err != nil {
		t.Fatal(err)
	}
	release()
	request := rollback()
	request.RequestedAt = time.Now().Add(-time.Hour)
	ask(t, s, request)
	if !s.updateWaits() {
		t.Error("the update was given up as soon as the run had ended")
	}
}

func saysUpdateWaits(w *httptest.ResponseRecorder) bool {
	return strings.Contains(w.Body.String(), errUpdateWaits.Message)
}

// A test and a device check wait for the update as a campaign does, and go
// ahead, as far as the update is concerned, once it is gone.
func TestAWaitingUpdateComesBeforeASingleTest(t *testing.T) {
	s, bearer := gateServer(t)
	target, err := s.devices.Add(device.Target{Name: "Lab", Address: "192.0.2.1", Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	for what, call := range map[string]struct{ path, body string }{
		"a test": {
			"/api/v1/test/start",
			`{"interface":"none0","peer":"192.0.2.1","tests":[{"testType":"udp_probe"}]}`,
		},
		"the reflector": {
			"/api/v1/test/start", `{"interface":"none0","tests":[{"testType":"reflect"}]}`,
		},
		"a device check": {"/api/v1/devices/" + target.ID + "/probe", `{"interface":"none0"}`},
	} {
		ask(t, s, rollback())
		refused := send(t, s, http.MethodPost, call.path, bearer, call.body, nil)
		if refused.Code != http.StatusConflict || !saysUpdateWaits(refused) {
			t.Errorf("%s while an update waits: %d %s, want 409", what, refused.Code, refused.Body)
		}
		if _, _, err = update.TakeRequest(s.dataDir); err != nil {
			t.Fatal(err)
		}
		if after := send(t, s, http.MethodPost, call.path, bearer, call.body, nil); saysUpdateWaits(after) {
			t.Errorf("%s after the update: still refused for it: %s", what, after.Body)
		}
	}
}

func assertRefusedForUpdate(t *testing.T, s *Server, id string, err error) {
	t.Helper()
	if refusal, ok := errors.AsType[*apierr.Error](err); !ok || refusal != errUpdateWaits {
		t.Errorf("starting the campaign: %v, want it refused for the update", err)
		s.endCampaign(t.Context(), id, errCampaignCancelled)
	}
	if s.runActive() {
		t.Error("the refused campaign holds the run lock")
	}
	if _, err = s.campaigns.Get(id); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("the refused campaign: %v, want no trace of it", err)
	}
}

// Asking for a campaign again and again must not itself take the run lock from
// the update. Letting go of that lock raises the request again, which shows.
func TestAWaitingUpdateComesBeforeTheNextCampaign(t *testing.T) {
	s, _ := gateServer(t)
	request := rollback()
	request.RequestedAt = time.Now().Add(-time.Minute).UTC()
	ask(t, s, request)
	_, err := s.startCampaign(waitingCampaign("LATE"), TestStartRequest{}, requester{})
	assertRefusedForUpdate(t, s, "LATE", err)
	if left, found := readRequest(t, s.dataDir); !found || !left.RequestedAt.Equal(request.RequestedAt) {
		t.Errorf("the request is now %+v (found %v), want it untouched: the start took the run lock", left, found)
	}
}

// An update asked for after the first look, while the campaign takes the runs.
func TestAnUpdateAskedForDuringTheStartComesFirst(t *testing.T) {
	s, _ := gateServer(t)
	s.statsMu.Lock() // the start has the run lock and waits here for the runs
	started := make(chan error, 1)
	go func() {
		_, err := s.startCampaign(waitingCampaign("RACE"), TestStartRequest{}, requester{})
		started <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); !s.runActive() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if !s.runActive() {
		t.Error("the start never took the run lock")
	}
	ask(t, s, rollback())
	s.statsMu.Unlock()
	assertRefusedForUpdate(t, s, "RACE", <-started)
	assertRunsFree(t, s)
}
