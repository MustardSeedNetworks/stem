// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// restartedCard is a card whose link goes down when it is told to, and returns.
type restartedCard struct {
	vlantags.Card

	changes int
	upAt    time.Time
	mbps    float64 // when it is up
}

func (c *restartedCard) up() bool { return !time.Now().Before(c.upAt) }

func (c *restartedCard) Link(string) (vlantags.Link, error) {
	if c.up() {
		return vlantags.Link{Up: true, Changes: c.changes + 1}, nil
	}
	return vlantags.Link{Changes: c.changes}, nil
}

// restartLink has the link of s's only port restart, and return after a while.
func restartLink(s *Server, returns time.Duration) *restartedCard {
	card := &restartedCard{mbps: 1000}
	s.vlanTags = vlantags.NewWith(s.dataDir, securedir.Options{}, card)
	s.readLink = func(string) linkspeed.Link {
		if card.up() {
			return linkspeed.Link{Mbps: card.mbps}
		}
		return linkspeed.Link{Down: true}
	}
	_, _ = s.linkSpeed("eth0") // As the run that caused it did.
	s.vlanTags.Restart("eth0", func() {
		card.changes, card.upAt = card.changes+2, time.Now().Add(returns)
	})
	return card
}

// A test may start right after another one. It waits for the link itself.
func TestATestStartsWhileStemRestartsTheLink(t *testing.T) {
	s := newTestServer(t)
	synctest.Test(t, func(t *testing.T) {
		card := restartLink(s, 3*time.Second)
		if speed, err := s.linkSpeed("eth0"); err != nil || speed.Mbps != 1000 {
			t.Errorf("speed %+v, error %v, want what it was before the restart", speed, err)
		}
		var told []bool
		start := time.Now()
		err := s.linkIsBack(t.Context(), "eth0", func(waiting bool) { told = append(told, waiting) })
		if took := time.Since(start); err != nil || took < 3*time.Second || len(told) != 2 {
			t.Errorf("error %v after %v, told %v", err, took, told)
		}
		// Now somebody pulls the cable.
		card.changes, card.upAt = card.changes+2, time.Now().Add(time.Hour)
		if _, err = s.linkSpeed("eth0"); err == nil || !strings.Contains(err.Error(), "has no link") {
			t.Errorf("error %v, want no link", err)
		}
	})
}

func TestACampaignWaitsForTheLinkThatStemRestarts(t *testing.T) {
	s := newTestServer(t)
	for name, tc := range map[string]struct {
		returns time.Duration
		mbps    float64
		reason  string
	}{
		"it returns":         {3 * time.Second, 1000, ""},
		"it returns slower":  {3 * time.Second, 100, "100"},
		"it does not return": {time.Hour, 1000, "This computer's link did not come back"},
	} {
		synctest.Test(t, func(t *testing.T) {
			restartLink(s, tc.returns).mbps = tc.mbps
			run := &campaignRun{
				s: s, request: TestStartRequest{Interface: "eth0"}, link: linkspeed.Speed{Mbps: 1000},
			}
			err := run.over(t.Context())
			ended, early := errors.AsType[*earlyEndError](err)
			if early != (tc.reason != "") {
				t.Fatalf("%s: error %v", name, err)
			}
			if !early {
				return
			}
			if ended.status != campaign.Interrupted || !strings.Contains(ended.end.Reason, tc.reason) {
				t.Errorf("%s: %s, %q, want %q", name, ended.status, ended.end.Reason, tc.reason)
			}
			if ended.end.Failure == nil {
				t.Errorf("%s: the page has no code to say it in Spanish", name)
			}
		})
	}
}

// A test is sized for the speed that the link had when its run started. Stem never sends more
// than the link carries, so a link that returns slower ends the run before the first frame.
func TestNothingIsSentOnALinkThatReturnsSlower(t *testing.T) {
	s := newTestServer(t)
	step := RunPlanStep{TestType: measure.TestUDPProbe}
	paced := linkspeed.Speed{Mbps: 1000}
	for name, ends := range map[string]func(ctx context.Context, s *Server, plan *runPlan) error{
		"before the test": func(ctx context.Context, s *Server, plan *runPlan) error {
			// Without an executor, a step that goes on panics.
			_, err := s.measureStep(ctx, nil, plan, "eth0", step)
			return err
		},
		"as the test opens its path": func(ctx context.Context, _ *Server, plan *runPlan) error {
			return plan.moduleConfig("eth0", step, frameRun{}).VLAN.Card.WaitForLink(ctx, "eth0", nil)
		},
	} {
		plan := &runPlan{Link: paced}
		synctest.Test(t, func(t *testing.T) {
			card := restartLink(s, 3*time.Second)
			defer s.holdTags(plan)()
			if speed, err := s.linkSpeed("eth0"); err != nil || speed.Mbps != 1000 {
				t.Errorf("%s: the run starts at %+v, %v", name, speed, err)
			}
			card.mbps = 100
			err := ends(t.Context(), s, plan)
			if !errors.Is(err, errLinkFell) || !strings.Contains(causeOf(err).Reason, "100") {
				t.Errorf("%s: error %v, want %v", name, err, errLinkFell)
			}
		})
	}
}

// A switch may hold the port for half a minute after the link is back.
func TestAReflectorIsAskedUntilTheSwitchForwards(t *testing.T) {
	s := newTestServer(t)
	refused := &refsession.RefusedError{Reason: refsession.ReasonIdle}
	unreachable := errors.New("reach the reflector: no route to host")
	for name, tc := range map[string]struct {
		restarts bool
		forwards time.Duration // from when the reflector can be reached
		says     error         // what it says then
		stops    time.Duration // the run ends, 0 for never
		want     error
		within   time.Duration
	}{
		"in time":     {restarts: true, forwards: 30 * time.Second, within: 31 * time.Second},
		"never":       {restarts: true, forwards: time.Hour, want: unreachable, within: 41 * time.Second},
		"it refuses":  {restarts: true, says: refused, want: refused, within: time.Second},
		"no restart":  {forwards: time.Hour, want: unreachable, within: time.Second},
		"the run end": {restarts: true, forwards: time.Hour, stops: 5 * time.Second, want: unreachable, within: 6 * time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			restartLink(s, 0)
			if !tc.restarts {
				s.vlanTags = vlantags.NewWith(s.dataDir, securedir.Options{}, &restartedCard{})
			}
			if err := s.linkIsBack(t.Context(), "eth0", nil); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.stops > 0 {
				time.AfterFunc(tc.stops, cancel)
			}
			start := time.Now()
			_, err := onceForwarding(ctx, s, "eth0", func() (refsession.State, error) {
				if time.Since(start) < tc.forwards {
					return refsession.State{}, unreachable
				}
				return refsession.State{}, tc.says
			})
			if took := time.Since(
				start,
			); !errors.Is(err, tc.want) || took > tc.within ||
				took < min(tc.forwards, tc.within-2*time.Second) {
				t.Errorf("%s: error %v after %v, want %v within %v", name, err, took, tc.want, tc.within)
			}
		})
	}
}

// A question whether somebody answers is no reason to restart the link.
func TestOnlyAProbeLeavesTheCardAlone(t *testing.T) {
	step := RunPlanStep{TestType: measure.TestUDPProbe}
	for _, probe := range []bool{true, false} {
		plan := &runPlan{StartedBy: requester{probe: probe}}
		if got := plan.moduleConfig("eth0", step, frameRun{}).PacketSocket; got != probe {
			t.Errorf("a probe %v: without XDP %v", probe, got)
		}
	}
}

// pullCable has the link of s's only port go down now, and return after a while.
func pullCable(s *Server, returns time.Duration) {
	card := restartLink(s, 0)
	s.vlanTags = vlantags.NewWith(s.dataDir, securedir.Options{}, card)
	card.changes, card.upAt = card.changes+2, time.Now().Add(returns)
}

// The first test needs a link that is there. Before the others somebody may be moving a cable.
func TestTheNextTestWaitsForACableThatIsMoved(t *testing.T) {
	s := newTestServer(t)
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return attachingExecutor{new(int)}, nil }, true
	}
	step := RunPlanStep{TestType: measure.TestUDPProbe, Module: "measure"}
	for name, tc := range map[string]struct {
		current int
		returns time.Duration
		cancel  time.Duration
		took    time.Duration
		want    string // the page's code, "" for a test that ran
	}{
		"the first test":      {returns: 3 * time.Second, want: "refused"},
		"the cable is in":     {current: 1, returns: 3 * time.Second, took: 3250 * time.Millisecond},
		"it stays out":        {current: 1, returns: time.Hour, took: 10 * time.Second, want: "no_link"},
		"the run is canceled": {current: 1, returns: time.Hour, cancel: 2 * time.Second, took: 2 * time.Second, want: "canceled"},
	} {
		synctest.Test(t, func(t *testing.T) {
			plan := &runPlan{Current: tc.current, Link: linkspeed.Speed{Mbps: 1000}, Steps: []RunPlanStep{
				{Status: stepRunning}, {Status: stepRunning},
			}}
			pullCable(s, tc.returns)
			defer s.holdTags(plan)()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel > 0 {
				time.AfterFunc(tc.cancel, cancel)
			}
			var during Stats
			time.AfterFunc(time.Second+time.Millisecond, func() {
				s.statsMu.Lock()
				defer s.statsMu.Unlock()
				plan.describe(&during)
			})
			start := time.Now()
			_, err := s.executePlanStep(ctx, plan, "lo", step)
			took := time.Since(start)
			var got string
			switch {
			case errors.Is(err, context.Canceled):
				got = "canceled"
			case errors.Is(err, errLinkSpeed):
				got = "refused"
			case err != nil:
				got = string(classifyRunFailure(err).Failure.Code)
			}
			if got != tc.want || took != tc.took {
				t.Errorf("%s: %q after %v (%v), want %q after %v", name, got, took, err, tc.want, tc.took)
			}
			time.Sleep(2 * time.Second)
			if tc.took > 0 && during.NoLinkSeconds != 9 || plan.NoLinkSeconds != 0 {
				t.Errorf(
					"%s: %d seconds left after 1, and %d at the end",
					name,
					during.NoLinkSeconds,
					plan.NoLinkSeconds,
				)
			}
		})
	}
}

func TestACampaignWaitsForACableBetweenTwoDevices(t *testing.T) {
	s := newTestServer(t)
	for name, tc := range map[string]struct {
		tested  int
		returns time.Duration
		took    time.Duration
		reason  string
	}{
		"the first device": {returns: 3 * time.Second, reason: "has no link"},
		"the cable is in":  {tested: 1, returns: 3 * time.Second, took: 3250 * time.Millisecond},
		"it stays out":     {tested: 1, returns: time.Hour, took: 10 * time.Second, reason: "no link after 10 s"},
	} {
		synctest.Test(t, func(t *testing.T) {
			pullCable(s, tc.returns)
			run := &campaignRun{
				s: s, request: TestStartRequest{Interface: "eth0"}, link: linkspeed.Speed{Mbps: 1000},
				c: campaign.Campaign{Devices: []campaign.DeviceResult{{Attempts: tc.tested}, {}}},
			}
			start := time.Now()
			err := run.over(t.Context())
			if took := time.Since(start); took != tc.took {
				t.Errorf("%s: after %v, want %v", name, took, tc.took)
			}
			ended, early := errors.AsType[*earlyEndError](err)
			if early != (tc.reason != "") || early && !strings.Contains(ended.end.Reason, tc.reason) {
				t.Errorf("%s: error %v, want %q", name, err, tc.reason)
			}
			if run.c.NoLinkSeconds != 0 {
				t.Errorf("%s: %d seconds left to wait", name, run.c.NoLinkSeconds)
			}
		})
	}
}

// A device is probed before its tests, and the cable may be out by then.
func TestACampaignWaitsForACableAfterTheProbe(t *testing.T) {
	s := newTestServer(t)
	synctest.Test(t, func(t *testing.T) {
		pullCable(s, time.Hour)
		run := &campaignRun{
			s:       s,
			request: TestStartRequest{Interface: "eth0"},
			link:    linkspeed.Speed{Mbps: 1000},
			c: campaign.Campaign{
				Devices: []campaign.DeviceResult{{State: campaign.Tested, Attempts: 1}, {Attempts: 1}},
			},
		}
		start := time.Now()
		ended, early := errors.AsType[*earlyEndError](run.test(t.Context(), &run.c.Devices[1]))
		if took := time.Since(start); !early || took != 10*time.Second ||
			!strings.Contains(ended.end.Reason, "no link after 10 s") {
			t.Errorf("ended %v after %v", ended, took)
		}
		if got := run.c.Devices[1].State; got == campaign.Failed {
			t.Error("the device is called failed, for want of this computer's link")
		}
	})
}
