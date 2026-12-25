// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
)

// ending is one way a campaign ends: why somebody ends it, or what the link says.
type ending struct {
	why    error
	link   func() linkspeed.Link
	status campaign.Status
	reason i18n.Cause
}

func endings() map[string]ending {
	gigabit := func() linkspeed.Link { return linkspeed.Link{Mbps: 1000} }
	return map[string]ending{
		"completed": {link: gigabit, status: campaign.Completed},
		"cancelled": {
			why:    errCampaignCancelled,
			link:   gigabit,
			status: campaign.Cancelled,
			reason: errCampaignCancelled.end,
		},
		"Stem stops": {
			why:    errCampaignShutdown,
			link:   gigabit,
			status: campaign.Interrupted,
			reason: errCampaignShutdown.end,
		},
		"a slower link": {
			link:   func() linkspeed.Link { return linkspeed.Link{Mbps: 100} },
			status: campaign.Interrupted,
			reason: causeOf(fellTo(linkspeed.Speed{Mbps: 1000}, 100)),
		},
		"a fault": {
			link:   func() linkspeed.Link { panic("the test's fault") },
			status: campaign.Interrupted, reason: errCampaignFault.end,
		},
	}
}

// Whoever reads that a campaign is over may start the next one at once. So its end is
// on disk before the runs are free, and the runs are free before anyone can read it.
func TestTheRunsAreFreeBeforeTheEndIsShown(t *testing.T) {
	for name, tt := range endings() {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t)
			s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
				t.Error("a run was started")
				return nil, false
			})
			looked, proceed := make(chan struct{}, 100), make(chan struct{})
			s.UseLinkForTest(func(string) linkspeed.Link {
				looked <- struct{}{}
				<-proceed
				return tt.link()
			})
			first := launched(t, s, "FIRST")
			<-looked
			// The last hold on the runs is gone before the update lock is asked for, so
			// the campaign waits there for as long as the test holds it.
			s.updateMu.Lock()
			letGo := sync.OnceFunc(s.updateMu.Unlock)
			defer letGo()
			if tt.why != nil {
				first.end(tt.why)
			}
			close(proceed)
			waitUntil(t, "the runs are free", func() bool { return !s.runActive() })
			assertEnd(t, "before the runs were free", s.campaigns, campaign.Running, i18n.Cause{})
			assertEnd(t, "on disk", reopened(t, s), tt.status, tt.reason)

			next, err := s.holdRuns("NEXT")
			if err != nil {
				t.Fatalf("the next campaign: %v", err)
			}
			second := &activeCampaign{id: "NEXT", end: func(error) {}, done: first.done}
			s.activeCampaign.Store(second)
			letGo()
			<-first.done
			assertEnd(t, "once it has ended", s.campaigns, tt.status, tt.reason)
			if s.activeCampaign.Load() != second {
				t.Error("the next campaign is no longer the one in progress")
			}
			s.activeCampaign.Store(nil)
			next()
			assertRunsFree(t, s)
		})
	}
}

// oneStep is the shortest plan a campaign can have.
func oneStep() []RunPlanStep { return []RunPlanStep{{TestType: measure.TestUDPProbe}} }

// launched starts a campaign of this computer's own address. Stem refuses to test that,
// so no run of a device holds the runs beside the campaign.
func launched(t *testing.T, s *Server, id string) *activeCampaign {
	t.Helper()
	c, link := waitingCampaign(id), linkspeed.Speed{Mbps: 1000}
	d := &c.Devices[0]
	d.Address = ownIPv4(t)
	saved, err := s.devices.Add(device.Target{Name: d.Name, Address: d.Address, Port: d.Port})
	if err != nil {
		t.Fatal(err)
	}
	d.DeviceID = saved.ID
	if _, err = s.launchCampaign(&campaignRun{s: s, c: c, link: link, steps: oneStep()}); err != nil {
		t.Fatal(err)
	}
	return s.activeCampaign.Load()
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited 5 s until %s", what)
		}
	}
}

// reopened is the campaigns as Stem reads them from their files when it starts.
func reopened(t *testing.T, s *Server) *campaign.Store {
	t.Helper()
	store, err := campaign.Open(filepath.Join(s.dataDir, campaign.DirName), s.stateTrust)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func assertEnd(t *testing.T, when string, store *campaign.Store, status campaign.Status, why i18n.Cause) {
	t.Helper()
	if c, err := store.Get("FIRST"); err != nil || c.Status != status || !reflect.DeepEqual(c.Cause, why) {
		t.Errorf("%s: %s %+v, %v; want %s %+v", when, c.Status, c.Cause, err, status, why)
	}
}
