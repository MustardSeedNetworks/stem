// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// asking is a test whose settings name a rate, with the most a link of 1 Mbps
// carries of what the rate counts.
type asking struct {
	testType, field string
	perLinkMbps     float64
	config          func(rate float64) string
}

func ratedTests() []asking {
	frame := func(size float64) float64 { return size / (size + 20) }
	var tests []asking
	for _, testType := range []string{"y1564_config", "y1564_perf", "y1564", "mef_config", "mef_perf", "mef"} {
		for _, size := range []int{128, 1518} {
			tests = append(tests, asking{testType, "cir", frame(float64(size)), func(rate float64) string {
				return fmt.Sprintf(`{"y1564":{"cir":%.9f,"frameSizes":[%d]}}`, rate, size)
			}})
		}
	}
	// CIR and EIR together, and with the 25 % more that the policing check sends.
	tests = append(tests, asking{"y1564_config", "eir", frame(512) / 1.5, func(rate float64) string {
		return fmt.Sprintf(`{"y1564":{"cir":%.9f,"eir":%.9f,"frameSizes":[512]}}`, rate, rate/2)
	}}, asking{"y1564_config", "eir", frame(512) / 1.625, func(rate float64) string {
		return fmt.Sprintf(`{"y1564":{"cir":%.9f,"eir":%.9f,"policing":true,"frameSizes":[512]}}`, rate, rate/2)
	}}, asking{"rfc6349_throughput", "bottleneckMbps", 1, func(rate float64) string {
		return fmt.Sprintf(`{"rfc6349":{"bottleneckMbps":%.9f}}`, rate)
	}}, asking{"custom_stream", "ratePct", 0, nil})
	// Each direction is held to the link by itself: the other one is small.
	for field, config := range map[string]string{
		"upMbps":   `{"twoWay":{"upMbps":%.9f,"downMbps":1,"frameSize":512}}`,
		"downMbps": `{"twoWay":{"upMbps":1,"downMbps":%.9f,"frameSize":512}}`,
	} {
		tests = append(tests, asking{"two_way_throughput", field, frame(512), func(rate float64) string {
			return fmt.Sprintf(config, rate)
		}})
	}
	for _, testType := range []string{"pathcheck_rtt", "pathcheck_throughput"} {
		tests = append(tests, asking{testType, "targetRateMbps", 1460.0 / 1538, func(rate float64) string {
			return fmt.Sprintf(`{"pathCheck":{"targetRateMbps":%.9f,"maxRTTMs":100,"mss":1460}}`, rate)
		}})
	}
	return tests
}

func linkTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	s := newTestServer(t)
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	return s, ifaces[0].Name
}

// refusal is the field that a run of one test is refused for, or "" when it may start.
func refusal(t *testing.T, s *Server, iface, testType, config string) (string, string) {
	t.Helper()
	var req TestStartRequest
	body := fmt.Sprintf(`{"interface":%q,"tests":[{"testType":%q,"config":%s}]}`, iface, testType, config)
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	plan, err := planRun(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.checkRun(req, plan.Steps); err == nil {
		return "", ""
	}
	refused, ok := errors.AsType[*apierr.Error](err)
	if !ok || !isLinkSpeedRefusal(err) {
		t.Fatalf("%s %s: %v", testType, config, err)
	}
	return refused.Field, refused.Message + " " + refused.Hint
}

// No test starts at more than its link carries, whatever sets the rate, and a rate of
// exactly that much does.
func TestNoTestStartsAboveItsLink(t *testing.T) {
	s, iface := linkTestServer(t)
	for _, link := range []float64{1000, 2500, 10000, 25000} {
		s.UseLineRateForTest(uint64(link * 1e6))
		for _, tc := range ratedTests() {
			for _, load := range []struct {
				share float64
				field string
			}{{0.9999, ""}, {1, ""}, {1.0001, tc.field}} {
				config := fmt.Sprintf(`{"trafficGen":{"frameSize":512,"ratePct":%g,"duration":1}}`, 100*load.share)
				if tc.config != nil {
					rate := link * tc.perLinkMbps * load.share
					config = tc.config(math.Floor(rate*1e9) / 1e9)
				}
				if field, message := refusal(t, s, iface, tc.testType, config); field != load.field {
					t.Errorf("%s %s on %g Mbps: refused for %q (%s), want %q",
						tc.testType, config, link, field, message, load.field)
				}
			}
		}
	}
}

// A default that a slow link does not carry is lowered: nobody asked for it.
func TestADefaultIsNeverTooMuchForTheLink(t *testing.T) {
	s, iface := linkTestServer(t)
	s.UseLineRateForTest(10_000_000)
	for _, module := range services.GetAllModules() {
		for _, testType := range module.TestTypes() {
			if module.Name() == "reflector" || testType == "rfc2889_broadcast" || testType == "rfc6349_throughput" {
				continue
			}
			if got, message := refusal(t, s, iface, testType, "{}"); got != "" {
				t.Errorf("%s on 10 Mbps with no settings: refused for %q (%s)", testType, got, message)
			}
		}
	}
	// 1518 bytes and the gap every millisecond are 12.3 Mbps, and somebody chose that.
	for interval, field := range map[int]string{1: "intervalMs", 2: ""} {
		config := fmt.Sprintf(`{"probe":{"frameSize":1518,"count":10,"intervalMs":%d}}`, interval)
		if got, message := refusal(t, s, iface, "udp_probe", config); got != field {
			t.Errorf("a frame every %d ms: refused for %q (%s), want %q", interval, got, message, field)
		}
	}
}

// Without a speed there is nothing to hold a rate to, so no test of any type starts.
func TestNoTestStartsOnAnUnknownLink(t *testing.T) {
	s, iface := linkTestServer(t)
	s.UseLineRateForTest(0)
	tried := 0
	for _, module := range services.GetAllModules() {
		if module.Name() == "reflector" {
			continue
		}
		for _, testType := range module.TestTypes() {
			tried++
			if field, message := refusal(t, s, iface, testType, "{}"); field != "linkSpeed" {
				t.Errorf("%s: refused for %q (%s), want the link's speed asked for", testType, field, message)
			}
		}
	}
	if tried < 10 {
		t.Errorf("only %d test types were tried", tried)
	}

	// Entering it is enough, and it is shown as entered.
	if w := enterSpeed(t, s, iface, 1000); w.Code != http.StatusOK {
		t.Fatalf("enter: %d %s", w.Code, w.Body.String())
	}
	if field, message := refusal(t, s, iface, "rfc2544_throughput", "{}"); field != "" {
		t.Errorf("with a speed entered: refused for %q (%s)", field, message)
	}
	want := linkspeed.Speed{Mbps: 1000, Source: linkspeed.Entered}
	if got := shownSpeed(t, s, iface); got == nil || *got != want {
		t.Errorf("the interface shows %+v, want %+v", got, want)
	}

	// Once the driver knows the speed, that is the limit, above the entry or below it.
	for _, mbps := range []float64{10000, 100} {
		s.UseLineRateForTest(uint64(mbps * 1e6))
		want = linkspeed.Speed{Mbps: mbps, Source: linkspeed.Reported}
		if got := shownSpeed(t, s, iface); got == nil || *got != want {
			t.Errorf("with 1000 entered before, the interface shows %+v, want %+v", got, want)
		}
	}
	cir := `{"y1564":{"cir":200,"frameSizes":[1518]}}`
	if field, _ := refusal(t, s, iface, "y1564_config", cir); field != "cir" {
		t.Errorf("200 Mbps on a link reported at 100, with 1000 entered, is refused for %q", field)
	}
}

func enterSpeed(t *testing.T, s *Server, iface string, mbps float64) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/interfaces/speed",
		strings.NewReader(fmt.Sprintf(`{"name":%q,"mbps":%g}`, iface, mbps)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleInterfaceSpeed(w, req)
	return w
}

func shownSpeed(t *testing.T, s *Server, iface string) *linkspeed.Speed {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
	w := httptest.NewRecorder()
	s.handleInterfaces(w, req)
	var ifaces []netif.InterfaceInfo
	if err := json.Unmarshal(w.Body.Bytes(), &ifaces); err != nil {
		t.Fatalf("interfaces: %d %s", w.Code, w.Body.String())
	}
	for _, one := range ifaces {
		if one.Name == iface {
			return one.LinkSpeed
		}
	}
	t.Fatalf("%s is not listed", iface)
	return nil
}

// An unplugged port reports no speed either, and what helps there is the cable.
func TestAnUnknownSpeedSaysWhatHelps(t *testing.T) {
	for _, tc := range []struct {
		name          string
		link          bool
		message, hint string
	}{
		{"no cable", false, "has no link", "Connect its cable"},
		{"a driver that does not say", true, "does not say how fast", "stem interface speed eth1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := unknownSpeed("eth1", tc.link)
			refused, ok := errors.AsType[*apierr.Error](err)
			if !ok || !isLinkSpeedRefusal(err) {
				t.Fatalf("not a link speed refusal: %v", err)
			}
			if !strings.Contains(refused.Message, tc.message) || !strings.Contains(refused.Hint, tc.hint) {
				t.Errorf("message %q, hint %q", refused.Message, refused.Hint)
			}
		})
	}
}

// An entry lowers what the driver reports, for a path slower than the link. One above it
// is refused, and nothing is kept of it.
func TestAnEnteredSpeedCannotRaiseTheReportedOne(t *testing.T) {
	s, iface := linkTestServer(t)
	s.UseLineRateForTest(1_000_000_000)
	if w := enterSpeed(t, s, iface, 1001); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "carries 1000 Mbps, and an entry cannot raise that") {
		t.Errorf("above the reported speed: %d %s", w.Code, w.Body.String())
	}
	if got := shownSpeed(t, s, iface); got == nil || *got != (linkspeed.Speed{Mbps: 1000, Source: linkspeed.Reported}) {
		t.Errorf("after a refused entry the interface shows %+v", got)
	}
	card := func(string) linkspeed.Link { return linkspeed.Link{Mbps: 1000, Card: "02:00:00:00:00:01"} }
	s.readLink = card
	if w := enterSpeed(t, s, iface, 100); w.Code != http.StatusOK {
		t.Fatalf("below it: %d %s", w.Code, w.Body.String())
	}
	lowered := linkspeed.Speed{Mbps: 100, Source: linkspeed.Entered, PortMbps: 1000}
	if got := shownSpeed(t, s, iface); got == nil || *got != lowered {
		t.Errorf("the interface shows %+v, want %+v", got, lowered)
	}
	// Another interface, another card under this name and a driver that no longer says
	// have no part in it.
	if other, err := s.linkSpeed(iface + "x"); err == nil && other.Source == linkspeed.Entered {
		t.Errorf("another interface has %+v", other)
	}
	for name, link := range map[string]linkspeed.Link{
		"another card":            {Mbps: 1000, Card: "02:00:00:00:00:02"},
		"the driver says nothing": {},
	} {
		s.readLink = func(string) linkspeed.Link { return link }
		want := linkspeed.Of(link, linkspeed.Entry{})
		if got := shownSpeed(t, s, iface); (got == nil) != (link.Mbps == 0) || got != nil && *got != want {
			t.Errorf("%s: the interface shows %+v, want %+v", name, got, want)
		}
		if field, _ := refusal(t, s, iface, "rfc2544_throughput", "{}"); (field == "linkSpeed") != (link.Mbps == 0) {
			t.Errorf("%s: refused for %q", name, field)
		}
	}
	s.readLink = card
	cir := `{"y1564":{"cir":200,"frameSizes":[1518]}}`
	if field, _ := refusal(t, s, iface, "y1564_config", cir); field != "cir" {
		t.Errorf("a CIR above the entered speed is refused for %q", field)
	}
	// The link itself falls below what was entered: the driver is right.
	s.UseLineRateForTest(10_000_000)
	if got := shownSpeed(t, s, iface); got == nil || got.Mbps != 10 || got.Source != linkspeed.Reported {
		t.Errorf("a 10 Mbps link with 100 entered shows %+v", got)
	}
	if w := enterSpeed(t, s, iface, 0); w.Code != http.StatusOK {
		t.Errorf("clear: %d %s", w.Code, w.Body.String())
	}
}

// blockingExecutor is a test that goes on until it is cancelled, or for a minute.
type blockingExecutor struct {
	cancelled chan struct{}
	once      sync.Once
	started   func()
}

func (*blockingExecutor) Close()    {}
func (e *blockingExecutor) Cancel() { e.once.Do(func() { close(e.cancelled) }) }

func (e *blockingExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	e.started()
	select {
	case <-e.cancelled:
	case <-time.After(time.Minute):
	}
	return nil, errors.New("the test was cancelled")
}

// A link that gets slower in the middle of a test ends it there: what it still had to
// send would go out above the link. The run says why, not that somebody cancelled it.
func TestATestEndsWhenItsLinkGetsSlower(t *testing.T) {
	s := newTestServer(t)
	var mbps atomic.Int64
	mbps.Store(1000)
	s.readLink = func(string) linkspeed.Link { return linkspeed.Link{Mbps: float64(mbps.Load())} }
	executor := &blockingExecutor{cancelled: make(chan struct{}), started: func() { mbps.Store(100) }}
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return executor, nil }, true
	}
	runID, plan := beginOnALink(t, s, []TestStepRequest{{TestType: "y1564"}, {TestType: "udp_probe"}})
	s.startRunPlan(runID, "lo", plan.ID, func() {})
	waitForTestStatus(t, s, statusCompleted)

	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	const why = "The link speed fell from 1000 to 100 Mbps during the run."
	if s.testResult.Verdict != modtypes.VerdictInconclusive || s.testResult.Message != why {
		t.Errorf("the run is %s: %q", s.testResult.Verdict, s.testResult.Message)
	}
	if first := s.runPlan.Steps[0]; first.Status != stepInconclusive || first.Error != "" ||
		first.Result.Message != why {
		t.Errorf("the test is %+v", first)
	}
	if got := s.runPlan.Steps[1].Status; got != stepSkipped {
		t.Errorf("the next test is %s", got)
	}
}

// Whatever a frame size came to before the link slowed down, the test has no verdict: not
// in the step, not in its rows, and the report is told.
func TestAStoppedTestLosesItsVerdicts(t *testing.T) {
	for name, failAt := range map[string]uint32{"the first size failed": 64, "the first size passed": 0} {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t)
			var mbps atomic.Int64
			mbps.Store(1000)
			s.readLink = func(string) linkspeed.Link { return linkspeed.Link{Mbps: float64(mbps.Load())} }
			executor := &sizeRecorder{failAt: failAt, after: func() { mbps.Store(100) }}
			s.executorResolver = func(string) (executorFactory, bool) {
				return func(string) (testExecutor, error) { return executor, nil }, true
			}
			runID, plan := beginOnALink(t, s, []TestStepRequest{{
				TestType: "rfc2544_throughput",
				Config:   &TestConfig{RFC2544: &RFC2544TestConfig{Duration: 1, FrameSizes: []uint32{64, 512}}},
			}})
			s.startRunPlan(runID, "lo", plan.ID, func() {})
			waitForTestStatus(t, s, statusCompleted)

			s.statsMu.RLock()
			defer s.statsMu.RUnlock()
			result := s.runPlan.Steps[0].Result
			if result.Verdict != modtypes.VerdictInconclusive || result.Error != "" || !result.LinkFell {
				t.Errorf("the step is %+v", result)
			}
			rows, ok := result.Data.([]FrameSizeResult)
			if !ok || len(rows) != 1 || rows[0].Verdict != modtypes.VerdictInconclusive ||
				!strings.Contains(rows[0].Reason, "fell from 1000 to 100") {
				t.Errorf("its rows are %+v", result.Data)
			}
		})
	}
}

// The watch keeps the lowest speed it saw, and leaves a link that went away to the test,
// which notices the lost frames.
func TestTheWatchRemembersTheLowestSpeed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		during float64
		fell   bool
	}{{"stays", 1000, false}, {"drops and comes back", 100, true}, {"goes down", 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t)
			var looks, cancels atomic.Int64
			enough := make(chan struct{})
			s.readLink = func(string) linkspeed.Link {
				switch looks.Add(1) {
				case 2:
					return linkspeed.Link{Mbps: tc.during}
				case 4:
					close(enough)
				}
				return linkspeed.Link{Mbps: 1000}
			}
			watch := s.watchLink("lo", time.Millisecond, linkspeed.Speed{Mbps: 1000}, func() { cancels.Add(1) })
			<-enough
			err := watch.finding()
			if errors.Is(err, errLinkFell) != tc.fell || (cancels.Load() == 1) != tc.fell {
				t.Errorf("found %v and cancelled %d times", err, cancels.Load())
			}
		})
	}
}

// A port without a cable is as silent as a driver that cannot say, but no speed that
// anybody enters makes it one to test on.
func TestNoTestStartsOnALinkThatIsDown(t *testing.T) {
	s, iface := linkTestServer(t)
	link := linkspeed.Link{Down: true}
	s.readLink = func(string) linkspeed.Link { return link }
	if w := enterSpeed(t, s, iface, 10000); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "has no link") {
		t.Errorf("an entry with the cable out: %d %s", w.Code, w.Body.String())
	}
	if w := enterSpeed(t, s, iface, 0); w.Code != http.StatusOK {
		t.Errorf("clear an entry with the cable out: %d %s", w.Code, w.Body.String())
	}

	// One that was made while the driver was silent counts again when it is silent again,
	// and not when the cable is out.
	link = linkspeed.Link{}
	if w := enterSpeed(t, s, iface, 10000); w.Code != http.StatusOK {
		t.Fatalf("enter: %d %s", w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		link  linkspeed.Link
		field string
	}{{link, ""}, {linkspeed.Link{Mbps: 1000}, "cir"}, {linkspeed.Link{Down: true}, "linkSpeed"}, {link, ""}} {
		link = tc.link
		cir := `{"y1564":{"cir":9000,"frameSizes":[1518]}}`
		if field, message := refusal(t, s, iface, "y1564_config", cir); field != tc.field {
			t.Errorf("%+v: refused for %q (%s), want %q", tc.link, field, message, tc.field)
		}
		if tc.link.Down && s.stillAsFast(iface, linkspeed.Speed{Mbps: 10000}) == nil {
			t.Error("a run goes on without a link")
		}
	}
}

// A size that nobody chose counts with its VLAN tag too, and the test sends that size.
func TestALinkSpeedIsForTheSizeThatIsSent(t *testing.T) {
	plan := &runPlan{Link: linkspeed.Speed{Mbps: 1000, TagBytes: 4}}
	for testType, size := range map[string]uint32{
		"rfc2889_forwarding": 64, "tsn_latency": 128, "udp_probe": 128, "custom_stream": 1518,
	} {
		step := RunPlanStep{TestType: testType, Config: &TestConfig{
			RFC2889:    &RFC2889TestConfig{},
			TSN:        &TSNTestConfig{},
			Probe:      &ProbeTestConfig{},
			TrafficGen: &TrafficGenTestConfig{},
		}}
		cfg := plan.moduleConfig("lo", step, frameRun{})
		want := uint64(math.Round(1e9 * float64(size+20) / float64(size+24)))
		if cfg.FrameSize != size || cfg.LinkBps != want {
			t.Errorf("%s: %d bytes at %d bit/s, want %d at %d", testType, cfg.FrameSize, cfg.LinkBps, size, want)
		}
	}
}

// beginOnALink begins a run of tests on a link of 1000 Mbps.
func beginOnALink(t *testing.T, s *Server, tests []TestStepRequest) (uint64, *runPlan) {
	t.Helper()
	plan, err := newRunPlan("", TestStartRequest{Peer: "198.51.100.9", Tests: tests})
	if err != nil {
		t.Fatal(err)
	}
	plan.Link = linkspeed.Speed{Mbps: 1000, Source: linkspeed.Reported}
	runID, err := s.beginRunPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	return runID, plan
}

// runOnAChangingLink runs tests on a link of 1000 Mbps that carries then after some
// executions, and is the server afterwards with how many executions there were.
func runOnAChangingLink(t *testing.T, tests []TestStepRequest, after int, then float64) (*Server, int) {
	t.Helper()
	s := newTestServer(t)
	var mbps atomic.Int64
	mbps.Store(1000)
	s.readLink = func(string) linkspeed.Link { return linkspeed.Link{Mbps: float64(mbps.Load())} }
	executor := &sizeRecorder{}
	executor.after = func() {
		if len(executor.measured()) == after {
			mbps.Store(int64(then))
		}
	}
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return executor, nil }, true
	}
	runID, plan := beginOnALink(t, s, tests)
	s.startRunPlan(runID, "lo", plan.ID, func() {})
	waitForTestStatus(t, s, statusCompleted)
	return s, len(executor.measured())
}

// A run goes by its link's speed all the way: a link that gets slower between two
// executions ends it before anything more is sent, and gives nothing the blame.
func TestARunStopsWhenItsLinkGetsSlower(t *testing.T) {
	sizes := []uint32{64, 512, 1518}
	each := &TestConfig{RFC2544: &RFC2544TestConfig{Duration: 1, Trials: 1, FrameSizes: sizes}}
	for _, tc := range []struct {
		name     string
		tests    []TestStepRequest
		after    int     // how many executions run at the old speed
		mbps     float64 // what the link carries then
		executed int
		message  string
		statuses []string
	}{
		{
			"between two frame sizes",
			[]TestStepRequest{{TestType: "rfc2544_throughput", Config: each}},
			1, 100, 1,
			"The link speed fell from 1000 to 100 Mbps during the run.",
			[]string{stepInconclusive},
		},
		{
			"between two tests",
			[]TestStepRequest{{TestType: "udp_probe"}, {TestType: "udp_probe"}, {TestType: "udp_probe"}},
			1, 100, 1, "The link speed fell from 1000 to 100 Mbps during the run.",
			[]string{stepInconclusive, stepSkipped, stepSkipped},
		},
		{
			"to nothing",
			[]TestStepRequest{{TestType: "udp_probe"}, {TestType: "udp_probe"}},
			1, 0, 1, "Stem cannot test it",
			[]string{stepPassed, stepInconclusive},
		},
		{
			"faster",
			[]TestStepRequest{{TestType: "rfc2544_throughput", Config: each}},
			1, 10000, 3, "Run plan completed",
			[]string{stepPassed},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, executed := runOnAChangingLink(t, tc.tests, tc.after, tc.mbps)
			if executed != tc.executed {
				t.Errorf("%d executions, want %d", executed, tc.executed)
			}
			s.statsMu.RLock()
			defer s.statsMu.RUnlock()
			for i, want := range tc.statuses {
				if got := s.runPlan.Steps[i].Status; got != want {
					t.Errorf("test %d is %s, want %s", i+1, got, want)
				}
			}
			if !strings.Contains(s.testResult.Message, tc.message) {
				t.Errorf("the run says %q, want %q", s.testResult.Message, tc.message)
			}
			if stopped := tc.executed == tc.after; stopped != (s.testResult.Verdict == modtypes.VerdictInconclusive) {
				t.Errorf("the run is %s", s.testResult.Verdict)
			}
		})
	}
}

// A link can carry less than its driver reports. The limit goes by what it carries, and
// the refusal says why.
func TestTheLimitIsWhatTheLinkCarries(t *testing.T) {
	s, iface := linkTestServer(t)
	for _, tc := range []struct {
		name      string
		link      linkspeed.Link
		fits, not float64 // a CIR in 128-byte frames
		why       string
	}{
		{"half duplex", linkspeed.Link{Mbps: 500, Limit: linkspeed.HalfDuplex}, 432, 433, "half duplex"},
		{"bond", linkspeed.Link{Mbps: 1000, Limit: linkspeed.BondMember}, 864, 865, "slowest active member"},
		{"VLAN", linkspeed.Link{Mbps: 1000, TagBytes: 4}, 842, 843, "a VLAN tag adds 4"},
	} {
		s.readLink = func(string) linkspeed.Link { return tc.link }
		config := func(cir float64) string { return fmt.Sprintf(`{"y1564":{"cir":%g,"frameSizes":[128]}}`, cir) }
		if field, message := refusal(t, s, iface, "y1564_config", config(tc.fits)); field != "" {
			t.Errorf("%s: %g Mbps is refused: %s", tc.name, tc.fits, message)
		}
		if _, message := refusal(t, s, iface, "y1564_config", config(tc.not)); !strings.Contains(message, tc.why) {
			t.Errorf("%s: %g Mbps: %q does not say %q", tc.name, tc.not, message, tc.why)
		}
	}
}
