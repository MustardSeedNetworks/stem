// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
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
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

// gateServer is a server of release 0.50.0.
func gateServer(t *testing.T) (*Server, string) {
	t.Helper()
	running := version.Version
	version.Version = "v0.50.0"
	t.Cleanup(func() { version.Version = running })
	s, bearer, _ := updateServer(t)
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
	return update.Request{Action: update.ActionRollback, Trigger: update.TriggerRequest, Version: "0.49.0"}
}

func install() update.Request {
	return update.Request{Action: update.ActionInstall, Trigger: update.TriggerRequest}
}

// No check for a newer release has been made in any of these, as after a
// restart or a check that failed.
func TestWhichRequestsHoldRunsBack(t *testing.T) {
	automatic := func(v string) update.Request {
		return update.Request{Action: update.ActionInstall, Trigger: update.TriggerAutomatic, Version: v}
	}
	for name, tt := range map[string]struct {
		mode    update.Mode
		request update.Request
		want    bool
	}{
		"install":                        {update.ModeCheck, install(), true},
		"install, updates off since":     {update.ModeOff, install(), false},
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

// agree makes the server's own clocks say that it first saw the waiting request
// seen ago, and that the last run ended free ago.
func agree(s *Server, request update.Request, seen, free time.Duration) {
	s.updateMu.Lock()
	s.noticed = noticedRequest{request: request, at: time.Now().Add(-seen)}
	s.updateMu.Unlock()
	s.runHoldsMu.Lock()
	s.runsFreeSince = time.Now().Add(-free)
	s.runHoldsMu.Unlock()
}

func TestARequestNothingTakesIsGivenUp(t *testing.T) {
	const short, long = pausedRequestTimeout - time.Minute, pausedRequestTimeout + time.Second
	for name, tt := range map[string]struct {
		seen, free time.Duration // how long ago
		running    bool
		want       bool
	}{
		"not yet":                         {short, long, false, true},
		"given up":                        {long, long, false, false},
		"seen long ago, a run just ended": {long, 0, false, true},
		"seen long ago, a run is active":  {long, long, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			s, bearer := gateServer(t)
			if tt.running {
				release, err := s.holdRunLock()
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			request := rollback()
			request.RequestedAt = time.Now()
			ask(t, s, request)
			agree(s, request, tt.seen, tt.free)
			if got := s.updateWaits(); got != tt.want {
				t.Errorf("updateWaits = %v, want %v", got, tt.want)
			}
			if _, found := readRequest(t, s.dataDir); found != tt.want {
				t.Errorf("the request is there: %v, want %v", found, tt.want)
			}
			last := decodeUpdateState(
				t, send(t, s, http.MethodGet, "/api/v1/update", bearer, "", nil), http.StatusOK).LastAttempt
			if shown := last != nil && last.Outcome == outcomeNotTaken && last.From == "v0.50.0"; shown == tt.want {
				t.Errorf("last attempt = %+v, want the dropped request there only once it is dropped", last)
			}
		})
	}
}

// The time in a request is no measure of how long it has waited: the clock may
// have been set, back by seconds or forward by years.
func TestSettingTheClockDoesNotGiveARequestUp(t *testing.T) {
	for _, off := range []time.Duration{2 * time.Second, -time.Hour, 24 * 365 * time.Hour} {
		t.Run(off.String(), func(t *testing.T) {
			s, _ := gateServer(t)
			request := rollback()
			request.RequestedAt = time.Now().Add(off)
			ask(t, s, request)
			s.runsFreeSince = time.Now().Add(-time.Hour)
			for range 2 {
				if !s.updateWaits() {
					t.Error("a new request was given up")
				}
			}
			agree(s, request, pausedRequestTimeout, time.Hour)
			if s.updateWaits() {
				t.Error("the request still waits after its time")
			}
		})
	}
}

// Seen by the worker that looks every few seconds, not first by the start that
// is refused.
func TestARequestIsNoticedWithoutAStart(t *testing.T) {
	s, _ := gateServer(t)
	request := rollback()
	request.RequestedAt = time.Now()
	ask(t, s, request)
	s.reflectorPauseTick(reflectorSample{}, time.Now())
	first := s.noticed.at
	if first.IsZero() {
		t.Fatal("the request was not noticed")
	}
	s.updateWaits()
	if !s.noticed.at.Equal(first) {
		t.Error("looking again started its time again")
	}
}

// The daemon raises a request by saving it again with a new time.
func TestARaisedRequestGetsItsTimeAgain(t *testing.T) {
	s, _ := gateServer(t)
	request := install()
	request.RequestedAt = askedAt()
	ask(t, s, request)
	agree(s, request, time.Hour, time.Hour)
	s.reraiseUpdateRequest(reraisedBy)
	if !s.updateWaits() {
		t.Error("the request was given up as soon as it was raised")
	}
}

// An update that was cut off has to be finished; a dropped request does not
// hide that.
func TestADroppedRequestDoesNotHideACutOffUpdate(t *testing.T) {
	s, _ := gateServer(t)
	cut := update.Status{At: time.Now().UTC(), Outcome: update.OutcomeUnsettled, From: "0.49.0", To: "0.50.0"}
	if err := update.SaveStatus(s.dataDir, cut); err != nil {
		t.Fatal(err)
	}
	request := rollback()
	request.RequestedAt = time.Now()
	ask(t, s, request)
	agree(s, request, time.Hour, time.Hour)
	if s.updateWaits() {
		t.Error("the request still waits")
	}
	if last, _, err := update.LoadStatus(s.dataDir); err != nil || last.Outcome != update.OutcomeUnsettled {
		t.Errorf("last attempt = %+v (%v), want the update that was cut off", last, err)
	}
}

func TestARequestLeftByACrashIsRaisedAtStart(t *testing.T) {
	for name, tt := range map[string]struct {
		hold func(s *Server) (func(), error)
		want int
	}{
		"nothing running": {func(*Server) (func(), error) { return func() {}, nil }, 1},
		// The end of the run raises it.
		"a reflector started at boot": {func(s *Server) (func(), error) { return s.holdRunLock() }, 0},
		"an update installing": {func(s *Server) (func(), error) {
			return update.NewRunGuard(s.dataDir).Acquire()
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := gateServer(t)
			starts := countStarts(s, nil)
			request := install()
			request.RequestedAt = askedAt()
			ask(t, s, request)
			release, err := tt.hold(s)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			s.raiseRequestLeftAtStart()
			if len(*starts) != tt.want {
				t.Errorf("the updater was started %d times, want %d", len(*starts), tt.want)
			}
			left, found := readRequest(t, s.dataDir)
			if raised := left.RequestedAt.After(askedAt()); !found || raised != (tt.want == 1) {
				t.Errorf("the request is %+v (found %v), raised %v", left, found, raised)
			}
			if s.runActive() != (name == "a reflector started at boot") {
				t.Error("looking for the request changed the holds on the run lock")
			}
		})
	}
}

// Nobody is watching when it would run, and it discards what was saved since.
func TestARollbackLeftByACrashIsDroppedAtStart(t *testing.T) {
	s, bearer := gateServer(t)
	starts := countStarts(s, nil)
	ask(t, s, rollback())
	s.raiseRequestLeftAtStart()
	if _, found := readRequest(t, s.dataDir); found || len(*starts) != 0 {
		t.Errorf("still waiting: %v, starts %v; want it dropped", found, *starts)
	}
	last := decodeUpdateState(
		t, send(t, s, http.MethodGet, "/api/v1/update", bearer, "", nil), http.StatusOK).LastAttempt
	if last == nil || last.Outcome != update.OutcomeRollbackRefused || last.Error == "" {
		t.Errorf("last attempt = %+v, want the refusal and its reason", last)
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

// The workers Stem starts with do it, not only the function.
func TestTheWorkersRaiseARequestLeftAtStart(t *testing.T) {
	s, _ := gateServer(t)
	started := make(chan struct{}, 1)
	s.startUpdate = func(context.Context) error {
		started <- struct{}{}
		return nil
	}
	ask(t, s, install())
	workers := newBackgroundComponents(s)
	workers.Start(t.Context())
	defer workers.Stop()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the updater was not started")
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
	request := install()
	request.RequestedAt = time.Now().Add(-time.Minute).UTC()
	ask(t, s, request)
	_, err := s.launchCampaign(waitingCampaign("LATE"), TestStartRequest{}, requester{}, linkspeed.Speed{})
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
		_, err := s.launchCampaign(waitingCampaign("RACE"), TestStartRequest{}, requester{}, linkspeed.Speed{})
		started <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); !s.runActive() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if !s.runActive() {
		t.Error("the start never took the run lock")
	}
	ask(t, s, install())
	s.statsMu.Unlock()
	assertRefusedForUpdate(t, s, "RACE", <-started)
	assertRunsFree(t, s)
}
