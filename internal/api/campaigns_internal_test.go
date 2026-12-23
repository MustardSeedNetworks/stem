// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// waitingCampaign is a campaign of one device, ready to start.
func waitingCampaign(id string) campaign.Campaign {
	return campaign.Campaign{
		ID: id, Status: campaign.Running, StartAt: time.Now(), Tests: json.RawMessage(`[]`),
		Devices: []campaign.Device{{Name: "Oslo", Address: "192.0.2.10", Port: 3842, State: campaign.Waiting}},
	}
}

func assertRunsFree(t *testing.T, s *Server) {
	t.Helper()
	if s.runActive() {
		t.Error("the run lock is still held: no update can be installed")
	}
	release, err := s.holdRuns("next")
	if err != nil {
		t.Fatalf("the next campaign: %v, want the runs free", err)
	}
	release()
}

// A campaign that cannot be stored does not start, and lets go of everything it
// had taken.
func TestACampaignThatCannotBeStoredKeepsNothing(t *testing.T) {
	s := newTestServer(t)
	dir := filepath.Join(s.dataDir, campaign.DirName)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.startCampaign(waitingCampaign("LOST"), TestStartRequest{}, requester{}); err == nil {
		t.Fatal("the campaign started without a record")
	}
	assertRunsFree(t, s)
	if _, err := s.campaigns.Get("LOST"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("Get = %v, want no trace of it", err)
	}
	if s.activeCampaign.Load() != nil {
		t.Error("a campaign is said to be in progress")
	}
}

// A fault in the campaign's own worker ends it as interrupted, never as running
// or passed, and lets go of the runs. The fault is a token store that is gone.
func TestAFaultEndsTheCampaign(t *testing.T) {
	s := newTestServer(t)
	s.apiTokens = nil
	by := requester{token: apitoken.Token{ID: "t"}}
	if _, err := s.startCampaign(waitingCampaign("FAULT"), TestStartRequest{}, by); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); s.activeCampaign.Load() != nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the campaign did not end")
		}
	}
	c, err := s.campaigns.Get("FAULT")
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != campaign.Interrupted || c.Verdict == modtypes.VerdictPass || c.Devices[0].State != campaign.NotRun {
		t.Errorf("after a fault: %s %s, device %s", c.Status, c.Verdict, c.Devices[0].State)
	}
	// The runs are free once the worker's cleanup is through.
	for deadline := time.Now().Add(5 * time.Second); s.runActive() && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	assertRunsFree(t, s)
}

// While an update waits no campaign starts, and asking does not touch the run
// lock the update needs.
func TestAWaitingUpdateComesBeforeTheNextCampaign(t *testing.T) {
	s, _, _ := updateServer(t)
	request := func(action update.Action) {
		t.Helper()
		if err := update.SaveRequest(
			s.dataDir,
			update.Request{Action: action, Trigger: update.TriggerRequest},
		); err != nil {
			t.Fatal(err)
		}
	}
	start := func(id string) error {
		_, err := s.startCampaign(waitingCampaign(id), TestStartRequest{}, requester{})
		s.endCampaign(t.Context(), id, errCampaignCancelled)
		return err
	}

	// The daily automatic request, and nothing newer to install.
	request(update.ActionInstall)
	if err := start("QUIET"); err != nil {
		t.Errorf("with nothing to install: %v, want it to start", err)
	}
	if err := update.SaveSettings(s.dataDir, update.Settings{Mode: update.ModeCheck}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.updates.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, action := range []update.Action{update.ActionInstall, update.ActionRollback} {
		request(action)
		err := start("LATE")
		if refusal, ok := errors.AsType[*apierr.Error](err); !ok || refusal != errUpdateWaits {
			t.Errorf("while %s waits: %v, want it refused", action, err)
		}
		if s.runActive() {
			t.Error("the refused start holds the run lock")
		}
	}
	if _, err := s.campaigns.Get("LATE"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("the refused campaign: %v, want no trace of it", err)
	}
}

func TestWhichAddressesAreAnotherHosts(t *testing.T) {
	t.Parallel()
	var own []netip.Prefix
	for _, p := range []string{"192.0.2.10/24", "198.51.100.5/30", "203.0.113.4/31", "203.0.113.9/32", "2001:db8::1/64"} {
		own = append(own, netip.MustParsePrefix(p))
	}
	for address, testable := range map[string]bool{
		"192.0.2.11":   true,
		"192.0.2.10":   false, // its own
		"192.0.2.255":  false, // broadcast
		"192.0.2.0":    false, // the network
		"198.51.100.6": true,
		"198.51.100.7": false, // broadcast of a /30
		"203.0.113.5":  true,  // the other end of a /31
		"203.0.113.9":  false,
		"10.1.2.255":   true, // another network's, whose size is not known here
	} {
		if why := notAnotherHost(netip.MustParseAddr(address), own); (why == "") != testable {
			t.Errorf("%s: %q, want testable %v", address, why, testable)
		}
	}
}

// A device can be saved with an address that this computer takes later. The
// start finds out.
func TestThisStemsOwnAddressIsRefusedAtTheStart(t *testing.T) {
	s := newTestServer(t)
	own := ownIPv4(t)
	target := device.Target{Name: "me", Address: own, Port: 3842}
	saved, err := s.devices.Add(target)
	if err != nil {
		t.Fatal(err)
	}
	_, probeErr := s.probeDevice(t.Context(), target, "", requester{})
	_, campaignErr := s.campaignDevices([]string{saved.ID})
	for what, got := range map[string]error{"a probe": probeErr, "a campaign": campaignErr} {
		if refusal, ok := errors.AsType[*apierr.Error](got); !ok || !strings.Contains(refusal.Message, "own address") {
			t.Errorf("%s of this Stem's own address: %v, want it refused", what, got)
		}
	}
}

func ownIPv4(t *testing.T) string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil && !network.IP.IsLoopback() {
			return network.IP.String()
		}
	}
	t.Skip("this host has no IPv4 address of its own")
	return ""
}

// The next device waits until the last test has let go of the link, and the
// campaign gives up on one that never does.
func TestTheNextDeviceWaitsForAQuietLink(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Server{runHolds: 2} // the campaign's, and a test's
		run := &campaignRun{s: s}
		time.AfterFunc(3*time.Second, func() {
			s.runHoldsMu.Lock()
			s.runHolds--
			s.runHoldsMu.Unlock()
		})
		begun := time.Now()
		if err := run.quiet(t.Context()); err != nil {
			t.Errorf("quiet = %v", err)
		}
		if waited := time.Since(begun); waited < 3*time.Second || waited > 4*time.Second {
			t.Errorf("waited %v, want until the test let go after 3 s", waited)
		}

		s.runHolds = 2
		if err := run.quiet(t.Context()); !errors.Is(err, errCampaignNotQuiet) {
			t.Errorf("a test that never stops: %v, want the campaign to end", err)
		}
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(errCampaignCancelled)
		if err := run.quiet(ctx); !errors.Is(err, errCampaignCancelled) {
			t.Errorf("cancelled meanwhile: %v", err)
		}
	})
}

// unkeepable is a result that says it passed and cannot be written down.
type unkeepable struct{}

func (unkeepable) Close() {}

func (unkeepable) Execute(testType string, _ *modtypes.TestConfig) (*modtypes.Result, error) {
	var data any = &dataplane.ProbeResult{FramesSent: 5, FramesReceived: 5}
	if testType != "udp_probe" {
		data = math.Inf(1)
	}
	return &modtypes.Result{TestType: testType, Verdict: modtypes.VerdictPass, Data: data}, nil
}

// A run that ended without a verdict of record is an error, not a pass.
func TestARunWithoutAVerdictIsNotAPass(t *testing.T) {
	s, request := campaignServer(t)
	s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) { return unkeepable{}, nil }, true
	})
	request.Peer = ""
	if _, err := s.startCampaign(waitingCampaign("BLANK"), request, requester{}); err != nil {
		t.Fatal(err)
	}
	var c campaign.Campaign
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var err error
		if c, err = s.campaigns.Get("BLANK"); err != nil {
			t.Fatal(err)
		}
		if c.Status != campaign.Running {
			break
		}
	}
	if c.Status != campaign.Completed || c.Verdict != modtypes.VerdictError ||
		c.Devices[0].State != campaign.Tested || c.Devices[0].Reason == "" {
		t.Errorf("campaign = %s %s, device = %+v; want an error with a reason", c.Status, c.Verdict, c.Devices[0])
	}
}
