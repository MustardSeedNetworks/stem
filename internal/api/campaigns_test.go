// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	campaignsPath = "/api/v1/campaigns"
	throughputRun = `[{"testType":"rfc2544_throughput"}]`
)

// lab stands in for the reflectors: what each address does is looked up when a
// test is sent to it.
type lab struct {
	mu sync.Mutex
	// silentProbes is how many probes an address leaves without an answer.
	silentProbes map[string]int
	// onlyOn is the one VLAN that an address answers on, as " on VLAN 100".
	onlyOn map[string]string
	// measured is the throughput of an address; the rest pass.
	measured map[string]*dp.ThroughputResultCLI
	// sent is every test, in order.
	sent []string
	// hold makes the throughput test of an address last until it is stopped.
	hold    string
	holding chan struct{}
	// hangs runs in the probe of an address, before it answers.
	hangs map[string]func()
	// during runs in the middle of each throughput test.
	during func()
}

func (l *lab) executor(module string) (api.TestExecutor, error) {
	d := &labDataplane{scriptedDataplane: &scriptedDataplane{}, lab: l, stop: make(chan struct{})}
	switch module {
	case benchmark.ModuleName:
		return benchmark.NewExecutorWithDataplane(d), nil
	case measure.ModuleName:
		return measure.NewExecutorWithDataplane(d), nil
	default:
		return nil, fmt.Errorf("the lab has no %s", module)
	}
}

func (l *lab) order() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.sent)
}

type labDataplane struct {
	*scriptedDataplane

	lab      *lab
	peer     string
	vlan     string
	stop     chan struct{}
	stopOnce sync.Once
}

func (d *labDataplane) Configure(cfg *dp.Config) error {
	d.peer = cfg.Peer
	if cfg.VLAN.ID != 0 {
		d.vlan = fmt.Sprintf(" on VLAN %d", cfg.VLAN.ID)
	}
	return nil
}

func (d *labDataplane) Cancel() { d.stopOnce.Do(func() { close(d.stop) }) }

func (d *labDataplane) RunProbeTest(*dp.ProbeConfig) (*dp.ProbeResult, error) {
	d.lab.mu.Lock()
	d.lab.sent = append(d.lab.sent, "probe "+d.peer+d.vlan)
	hang := d.lab.hangs[d.peer]
	d.lab.mu.Unlock()
	if hang != nil {
		hang()
	}
	d.lab.mu.Lock()
	defer d.lab.mu.Unlock()
	if d.lab.silentProbes[d.peer] > 0 {
		d.lab.silentProbes[d.peer]--
		return &dp.ProbeResult{FramesSent: 5}, nil
	}
	if vlan, tagged := d.lab.onlyOn[d.peer]; tagged && vlan != d.vlan {
		return &dp.ProbeResult{FramesSent: 5}, nil
	}
	return &dp.ProbeResult{FramesSent: 5, FramesReceived: 5}, nil
}

func (d *labDataplane) RunThroughputTest() (*dp.ThroughputResultCLI, error) {
	d.lab.mu.Lock()
	d.lab.sent = append(d.lab.sent, "test "+d.peer+d.vlan)
	measured, held, during := d.lab.measured[d.peer], d.lab.hold == d.peer, d.lab.during
	d.lab.mu.Unlock()
	if during != nil {
		during()
	}
	if held {
		close(d.lab.holding)
		<-d.stop
		return nil, errors.New("cancelled")
	}
	if measured == nil {
		measured = &dp.ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000}
	}
	return measured, nil
}

// campaignBench is a server with three saved devices, 192.0.2.1 to .3.
type campaignBench struct {
	s     *api.Server
	token string
	iface string
	lab   *lab
	ids   []string
}

func newCampaignBench(t *testing.T) *campaignBench {
	t.Helper()
	b := &campaignBench{lab: &lab{
		silentProbes: map[string]int{}, measured: map[string]*dp.ThroughputResultCLI{}, holding: make(chan struct{}),
	}}
	b.s, b.token, b.iface = startModuleServer(t, b.lab.executor)
	for i, name := range []string{"Oslo", "Bergen", "Tromsø"} {
		saved := decoded[device.Device](t, deviceCall(t, b.s, b.token, http.MethodPost, devicesPath,
			fmt.Sprintf(`{"name":%q,"address":"192.0.2.%d","port":3842}`, name, i+1)), http.StatusCreated)
		b.ids = append(b.ids, saved.ID)
	}
	return b
}

func (b *campaignBench) body(t *testing.T, ids []string, tests string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"deviceIds": ids, "interface": b.iface, "tests": json.RawMessage(tests),
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func (b *campaignBench) start(t *testing.T) campaign.Campaign {
	t.Helper()
	return decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, b.ids, throughputRun)), http.StatusCreated)
}

func (b *campaignBench) get(t *testing.T, id string) campaign.Campaign {
	t.Helper()
	return decoded[campaign.Campaign](
		t, deviceCall(t, b.s, b.token, http.MethodGet, campaignsPath+"/"+id, ""), http.StatusOK)
}

func (b *campaignBench) ended(t *testing.T, id string) campaign.Campaign {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if c := b.get(t, id); c.Status != campaign.Running {
			return c
		}
	}
	t.Fatalf("the campaign did not end: %+v", b.get(t, id))
	return campaign.Campaign{}
}

func (b *campaignBench) hold(address string) {
	b.lab.mu.Lock()
	defer b.lab.mu.Unlock()
	b.lab.hold = address
}

// outcomes is each device's state, verdict and attempts.
func outcomes(c campaign.Campaign) string {
	var all []string
	for _, d := range c.Devices {
		all = append(all, fmt.Sprintf("%s %s %d", d.State, d.Verdict, d.Attempts))
	}
	return strings.Join(all, ", ")
}

// assertProbes checks that each device's record has the probes that were sent to it.
func (b *campaignBench) assertProbes(t *testing.T, c campaign.Campaign) {
	t.Helper()
	for _, d := range c.Devices {
		sent := 0
		for _, what := range b.lab.order() {
			if what == "probe "+d.Address {
				sent++
			}
		}
		if d.Probes != sent {
			t.Errorf("%s has %d probes on record, and %d were sent", d.Name, d.Probes, sent)
		}
	}
}

func assertCampaign(
	t *testing.T,
	c campaign.Campaign,
	status campaign.Status,
	verdict modtypes.Verdict,
	devices string,
) {
	t.Helper()
	if c.Status != status || c.Verdict != verdict || outcomes(c) != devices {
		t.Errorf("campaign = %s %s [%s], want %s %s [%s]", c.Status, c.Verdict, outcomes(c), status, verdict, devices)
	}
}

func TestACampaignOfDevicesThatAllPass(t *testing.T) {
	b := newCampaignBench(t)
	started := b.start(t)
	if started.Status != campaign.Running || started.DeviceCount != 3 || started.Verdict != "" {
		t.Errorf("started = %+v, want it running", started.Summary)
	}
	c := b.ended(t, started.ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictPass, "tested pass 1, tested pass 1, tested pass 1")
	if want := []string{
		"probe 192.0.2.1", "test 192.0.2.1", "probe 192.0.2.2", "test 192.0.2.2", "probe 192.0.2.3", "test 192.0.2.3",
	}; !slices.Equal(b.lab.order(), want) {
		t.Errorf("sent %v, want %v", b.lab.order(), want)
	}
	if c.StartedBy != testingTestUsername || c.Interface != b.iface || c.EndedAt.Before(c.StartedAt) {
		t.Errorf("campaign = %+v", c.Summary)
	}

	// The history has the tests and not the probes, and each device names its own.
	runs := storedRuns(t, b.s, b.token, "").Runs
	if len(runs) != 3 {
		t.Fatalf("%d stored runs, want 3", len(runs))
	}
	for i, d := range c.Devices {
		run := runs[len(runs)-1-i]
		if d.RunID != run.ID || run.Peer != d.Address || run.Verdict != "pass" {
			t.Errorf("device %+v names run %+v", d, run.Run)
		}
		if d.Identity != campaign.AddressOnly || d.Reason != "" || d.EndedAt.Before(d.StartedAt) {
			t.Errorf("device = %+v, want it labelled address only", d)
		}
	}
	list := decoded[api.CampaignList](
		t, deviceCall(t, b.s, b.token, http.MethodGet, campaignsPath, ""), http.StatusOK)
	if len(list.Campaigns) != 1 || list.Campaigns[0] != c.Summary || list.Limit != campaign.Limit {
		t.Errorf("list = %+v, want %+v", list, c.Summary)
	}
}

// One device is off: the others are measured, it is asked once more at the end,
// and the whole is not a pass.
func TestADeviceThatDoesNotAnswerIsAskedOnceMoreAtTheEnd(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.silentProbes["192.0.2.2"] = 100
	c := b.ended(t, b.start(t).ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictError, "tested pass 1, no_answer error 2, tested pass 1")
	if want := []string{
		"probe 192.0.2.1", "test 192.0.2.1", "probe 192.0.2.2", "probe 192.0.2.3", "test 192.0.2.3", "probe 192.0.2.2",
	}; !slices.Equal(b.lab.order(), want) {
		t.Errorf("sent %v, want %v", b.lab.order(), want)
	}
	b.assertProbes(t, c)
	if d := c.Devices[1]; d.RunID != "" || !strings.Contains(d.Reason, "returned no frames") {
		t.Errorf("the silent device = %+v, want why and no run", d)
	}
}

func TestADeviceThatAnswersTheSecondTimeIsTested(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.silentProbes["192.0.2.1"] = 1
	c := b.ended(t, b.start(t).ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictPass, "tested pass 2, tested pass 1, tested pass 1")
	if c.Devices[0].Reason != "" {
		t.Errorf("the device that passed keeps the reason of its first probe: %q", c.Devices[0].Reason)
	}
}

func TestADeviceThatFailsDoesNotStopTheOthers(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.measured["192.0.2.1"] = &dp.ThroughputResultCLI{Iterations: 10}
	c := b.ended(t, b.start(t).ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictFail, "tested fail 1, tested pass 1, tested pass 1")
	if !strings.HasPrefix(c.Devices[0].Reason, "rfc2544_throughput: ") {
		t.Errorf("reason = %q, want the test that failed and why", c.Devices[0].Reason)
	}
}

// A device can be on a VLAN only, so it is asked where its tests go.
func TestACampaignOnAVLANProbesItsDevicesThere(t *testing.T) {
	b := newCampaignBench(t)
	tests := `[{"testType":"rfc2544_throughput","config":{"rfc2544":{"frameSizes":[128],"vlanId":100,"vlanSource":"192.0.2.77"}}}]`
	c := decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, b.ids[:1], tests)), http.StatusCreated)
	b.ended(t, c.ID)
	want := []string{"probe 192.0.2.1 on VLAN 100", "test 192.0.2.1 on VLAN 100"}
	if order := b.lab.order(); !slices.Equal(order, want) {
		t.Errorf("sent %v, want %v", order, want)
	}
}

// A device that is silent on the VLAN is asked again at the end, as any other.
func TestACampaignAsksASilentDeviceOnAVLANTwice(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.silentProbes["192.0.2.1"] = campaign.Attempts
	tests := `[{"testType":"rfc2544_throughput","config":{"rfc2544":{"frameSizes":[128],"vlanId":100,"vlanSource":"192.0.2.77"}}}]`
	c := decoded[campaign.Campaign](t, deviceCall(
		t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, b.ids[:1], tests)), http.StatusCreated)
	assertCampaign(t, b.ended(t, c.ID), campaign.Completed, modtypes.VerdictError, "no_answer error 2")
}

// A test with no limits concludes nothing, and that is not a pass.
func TestAnInconclusiveDeviceIsNotAPass(t *testing.T) {
	b := newCampaignBench(t)
	started := decoded[campaign.Campaign](t, deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath,
		b.body(t, b.ids[:1], `[{"testType":"udp_probe"}]`)), http.StatusCreated)
	c := b.ended(t, started.ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictInconclusive, "tested inconclusive 1")
}

// Nothing else gets the daemon while a campaign runs: no test, no second
// campaign, no reflector and no update.
func TestARunningCampaignKeepsEverythingElseWaiting(t *testing.T) {
	b := newCampaignBench(t)
	b.hold("192.0.2.2")
	started := b.start(t)
	<-b.lab.holding
	for what, w := range map[string]*httptest.ResponseRecorder{
		"a test": deviceCall(t, b.s, b.token, http.MethodPost, "/api/v1/test/start",
			fmt.Sprintf(`{"interface":%q,"peer":"192.0.2.9","tests":%s}`, b.iface, throughputRun)),
		"a campaign": deviceCall(
			t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, b.ids, throughputRun)),
		"a probe": probeCall(t, b.s, b.token, b.ids[0], b.iface),
	} {
		if w.Code != http.StatusConflict {
			t.Errorf("%s during a campaign: status %d, want 409: %s", what, w.Code, w.Body)
		}
	}
	guard := update.NewRunGuard(os.Getenv("STEM_DATA_DIR"))
	if _, err := guard.Acquire(); !errors.Is(err, update.ErrRunLockHeld) {
		t.Errorf("an update during a campaign: %v, want it refused", err)
	}

	begun := time.Now()
	c := decoded[campaign.Campaign](
		t, deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath+"/"+started.ID+"/cancel", ""), http.StatusOK)
	if took := time.Since(begun); took > 3*time.Second {
		t.Errorf("the cancel took %v", took)
	}
	assertCampaign(t, c, campaign.Cancelled, modtypes.VerdictInconclusive,
		"tested pass 1, interrupted inconclusive 1, not_run inconclusive 0")
	// The cancel answers once the campaign has let go; the cancelled test's own
	// hold goes when its worker has returned.
	release, err := guard.Acquire()
	for deadline := time.Now().Add(5 * time.Second); err != nil && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		release, err = guard.Acquire()
	}
	if err != nil {
		t.Fatalf("an update after the cancel: %v, want it to go ahead", err)
	}
	release()
	again := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath+"/"+started.ID+"/cancel", "")
	if again.Code != http.StatusConflict {
		t.Errorf("a second cancel: status %d, want 409: %s", again.Code, again.Body)
	}
}

// Stop on a test page stops one test. In a campaign it means the campaign.
func TestStoppingTheTestEndsTheCampaign(t *testing.T) {
	b := newCampaignBench(t)
	b.hold("192.0.2.1")
	started := b.start(t)
	<-b.lab.holding
	if w := signedIn(t, b.s, b.token, http.MethodPost, "/api/v1/test/stop"); w.Code != http.StatusOK {
		t.Fatalf("stop: status %d: %s", w.Code, w.Body)
	}
	c := b.ended(t, started.ID)
	assertCampaign(t, c, campaign.Cancelled, modtypes.VerdictInconclusive,
		"interrupted inconclusive 1, not_run inconclusive 0, not_run inconclusive 0")
	if !strings.Contains(c.Reason, "stopped") {
		t.Errorf("reason = %q", c.Reason)
	}
}

func restart(t *testing.T, b *campaignBench) *campaignBench {
	t.Helper()
	s, err := api.NewServer(api.ListenAddr{Port: 8444}, api.InterfacesForTest(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	return &campaignBench{s: s, token: getTestingAuthToken(t, s), iface: b.iface, lab: b.lab, ids: b.ids}
}

func TestStoppingStemInterruptsTheCampaign(t *testing.T) {
	b := newCampaignBench(t)
	b.hold("192.0.2.2")
	started := b.start(t)
	<-b.lab.holding
	if err := b.s.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if sent := b.lab.order(); slices.Contains(sent, "probe 192.0.2.3") {
		t.Errorf("the next device was tested during the shutdown: %v", sent)
	}
	after := restart(t, b)
	c := after.get(t, started.ID)
	assertCampaign(t, c, campaign.Interrupted, modtypes.VerdictInconclusive,
		"tested pass 1, interrupted inconclusive 1, not_run inconclusive 0")

	// The campaign says what it came to without the run it names.
	if w := signedIn(t, after.s, after.token, http.MethodDelete, "/api/v1/runs"); w.Code != http.StatusNoContent {
		t.Fatalf("clear the history: status %d: %s", w.Code, w.Body)
	}
	if again := after.get(t, started.ID); outcomes(again) != outcomes(c) {
		t.Errorf("without its runs the campaign = %s, want %s", outcomes(again), outcomes(c))
	}
}

// A licence that lapses on the way is found at the next device, not ignored.
func TestALicenceIsCheckedAtEveryDevice(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.during = func() { b.s.UseLicenseForTest(unlicensed(t)) }
	c := b.ended(t, b.start(t).ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictError, "tested pass 1, failed error 1, failed error 1")
	if !strings.Contains(c.Devices[1].Reason, "Pro license") {
		t.Errorf("reason = %q, want the refusal", c.Devices[1].Reason)
	}
}

// A campaign lasts no longer than the API token that started it.
func TestRevokingItsTokenEndsTheCampaign(t *testing.T) {
	b := newCampaignBench(t)
	secret, token := newToken(t, b.s, apitoken.Run)
	revoke := sync.OnceFunc(func() {
		if _, err := b.s.APITokensForTest().Revoke(token.ID); err != nil {
			t.Error(err)
		}
	})
	b.lab.during = revoke
	started := decoded[campaign.Campaign](t, withToken(
		t, b.s, secret, http.MethodPost, campaignsPath, b.body(t, b.ids, throughputRun)), http.StatusCreated)
	c := b.ended(t, started.ID)
	// The test in progress is stopped, unless it ends before the token is looked at again.
	first := "tested pass 1"
	if c.Devices[0].State == campaign.Stopped {
		first = "interrupted inconclusive 1"
	}
	assertCampaign(t, c, campaign.Cancelled, modtypes.VerdictInconclusive,
		first+", not_run inconclusive 0, not_run inconclusive 0")
	if order := b.lab.order(); slices.Contains(order, "probe 192.0.2.2") {
		t.Errorf("SECURITY: sent %v after the token was revoked", order)
	}
	if c.Why == nil || !c.Why.Is(i18n.CampaignRevoked) || c.Reason != c.Why.String() || c.APITokenID != token.ID {
		t.Errorf("campaign = %+v, want its token named and why it ended", c.Summary)
	}
}

// A link that got slower between two devices would have the rest tested at less than
// the first, and with an unknown speed there is nothing to test them at.
func TestACampaignEndsWhenThisComputersLinkGetsSlower(t *testing.T) {
	for name, tt := range map[string]struct {
		mbps   uint64
		reason string
	}{
		"slower":   {100, "fell from 1000 to 100 Mbps"},
		"no speed": {0, "does not say how fast its link is"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCampaignBench(t)
			var mbps atomic.Uint64
			mbps.Store(1000)
			b.s.UseLinkForTest(func(string) linkspeed.Link { return linkspeed.Link{Mbps: float64(mbps.Load())} })
			b.lab.hangs = map[string]func(){"192.0.2.2": func() { mbps.Store(tt.mbps) }}
			got := b.ended(t, b.start(t).ID)
			if got.Status != campaign.Interrupted || got.Verdict == modtypes.VerdictPass ||
				!strings.Contains(got.Reason, tt.reason) {
				t.Errorf("campaign = %s %s %q", got.Status, got.Verdict, got.Reason)
			}
			if first, last := got.Devices[0], got.Devices[2]; first.State != campaign.Tested ||
				last.State != campaign.NotRun || last.Reason != got.Reason {
				t.Errorf("first = %+v, last = %+v", first, last)
			}
			if slices.Contains(b.lab.order(), "probe 192.0.2.3") {
				t.Errorf("sent %v, want nothing after the link got slower", b.lab.order())
			}
		})
	}
}

func TestACampaignThatCannotRunIsRefusedBeforeTheFirstDevice(t *testing.T) {
	b := newCampaignBench(t)
	secret, _ := newToken(t, b.s, apitoken.Read)
	tests := map[string]struct {
		ids    []string
		tests  string
		status int
		field  string
	}{
		"no device":      {nil, throughputRun, http.StatusBadRequest, "deviceIds"},
		"unknown device": {[]string{"none"}, throughputRun, http.StatusNotFound, "deviceIds"},
		"the same twice": {[]string{b.ids[0], b.ids[0]}, throughputRun, http.StatusBadRequest, "deviceIds"},
		"no test":        {b.ids, `[]`, http.StatusBadRequest, "tests"},
		"unknown test":   {b.ids, `[{"testType":"x"}]`, http.StatusBadRequest, "tests"},
		"the reflector":  {b.ids, `[{"testType":"reflect"}]`, http.StatusBadRequest, "tests"},
		"frame too small": {
			b.ids,
			`[{"testType":"udp_probe","config":{"probe":{"frameSize":10}}}]`,
			http.StatusBadRequest,
			"frameSize",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, tt.ids, tt.tests))
			var refusal struct{ Message, Field string }
			if err := json.Unmarshal(w.Body.Bytes(), &refusal); err != nil {
				t.Fatal(err)
			}
			if w.Code != tt.status || refusal.Field != tt.field {
				t.Errorf("status %d %+v, want %d on %q", w.Code, refusal, tt.status, tt.field)
			}
		})
	}
	valid := b.body(t, b.ids, throughputRun)
	if w := withToken(t, b.s, secret, http.MethodPost, campaignsPath, valid); w.Code != http.StatusForbidden {
		t.Errorf("SECURITY: a read token starts a campaign: status %d", w.Code)
	}
	b.s.UseLicenseForTest(unlicensed(t))
	if w := deviceCall(
		t,
		b.s,
		b.token,
		http.MethodPost,
		campaignsPath,
		valid,
	); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("without Pro: status %d, want 422: %s", w.Code, w.Body)
	}
	list := decoded[api.CampaignList](
		t, deviceCall(t, b.s, b.token, http.MethodGet, campaignsPath, ""), http.StatusOK)
	if len(b.lab.order()) != 0 || len(list.Campaigns) != 0 {
		t.Errorf("sent %v and stored %+v, want nothing", b.lab.order(), list.Campaigns)
	}
}

// Deleting a campaign needs it to have ended, leaves its runs, and is not for
// API tokens.
func TestDeletingACampaign(t *testing.T) {
	b := newCampaignBench(t)
	b.hold("192.0.2.2")
	started := b.start(t)
	<-b.lab.holding
	path := campaignsPath + "/" + started.ID
	if w := deviceCall(t, b.s, b.token, http.MethodDelete, path, ""); w.Code != http.StatusConflict {
		t.Errorf("while it runs: status %d, want 409: %s", w.Code, w.Body)
	}
	if w := deviceCall(t, b.s, b.token, http.MethodPost, path+"/cancel", ""); w.Code != http.StatusOK {
		t.Fatalf("cancel: status %d: %s", w.Code, w.Body)
	}
	secret, _ := newToken(t, b.s, apitoken.Run)
	if w := withToken(t, b.s, secret, http.MethodDelete, path, ""); w.Code != http.StatusForbidden {
		t.Errorf("SECURITY: a run token deletes a campaign: status %d", w.Code)
	}
	b.s.UseLicenseForTest(unlicensed(t))
	runs := len(storedRuns(t, b.s, b.token, "").Runs)
	if w := deviceCall(t, b.s, b.token, http.MethodDelete, path, ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete: status %d: %s", w.Code, w.Body)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if w := deviceCall(t, b.s, b.token, method, path, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s after the delete: status %d, want 404", method, w.Code)
		}
	}
	if left := len(storedRuns(t, b.s, b.token, "").Runs); left != runs || runs == 0 {
		t.Errorf("%d stored runs after the delete, %d before", left, runs)
	}
}

// One signed PDF covers every device, also one whose stored run is gone.
func TestTheReportOfACampaign(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.silentProbes["192.0.2.2"] = 100
	b.hold("192.0.2.3")
	started := b.start(t)
	<-b.lab.holding
	path := campaignsPath + "/" + started.ID + "/report"
	const choices = `{"language":"es","paper":"a4","customer":"Example Clinic"}`
	if w := deviceCall(t, b.s, b.token, http.MethodPost, path, choices); w.Code != http.StatusConflict {
		t.Errorf("while it runs: status %d, want 409: %s", w.Code, w.Body)
	}
	if w := deviceCall(
		t,
		b.s,
		b.token,
		http.MethodPost,
		campaignsPath+"/"+started.ID+"/cancel",
		"",
	); w.Code != http.StatusOK {
		t.Fatalf("cancel: status %d: %s", w.Code, w.Body)
	}
	c := b.get(t, started.ID)
	secret, _ := newToken(t, b.s, apitoken.Read)
	for what, w := range map[string]*httptest.ResponseRecorder{
		"signed in":         deviceCall(t, b.s, b.token, http.MethodPost, path, choices),
		"with a read token": withToken(t, b.s, secret, http.MethodPost, path, choices),
	} {
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/pdf" {
			t.Fatalf("%s: status %d %s: %s", what, w.Code, w.Header().Get("Content-Type"), w.Body)
		}
		if _, err := report.Verify(w.Body.Bytes()); err != nil {
			t.Errorf("%s: the signature: %v", what, err)
		}
	}
	if w := signedIn(
		t,
		b.s,
		b.token,
		http.MethodDelete,
		"/api/v1/runs/"+c.Devices[0].RunID,
	); w.Code != http.StatusNoContent {
		t.Fatalf("delete a run: status %d", w.Code)
	}
	if w := deviceCall(t, b.s, b.token, http.MethodPost, path, choices); w.Code != http.StatusOK {
		t.Errorf("with a run deleted: status %d: %s", w.Code, w.Body)
	}
	if w := deviceCall(
		t,
		b.s,
		b.token,
		http.MethodPost,
		campaignsPath+"/none/report",
		choices,
	); w.Code != http.StatusNotFound {
		t.Errorf("an unknown campaign: status %d, want 404", w.Code)
	}
	b.s.UseLicenseForTest(unlicensed(t))
	if w := deviceCall(t, b.s, b.token, http.MethodPost, path, choices); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("without Pro: status %d, want 422: %s", w.Code, w.Body)
	}
}

// The licence gate is the route's own: it refuses before the request is read,
// not because the tests in it need Pro too.
func TestStartingACampaignNeedsProItself(t *testing.T) {
	b := newCampaignBench(t)
	b.s.UseLicenseForTest(unlicensed(t))
	for what, w := range map[string]*httptest.ResponseRecorder{
		"a campaign": deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, `{}`),
		"a probe":    deviceCall(t, b.s, b.token, http.MethodPost, devicesPath+"/none/probe", `{}`),
	} {
		if w.Code != http.StatusUnprocessableEntity ||
			!strings.Contains(w.Body.String(), "Testing several devices needs") {
			t.Errorf("%s without Pro: status %d, want the route's refusal: %s", what, w.Code, w.Body)
		}
	}
}

// A probe that hangs is given up. The device after it is not touched until the
// hung one has really stopped, because it could still be sending.
func TestAProbeThatHangs(t *testing.T) {
	b := newCampaignBench(t)
	b.s.SetProbeTimeoutForTest(100 * time.Millisecond)
	hung, letGo := make(chan struct{}), make(chan struct{})
	b.lab.mu.Lock()
	b.lab.hangs = map[string]func(){"192.0.2.1": func() { close(hung); <-letGo }}
	b.lab.mu.Unlock()
	started := b.start(t)
	<-hung
	for deadline := time.Now().Add(5 * time.Second); b.get(t, started.ID).Devices[0].State != campaign.Failed; {
		if time.Now().After(deadline) {
			t.Fatalf("the hung probe was not given up: %+v", b.get(t, started.ID).Devices[0])
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if sent := b.lab.order(); len(sent) != 1 {
		t.Errorf("sent %v while the first probe could still be sending", sent)
	}
	close(letGo)
	c := b.ended(t, started.ID)
	assertCampaign(t, c, campaign.Completed, modtypes.VerdictError, "failed error 1, tested pass 1, tested pass 1")
	if !strings.Contains(c.Devices[0].Reason, "did not end in time") {
		t.Errorf("reason = %q", c.Devices[0].Reason)
	}
}

// The refusal names the devices to pair.
func TestATestThatNeedsPairingNeedsEveryDevicePaired(t *testing.T) {
	b := newCampaignBench(t)
	b.s.PairSavedDeviceForTest(t, b.ids[1], refsession.State{}, nil)
	refused := 0
	later := `,"startAt":"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"}`
	for _, module := range services.GetAllModules() {
		for _, testType := range module.TestTypes() {
			if !certify.NeedsPairing(testType) {
				continue
			}
			refused++
			now := b.body(t, b.ids, `[{"testType":"`+testType+`"}]`)
			for _, body := range []string{now, strings.TrimSuffix(now, "}") + later} {
				w := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, body)
				if w.Code != http.StatusBadRequest ||
					!strings.Contains(w.Body.String(), "these devices are not paired: Oslo, Tromsø.") {
					t.Errorf("%s: status %d, want 400 that says why: %s", body, w.Code, w.Body)
				}
			}
		}
	}
	if refused != 3 {
		t.Errorf("%d tests need pairing, want the broadcast, the TCP and the two-way test", refused)
	}
	if list := decoded[api.CampaignList](
		t, deviceCall(t, b.s, b.token, http.MethodGet, campaignsPath, ""), http.StatusOK); len(list.Campaigns) != 0 {
		t.Errorf("a refused campaign was kept: %+v", list.Campaigns)
	}
}

func TestAPlanTooLargeToKeepIsRefused(t *testing.T) {
	b := newCampaignBench(t)
	// As many tests as a run takes, with lists of frame sizes that just fit in a
	// request. The plan is kept with every setting, which takes it over the limit.
	const steps, stepBytes = 50, campaign.MaxPlanBytes/50 - 20
	step := `{"testType":"rfc2544_throughput","config":{"rfc2544":{"duration":1,"frameSizes":[512%s]}}}`
	step = fmt.Sprintf(step, strings.Repeat(",512", (stepBytes-len(step))/len(",512")))
	tests := "[" + strings.Repeat(step+",", steps-1) + step + "]"
	w := deviceCall(t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, b.ids[:1], tests))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too large") {
		t.Errorf("status %d, want 400: %.200s", w.Code, w.Body)
	}
	if len(b.lab.order()) != 0 {
		t.Error("a test was sent")
	}
}
