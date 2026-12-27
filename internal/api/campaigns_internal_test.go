// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// waitingCampaign is a campaign of one device, ready to start.
func waitingCampaign(id string) campaign.Campaign {
	return campaign.Campaign{
		ID:      id,
		Status:  campaign.Running,
		StartAt: time.Now(),
		Tests:   campaign.Plan{RawMessage: json.RawMessage(`[]`)},
		Devices: []campaign.DeviceResult{
			{DeviceID: "OSLO", Name: "Oslo", Address: "192.0.2.10", Port: 3842, State: campaign.Waiting},
		},
	}
}

// savedCampaign is waitingCampaign for a device that s has saved: no other gets its turn.
func savedCampaign(t *testing.T, s *Server, id string) campaign.Campaign {
	t.Helper()
	c := waitingCampaign(id)
	d := &c.Devices[0]
	saved, err := s.devices.Add(device.Target{Name: d.Name, Address: d.Address, Port: d.Port})
	if err != nil {
		t.Fatal(err)
	}
	d.DeviceID = saved.ID
	return c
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
	if _, err := s.launchCampaign(&campaignRun{s: s, c: waitingCampaign("LOST")}); err == nil {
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

// planCampaigns schedules a campaign for each ID, an hour from now.
func planCampaigns(t *testing.T, s *Server, ids ...string) {
	t.Helper()
	for _, id := range ids {
		c := waitingCampaign(id)
		c.StartAt = time.Now().Add(time.Hour)
		if _, err := s.scheduleCampaign(c); err != nil {
			t.Fatal(err)
		}
	}
}

// assertPlanned looks at the campaign PLANNED.
func assertPlanned(t *testing.T, s *Server, want campaign.Status, state campaign.State) {
	t.Helper()
	c, err := s.campaigns.Get("PLANNED")
	if err != nil || c.Status != want || c.Devices[0].State != state {
		t.Errorf("campaign = %s %q %+v, %v; want %s, its device %s", c.Status, c.Reason, c.Devices, err, want, state)
	}
}

// withoutCampaignDir runs f while nothing can be stored or removed.
func withoutCampaignDir(t *testing.T, s *Server, f func()) {
	t.Helper()
	dir := filepath.Join(s.dataDir, campaign.DirName)
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f()
	if err := cmp.Or(os.Remove(dir), os.Rename(dir+".away", dir)); err != nil {
		t.Fatal(err)
	}
}

// A cancellation that is not on disk would be forgotten at a restart, and the
// tests would run. It is refused, and the campaign is as it was.
func TestACancellationThatCannotBeStoredIsRefused(t *testing.T) {
	s := newTestServer(t)
	planCampaigns(t, s, "PLANNED")
	withoutCampaignDir(t, s, func() {
		if ended, err := s.cancelScheduled("PLANNED"); ended || err == nil {
			t.Fatalf("cancelled = %v, %v; want the storage error", ended, err)
		}
	})
	assertPlanned(t, s, campaign.Scheduled, campaign.Waiting)
	if ended, err := s.cancelScheduled("PLANNED"); !ended || err != nil {
		t.Fatalf("cancelled again = %v, %v", ended, err)
	}
	assertPlanned(t, s, campaign.Cancelled, campaign.NotRun)
}

// Two requests come for the last place. The second waits for the first and is
// refused.
func TestTwoRequestsCannotTakeTheLastPlace(t *testing.T) {
	s := newTestServer(t)
	for i := range campaign.MaxScheduled - 1 {
		planCampaigns(t, s, fmt.Sprint("P", i))
	}
	first, second := waitingCampaign("FIRST"), waitingCampaign("SECOND")
	first.Status, second.StartAt = campaign.Scheduled, time.Now().Add(time.Hour)
	answer := make(chan error, 1)
	s.campaignMu.Lock() // the first request is in progress
	go func() {
		_, err := s.scheduleCampaign(second)
		answer <- err
	}()
	time.Sleep(100 * time.Millisecond)
	err := s.campaigns.Put(first)
	s.campaignMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	refusal, ok := errors.AsType[*apierr.Error](<-answer)
	if !ok || refusal.Message != errTooManyScheduled().Message {
		t.Errorf("the second request: %v, want it refused", refusal)
	}
}

// Whoever had the account may have planned tests for months ahead. Recovering it
// ends them; an ordinary password change does so only when asked to.
func TestANewPasswordEndsWhatWasPlanned(t *testing.T) {
	adminStateEnv(t)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	planCampaigns(t, s, "PLANNED")
	token := openRecoveryWindow(t, s)
	recovered := func() int {
		return serveOn(
			s,
			http.MethodPost,
			"/api/v1/recovery/complete",
			recoveryBody(t, token, adminStateRecovered),
		).Code
	}
	withoutCampaignDir(t, s, func() {
		if code := recovered(); code == http.StatusOK {
			t.Error("SECURITY: the password was reset beside a campaign that could not be cancelled")
		}
	})
	assertPlanned(t, s, campaign.Scheduled, campaign.Waiting)
	if code := recovered(); code != http.StatusOK {
		t.Fatalf("recovery: status %d", code)
	}
	assertPlanned(t, s, campaign.Cancelled, campaign.NotRun)
}

// A fault in the campaign's own worker ends it as interrupted, never as running
// or passed, and lets go of the runs. The fault is a token store that is gone.
func TestAFaultEndsTheCampaign(t *testing.T) {
	s := newTestServer(t)
	s.apiTokens = nil
	by := requester{token: apitoken.Token{ID: "t"}, campaign: "FAULT"}
	if _, err := s.launchCampaign(
		&campaignRun{s: s, c: savedCampaign(t, s, "FAULT"), by: by, steps: oneStep()},
	); err != nil {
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
		if why := notAnotherHost(netip.MustParseAddr(address), own); (why == nil) != testable {
			t.Errorf("%s: %v, want testable %v", address, why, testable)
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
	_, probeErr := s.probeDevice(t.Context(), runDevice{id: saved.ID}, target, "", MarkSettings{}, requester{})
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
	if _, err := s.launchCampaign(&campaignRun{
		s: s, c: savedCampaign(t, s, "BLANK"), request: request, by: requester{campaign: "BLANK"}, steps: oneStep(),
	}); err != nil {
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

// The result of a campaign keeps the code of a refusal, so that the page and the report can
// word it later.
func TestACampaignKeepsTheCodeOfARefusal(t *testing.T) {
	why := causeOf(refuse(apierr.InvalidInput, i18n.RefusedAddressOwn, apierr.Values{"address": "192.0.2.10"}))
	stored, err := json.Marshal(why)
	if err != nil {
		t.Fatal(err)
	}
	var read i18n.Cause
	if err = json.Unmarshal(stored, &read); err != nil || read.Failure == nil {
		t.Fatalf("read back %+v, %v", read, err)
	}
	text, err := read.Failure.Text(language.Spanish)
	if want := "192.0.2.10 es la dirección propia de este Stem."; err != nil || text.Message != want {
		t.Errorf("text = %q, %v, want %q", text.Message, err, want)
	}
	if why = causeOf(
		apierr.New(apierr.Conflict, "In English.", ""),
	); why.Failure != nil ||
		why.Reason != "In English." {
		t.Errorf("cause = %+v, want the words alone", why)
	}
}
