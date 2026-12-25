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
