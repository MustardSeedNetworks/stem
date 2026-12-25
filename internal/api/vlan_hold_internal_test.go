// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// strippingCard takes tags out of received frames until it is told not to.
type strippingCard struct {
	keeps    bool
	changes  int
	restarts bool // Whether the link restarts over a change.
}

func (c *strippingCard) Virtual(string) (bool, error)           { return false, nil }
func (c *strippingCard) Strips(string) (bool, error)            { return !c.keeps, nil }
func (c *strippingCard) StripsServiceTags(string) (bool, error) { return false, nil }
func (c *strippingCard) Address(string) (string, error)         { return "02:00:00:00:00:01", nil }
func (c *strippingCard) Link(string) (vlantags.Link, error) {
	if c.restarts {
		return vlantags.Link{Up: true, Changes: c.changes}, nil
	}
	return vlantags.Link{Up: true}, nil
}

func (c *strippingCard) SetStrips(_ string, strips bool) error {
	c.keeps = !strips
	c.changes++
	return nil
}

// runSteps has every step of a plan on a VLAN keep the tags, as a test does.
func runSteps(t *testing.T, s *Server, by requester, steps int) {
	t.Helper()
	plan := &runPlan{StartedBy: by}
	letGo := s.holdTags(plan)
	defer letGo()
	for range steps {
		step := RunPlanStep{TestType: "rfc2544_latency", Config: onVLAN100(128)}
		release, err := plan.moduleConfig("eth0", step, frameRun{}).VLAN.Card.Keep(t.Context(), "eth0")
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
}

func TestARunOrACampaignChangesTheCardOnce(t *testing.T) {
	s := newTestServer(t)
	card := &strippingCard{}
	s.vlanTags = vlantags.NewWith(s.dataDir, securedir.Options{}, card)

	runSteps(t, s, requester{}, 3)
	if card.keeps || card.changes != 2 {
		t.Errorf(
			"after a run of 3 steps: keeps %v after %d changes, want it as before after 2",
			card.keeps,
			card.changes,
		)
	}

	active := &activeCampaign{id: "OSLO", tags: s.vlanTags.Hold()}
	s.activeCampaign.Store(active)
	defer s.activeCampaign.Store(nil)
	for range 2 {
		runSteps(t, s, requester{campaign: "OSLO"}, 2)
	}
	if !card.keeps || card.changes != 3 {
		t.Errorf("between two devices: keeps %v after %d changes, want true after 3", card.keeps, card.changes)
	}
	active.tags.End()
	if card.keeps || card.changes != 4 {
		t.Errorf("after the campaign: keeps %v after %d changes, want it as before after 4", card.keeps, card.changes)
	}
}

// After a test the card may restart its link once more. Nobody has to connect a cable then.
func TestALinkThatStemRestartedIsNoMissingCable(t *testing.T) {
	s := newTestServer(t)
	s.readLink = func(string) linkspeed.Link { return linkspeed.Link{Down: true} }
	card := &strippingCard{restarts: true}
	s.vlanTags = vlantags.NewWith(s.dataDir, securedir.Options{}, card)
	hintNow := func() string {
		_, err := s.linkSpeed("eth0")
		refusal, ok := errors.AsType[*apierr.Error](err)
		if !ok {
			t.Fatalf("error %v, want a refusal", err)
		}
		return refusal.Hint
	}
	if hint := hintNow(); !strings.Contains(hint, "Connect its cable") {
		t.Errorf("without a restart: %q", hint)
	}
	runSteps(t, s, requester{}, 1)
	if hint := hintNow(); !strings.Contains(hint, "in a few seconds") {
		t.Errorf("after a restart: %q", hint)
	}
}

func TestStatusSaysThatATestWaitsForTheLink(t *testing.T) {
	s := newTestServer(t)
	plan := &runPlan{Current: 0, Steps: []RunPlanStep{{
		TestType: "rfc2544_latency", Config: onVLAN100(128), Status: stepRunning,
	}}}
	defer s.holdTags(plan)()
	onWait := plan.moduleConfig("eth0", plan.Steps[0], frameRun{}).VLAN.OnWait
	for _, waiting := range []bool{true, false} {
		onWait(waiting)
		var stats Stats
		plan.describe(&stats)
		if stats.WaitingForLink != waiting {
			t.Errorf("WaitingForLink %v while waiting is %v", stats.WaitingForLink, waiting)
		}
	}
}
