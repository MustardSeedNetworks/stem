// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"slices"
	"testing"
	"unsafe"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// strippingCard takes tags out of received frames until it is told not to.
type strippingCard struct {
	keeps   bool
	changes int
}

func (c *strippingCard) Virtual(string) (bool, error)           { return false, nil }
func (c *strippingCard) Strips(string) (bool, error)            { return !c.keeps, nil }
func (c *strippingCard) StripsServiceTags(string) (bool, error) { return false, nil }
func (c *strippingCard) Address(string) (string, error)         { return "02:00:00:00:00:01", nil }
func (c *strippingCard) Link(string) (vlantags.Link, error)     { return vlantags.Link{Up: true}, nil }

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

// portProgram is an XDP program that stays on the port between tests.
type portProgram struct{ attached *int }

func (portProgram) Lend(use func(unsafe.Pointer)) { use(nil) }
func (p portProgram) Release()                    { *p.attached-- }

// attachingExecutor takes the run's program, as a dataplane does.
type attachingExecutor struct{ attached *int }

func (attachingExecutor) Close() {}

func (e attachingExecutor) Execute(_ string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	cfg.VLAN.Card.Program(cfg.Interface, func() modtypes.KeptProgram {
		*e.attached++
		return portProgram(e)
	})
	return &modtypes.Result{Verdict: modtypes.VerdictPass}, nil
}

func TestTheProgramStaysExceptForATCPTest(t *testing.T) {
	s := newTestServer(t)
	s.vlanTags = vlantags.NewWith(s.dataDir, securedir.Options{}, &strippingCard{})
	attached := 0
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return attachingExecutor{&attached}, nil }, true
	}
	plan := &runPlan{}
	letGo := s.holdTags(plan)
	var after []int
	for _, test := range []string{"udp_probe", "udp_probe", certify.TestTCPThroughput, "udp_probe"} {
		// The TCP test goes no further than the search for its paired reflector here.
		_, err := s.executePlanStep(t.Context(), plan, "lo", RunPlanStep{TestType: test, Module: "measure"})
		if err != nil && test != certify.TestTCPThroughput {
			t.Fatalf("%s: %v", test, err)
		}
		after = append(after, attached)
	}
	if want := []int{1, 1, 0, 1}; !slices.Equal(after, want) {
		t.Errorf("programs on the port after each test: %v, want %v", after, want)
	}
	letGo()
	if attached != 0 {
		t.Errorf("%d programs on the port after the run", attached)
	}
}
