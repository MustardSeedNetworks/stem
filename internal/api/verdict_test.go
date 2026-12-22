// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
	"github.com/MustardSeedNetworks/stem/internal/services/trafficgen"
)

// scriptedDataplane answers every test type's runner with the one measurement
// it was given, through the module executors the daemon really uses.
type scriptedDataplane struct {
	measurement any
	err         error

	// started and cancelled make a runner wait to be stopped, when set.
	started, cancelled  chan struct{}
	startOnce, stopOnce sync.Once
}

var (
	_ benchmark.Dataplane          = (*scriptedDataplane)(nil)
	_ certify.Dataplane            = (*scriptedDataplane)(nil)
	_ measure.Y1731Dataplane       = (*scriptedDataplane)(nil)
	_ servicetest.ServiceDataplane = (*scriptedDataplane)(nil)
	_ trafficgen.StreamDataplane   = (*scriptedDataplane)(nil)
)

func scripted[T any](d *scriptedDataplane) (T, error) {
	d.awaitStop()
	value, _ := d.measurement.(T)
	return value, d.err
}

func (d *scriptedDataplane) awaitStop() {
	if d.started != nil {
		d.startOnce.Do(func() { close(d.started) })
		<-d.cancelled
	}
}

func (*scriptedDataplane) Configure(*dp.Config) error           { return nil }
func (*scriptedDataplane) SetFrameSize(uint32)                  {}
func (*scriptedDataplane) SetFrameMix([]modtypes.FrameMixEntry) {}
func (*scriptedDataplane) Close()                               {}
func (*scriptedDataplane) PacketPath() (packetpath.PacketPath, bool) {
	return packetpath.PacketPath{}, false
}

func (d *scriptedDataplane) Cancel() {
	if d.cancelled != nil {
		d.stopOnce.Do(func() { close(d.cancelled) })
	}
}

func (d *scriptedDataplane) RunThroughputTest() (*dp.ThroughputResultCLI, error) {
	return scripted[*dp.ThroughputResultCLI](d)
}

func (d *scriptedDataplane) RunLatencyTest([]float64) (dp.LatencyResults, error) {
	return scripted[dp.LatencyResults](d)
}

func (d *scriptedDataplane) RunFrameLossTest(_, _, _ float64) (dp.FrameLossResults, error) {
	return scripted[dp.FrameLossResults](d)
}

func (d *scriptedDataplane) RunBackToBackTest(uint64, uint32) (*dp.BackToBackResultCLI, error) {
	return scripted[*dp.BackToBackResultCLI](d)
}

func (d *scriptedDataplane) RunSystemRecoveryTest(float64, uint32) (*dp.RecoveryResultCLI, error) {
	return scripted[*dp.RecoveryResultCLI](d)
}

func (d *scriptedDataplane) RunResetTest() (*dp.ResetResultCLI, error) {
	return scripted[*dp.ResetResultCLI](d)
}

func (d *scriptedDataplane) RunY1564ConfigTest(*dp.Y1564Service) (*dp.Y1564ConfigResult, error) {
	if full, ok := d.measurement.(*dp.Y1564FullResult); ok {
		d.awaitStop()
		return full.Config, nil
	}
	return scripted[*dp.Y1564ConfigResult](d)
}

func (d *scriptedDataplane) RunY1564PerfTest(*dp.Y1564Service, uint32) (*dp.Y1564PerfResult, error) {
	if full, ok := d.measurement.(*dp.Y1564FullResult); ok {
		d.awaitStop()
		return full.Performance, nil
	}
	return scripted[*dp.Y1564PerfResult](d)
}

func (d *scriptedDataplane) RunMEFConfigTest(*dp.MEFConfig) (*dp.MEFConfigResult, error) {
	return scripted[*dp.MEFConfigResult](d)
}

func (d *scriptedDataplane) RunMEFPerfTest(*dp.MEFConfig) (*dp.MEFPerfResult, error) {
	return scripted[*dp.MEFPerfResult](d)
}

func (d *scriptedDataplane) RunMEFFullTest(*dp.MEFConfig) (*dp.MEFConfigResult, *dp.MEFPerfResult, error) {
	full, err := scripted[*dp.MEFFullResult](d)
	if full == nil {
		return nil, nil, err
	}
	return full.Config, full.Performance, err
}

func (d *scriptedDataplane) RunY1731DelayTest(*dp.Y1731Config) (*dp.Y1731DelayResult, error) {
	return scripted[*dp.Y1731DelayResult](d)
}

func (d *scriptedDataplane) RunY1731LossTest(*dp.Y1731Config) (*dp.Y1731LossResult, error) {
	return scripted[*dp.Y1731LossResult](d)
}

func (d *scriptedDataplane) RunY1731SyntheticLossTest(*dp.Y1731Config) (*dp.Y1731LossResult, error) {
	return scripted[*dp.Y1731LossResult](d)
}

func (d *scriptedDataplane) RunY1731LoopbackTest(*dp.Y1731Config) (*dp.Y1731LoopbackResult, error) {
	return scripted[*dp.Y1731LoopbackResult](d)
}

func (d *scriptedDataplane) RunRFC2889ForwardingTest(*dp.RFC2889Config) (*dp.RFC2889ForwardingResult, error) {
	return scripted[*dp.RFC2889ForwardingResult](d)
}

func (d *scriptedDataplane) RunRFC2889CachingTest(*dp.RFC2889Config) (*dp.RFC2889CachingResult, error) {
	return scripted[*dp.RFC2889CachingResult](d)
}

func (d *scriptedDataplane) RunRFC2889LearningTest(*dp.RFC2889Config) (*dp.RFC2889LearningResult, error) {
	return scripted[*dp.RFC2889LearningResult](d)
}

func (d *scriptedDataplane) RunRFC2889BroadcastTest(*dp.RFC2889Config) (*dp.RFC2889BroadcastResult, error) {
	return scripted[*dp.RFC2889BroadcastResult](d)
}

func (d *scriptedDataplane) RunRFC2889CongestionTest(*dp.RFC2889Config) (*dp.RFC2889CongestionResult, error) {
	return scripted[*dp.RFC2889CongestionResult](d)
}

func (d *scriptedDataplane) RunRFC6349ThroughputTest(*dp.RFC6349Config) (*dp.RFC6349Result, error) {
	return scripted[*dp.RFC6349Result](d)
}

func (d *scriptedDataplane) RunRFC6349PathTest(*dp.RFC6349Config) (*dp.TCPPathInfo, error) {
	return scripted[*dp.TCPPathInfo](d)
}

func (d *scriptedDataplane) RunTSNGateTimingTest(*dp.TSNConfig) (*dp.TSNTimingResult, error) {
	return scripted[*dp.TSNTimingResult](d)
}

func (d *scriptedDataplane) RunTSNIsolationTest(*dp.TSNConfig) (*dp.TSNIsolationResult, error) {
	return scripted[*dp.TSNIsolationResult](d)
}

func (d *scriptedDataplane) RunTSNLatencyTest(*dp.TSNConfig) (*dp.TSNLatencyResult, error) {
	return scripted[*dp.TSNLatencyResult](d)
}

func (d *scriptedDataplane) RunTSNFullTest(*dp.TSNConfig) (*dp.TSNFullResult, error) {
	return scripted[*dp.TSNFullResult](d)
}

func (d *scriptedDataplane) RunCustomStreamTest(*dp.TrafficGenConfig) (*dp.TrafficGenResult, error) {
	return scripted[*dp.TrafficGenResult](d)
}

// executor is the module's own executor over this dataplane.
func (d *scriptedDataplane) executor(module string) (api.TestExecutor, error) {
	switch module {
	case benchmark.ModuleName:
		return benchmark.NewExecutorWithDataplane(d), nil
	case certify.ModuleName:
		return certify.NewExecutorWithDataplane(d), nil
	case measure.ModuleName:
		return measure.NewExecutorWithDataplane(d), nil
	case servicetest.ModuleName:
		return servicetest.NewExecutorWithDataplane(d), nil
	case trafficgen.ModuleName:
		return trafficgen.NewExecutorWithDataplane(d), nil
	default:
		return nil, fmt.Errorf("no executor for module %q", module)
	}
}

// verdictCase is what a test type can measure. A nil field is an outcome the
// type cannot have: passed is nil for a type with no acceptance criteria,
// ungraded is nil for a type whose measurement is always judged, and untimed is
// nil for a type judged on no delay.
type verdictCase struct {
	passed   any
	missed   any
	ungraded any
	silent   any // nothing sent, or nothing back; an error stands for a dataplane that refuses it
	untimed  any // a pass, but for frames that came back and could not be timed
}

func y1564Steps(framesTx uint64) [4]dp.Y1564StepResult {
	var steps [4]dp.Y1564StepResult
	for i := range steps {
		steps[i].FramesTx = framesTx
	}
	return steps
}

func mefSteps(framesTx uint64) [4]dp.MEFStepResult {
	var steps [4]dp.MEFStepResult
	for i := range steps {
		steps[i].FramesTx = framesTx
	}
	return steps
}

func isolationClass(tx, rx uint64) [8]dp.TSNClassResult {
	return [8]dp.TSNClassResult{{FramesTx: tx, FramesRx: rx}}
}

// verdictCases covers every test type. TestEveryTestTypeHasVerdictCases fails
// when one is added without an entry here.
func verdictCases() map[string]verdictCase {
	untimedSteps := y1564Steps(1000)
	untimedSteps[3].FramesTimed, untimedSteps[3].FramesUntimed = 999, 1
	untimedMEFSteps := mefSteps(1000)
	untimedMEFSteps[3].FramesTimed, untimedMEFSteps[3].FramesUntimed = 999, 1
	noReturn := fmt.Errorf("test %w", dp.ErrNoFramesReturned)
	y1564Config := func(pass bool) *dp.Y1564ConfigResult {
		return &dp.Y1564ConfigResult{Steps: y1564Steps(1000), ServicePass: pass}
	}
	y1564Perf := func(pass bool) *dp.Y1564PerfResult {
		return &dp.Y1564PerfResult{FramesTx: 1000, ServicePass: pass}
	}
	mefConfig := func(pass bool) *dp.MEFConfigResult {
		return &dp.MEFConfigResult{NumSteps: 4, Steps: mefSteps(1000), OverallPassed: pass}
	}
	mefPerf := func(pass bool) *dp.MEFPerfResult {
		return &dp.MEFPerfResult{FramesTx: 1000, OverallPassed: pass}
	}

	return map[string]verdictCase{
		"rfc2544_throughput": {
			passed: &dp.ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000},
			missed: &dp.ThroughputResultCLI{Iterations: 10},
			// A frame above the MTU loses nothing, so a rate "passes" at 0 pps.
			silent: &dp.ThroughputResultCLI{OfferedRatePct: 50, GeneratorLimited: true},
		},
		"rfc2544_latency":    {ungraded: dp.LatencyResults{{Latency: dp.LatencyStats{Count: 10}}}, silent: noReturn},
		"rfc2544_frame_loss": {ungraded: dp.FrameLossResults{{FramesTx: 10, FramesRx: 1}}, silent: noReturn},
		"rfc2544_back_to_back": {
			passed: &dp.BackToBackResultCLI{MaxBurstFrames: 4096, Trials: 1},
			missed: &dp.BackToBackResultCLI{},
			silent: noReturn,
		},
		"rfc2544_system_recovery": {
			passed: &dp.RecoveryResultCLI{RecoveryTimeMs: 1100, Trials: 1},
			missed: &dp.RecoveryResultCLI{RecoveryTimeMs: -1, FramesLost: 900, Trials: 1},
			silent: &dp.RecoveryResultCLI{},
		},
		"rfc2544_reset": {
			passed:   &dp.ResetResultCLI{ResetTimeMs: 4000, FramesLost: 900, Trials: 1},
			missed:   &dp.ResetResultCLI{ResetTimeMs: -1, FramesLost: 900},
			ungraded: &dp.ResetResultCLI{ResetTimeMs: -1},
			silent:   errors.New("socket closed"),
		},
		"y1564_config": {
			passed: y1564Config(true), missed: y1564Config(false),
			silent:  &dp.Y1564ConfigResult{ServicePass: true},
			untimed: &dp.Y1564ConfigResult{Steps: untimedSteps, ServicePass: true},
		},
		"y1564_perf": {
			passed: y1564Perf(true), missed: y1564Perf(false), silent: &dp.Y1564PerfResult{ServicePass: true},
			untimed: &dp.Y1564PerfResult{FramesTx: 1000, FramesTimed: 999, FramesUntimed: 1, ServicePass: true},
		},
		"y1564": {
			passed: &dp.Y1564FullResult{Config: y1564Config(true), Performance: y1564Perf(true)},
			missed: &dp.Y1564FullResult{Config: y1564Config(true), Performance: y1564Perf(false)},
			silent: &dp.Y1564FullResult{Config: y1564Config(true), Performance: &dp.Y1564PerfResult{ServicePass: true}},
		},
		"mef_config": {
			passed: mefConfig(true), missed: mefConfig(false),
			silent:  &dp.MEFConfigResult{NumSteps: 4, OverallPassed: true},
			untimed: &dp.MEFConfigResult{NumSteps: 4, Steps: untimedMEFSteps, OverallPassed: true},
		},
		"mef_perf": {
			passed: mefPerf(true), missed: mefPerf(false), silent: &dp.MEFPerfResult{OverallPassed: true},
			untimed: &dp.MEFPerfResult{FramesTx: 1000, FramesTimed: 999, FramesUntimed: 1, OverallPassed: true},
		},
		"mef": {
			passed: &dp.MEFFullResult{Config: mefConfig(true), Performance: mefPerf(true)},
			// The dataplane skips the performance test after a failed
			// configuration, and leaves its result empty.
			missed: &dp.MEFFullResult{Config: mefConfig(false), Performance: &dp.MEFPerfResult{}},
			silent: &dp.MEFFullResult{Config: mefConfig(true), Performance: &dp.MEFPerfResult{OverallPassed: true}},
		},
		"y1731_delay": {
			ungraded: &dp.Y1731DelayResult{FramesSent: 10, FramesReceived: 1},
			silent:   &dp.Y1731DelayResult{FramesSent: 10},
		},
		"y1731_loss": {
			ungraded: &dp.Y1731LossResult{FramesTx: 10, FramesRx: 1},
			silent:   &dp.Y1731LossResult{FramesTx: 10},
		},
		"y1731_slm": {
			ungraded: &dp.Y1731LossResult{FramesTx: 10, FramesRx: 1},
			silent:   &dp.Y1731LossResult{FramesTx: 10},
		},
		"y1731_loopback": {
			ungraded: &dp.Y1731LoopbackResult{LBMSent: 10, LBRReceived: 1},
			silent:   &dp.Y1731LoopbackResult{LBMSent: 10},
		},
		"rfc2889_forwarding": {
			passed: &dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 10, MaxRateFps: 10},
			missed: &dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 5},
			silent: &dp.RFC2889ForwardingResult{FramesTx: 10},
		},
		"rfc2889_caching": {
			ungraded: &dp.RFC2889CachingResult{AddressesTested: 8192, AddressesCached: 8192},
			missed:   &dp.RFC2889CachingResult{AddressesTested: 8192},
			silent:   noReturn,
		},
		"rfc2889_learning": {
			ungraded: &dp.RFC2889LearningResult{LearningRateFps: 99902},
			missed:   &dp.RFC2889LearningResult{},
			silent:   noReturn,
		},
		"rfc2889_broadcast": {
			ungraded: &dp.RFC2889BroadcastResult{BroadcastRateFps: 1000},
			missed:   &dp.RFC2889BroadcastResult{},
			silent:   noReturn,
		},
		"rfc2889_congestion": {
			ungraded: &dp.RFC2889CongestionResult{FramesTx: 10, FramesRx: 5},
			silent:   &dp.RFC2889CongestionResult{FramesTx: 10},
		},
		"rfc6349_throughput": {
			passed: &dp.RFC6349Result{BytesTransferred: 1500, TCPEfficiency: 100, Passed: true},
			// The two-daemon run of #2494.
			missed: &dp.RFC6349Result{BytesTransferred: 1500, TCPEfficiency: 100, TransferTimeRatio: 6.02},
			silent: &dp.RFC6349Result{BytesTransferred: 1500},
		},
		"rfc6349_path": {ungraded: &dp.TCPPathInfo{RTTSamples: 10}, silent: &dp.TCPPathInfo{RTTMinMs: 0.1}},
		"tsn_timing": {
			passed: &dp.TSNTimingResult{Samples: 10, GateTimingPassed: true},
			missed: &dp.TSNTimingResult{Samples: 10, TimingErrors: 1},
			silent: &dp.TSNTimingResult{GateTimingPassed: true},
		},
		"tsn_isolation": {
			passed: &dp.TSNIsolationResult{NumClasses: 1, ClassResults: isolationClass(10, 10), OverallPassed: true},
			missed: &dp.TSNIsolationResult{NumClasses: 1, ClassResults: isolationClass(10, 10)},
			silent: &dp.TSNIsolationResult{NumClasses: 1, ClassResults: isolationClass(10, 0), OverallPassed: true},
		},
		"tsn_latency": {
			passed:  &dp.TSNLatencyResult{Samples: 10, OverallPassed: true},
			missed:  &dp.TSNLatencyResult{Samples: 10, LatencyMaxNs: 2194537},
			silent:  &dp.TSNLatencyResult{OverallPassed: true},
			untimed: &dp.TSNLatencyResult{Samples: 9, Untimed: 1, OverallPassed: true},
		},
		"tsn": {
			passed: &dp.TSNFullResult{TimingResult: dp.TSNTimingResult{Samples: 10}, OverallPassed: true},
			missed: &dp.TSNFullResult{TimingResult: dp.TSNTimingResult{Samples: 10}},
			silent: &dp.TSNFullResult{OverallPassed: true},
		},
		"custom_stream": {
			ungraded: &dp.TrafficGenResult{PacketsSent: 10, PacketsRecv: 1},
			silent:   &dp.TrafficGenResult{PacketsSent: 10},
		},
	}
}

// testTypesWithAnExecutor is every test type the daemon can run, from the
// registry it runs them from. The reflector measures nothing.
func testTypesWithAnExecutor() []string {
	var testTypes []string
	for _, module := range services.GetAllModules() {
		if _, ok := services.Factory(module.Name()); ok {
			testTypes = append(testTypes, module.TestTypes()...)
		}
	}
	return testTypes
}

func TestEveryTestTypeHasVerdictCases(t *testing.T) {
	cases := verdictCases()
	for _, testType := range testTypesWithAnExecutor() {
		c, ok := cases[testType]
		if !ok {
			t.Errorf("%s has no verdict cases: add what it reports when it passes, misses and hears nothing", testType)
			continue
		}
		if c.silent == nil {
			t.Errorf("%s does not say what it reports with no traffic", testType)
		}
		if c.passed == nil && c.ungraded == nil {
			t.Errorf("%s neither passes nor reports a measurement without criteria", testType)
		}
		if c.passed != nil && c.missed == nil {
			t.Errorf("%s can pass but has no failing case", testType)
		}
		delete(cases, testType)
	}
	for testType := range cases {
		t.Errorf("%s has verdict cases but is not a test type", testType)
	}
}

// Every surface reads the stored run, so what each test type stores decides
// what the CLI, the UI and the exports say (#1463, #2494).
func TestStoredRunReportsTheMeasurementsVerdict(t *testing.T) {
	for testType, c := range verdictCases() {
		t.Run(testType, func(t *testing.T) {
			checkStoredRuns(t, testType, c)
		})
	}
}

func checkStoredRuns(t *testing.T, testType string, c verdictCase) {
	t.Helper()
	// One server per type: a run costs a handful of requests, and all of them
	// from one address would meet the API rate limit.
	var dataplane *scriptedDataplane
	s, token, iface := startModuleServer(t, func(module string) (api.TestExecutor, error) {
		return dataplane.executor(module)
	})
	plan := `{"testType":"` + testType + `"}`

	for _, want := range []storedOutcome{
		{"passed", c.passed, modtypes.VerdictPass, "passed", "completed"},
		{"missed", c.missed, modtypes.VerdictFail, "failed", "error"},
		{"ungraded", c.ungraded, modtypes.VerdictInconclusive, "inconclusive", "completed"},
		{"silent", c.silent, modtypes.VerdictError, "failed", "error"},
		{"untimed", c.untimed, modtypes.VerdictError, "failed", "error"},
	} {
		if want.measurement == nil {
			continue
		}
		t.Run(want.name, func(t *testing.T) {
			dataplane = &scriptedDataplane{measurement: want.measurement}
			if err, isErr := want.measurement.(error); isErr {
				dataplane = &scriptedDataplane{err: err}
			}
			stats := runPlanUntil(t, s, token, iface, plan, want.runStatus)
			assertStepStatuses(t, stats, want.stepStatus)
			assertStoredOutcome(t, storedResult(t, s, token), testType, want.verdict)
		})
	}

	t.Run("aborted", func(t *testing.T) {
		// The dataplane hands back its best measurement on the way out.
		dataplane = &scriptedDataplane{
			measurement: c.passed, started: make(chan struct{}), cancelled: make(chan struct{}),
		}
		if c.passed == nil {
			dataplane.measurement = c.ungraded
		}
		startRunPlan(t, s, token, iface, plan)
		<-dataplane.started
		stopRun(t, s, token)

		stored := storedResult(t, s, token)
		if stored.Verdict != modtypes.VerdictInconclusive || stored.Status != "cancelled" {
			t.Errorf("verdict %q, status %q, want inconclusive and cancelled", stored.Verdict, stored.Status)
		}
		if stored.Steps[0].Status != "cancelled" || stored.Steps[0].Result != nil {
			t.Errorf("aborted step = %+v, want cancelled with no result", stored.Steps[0])
		}
	})
}

// storedOutcome is a measurement and what the run that made it must store.
type storedOutcome struct {
	name        string
	measurement any
	verdict     modtypes.Verdict
	stepStatus  string
	runStatus   string
}

func assertStoredOutcome(t *testing.T, stored api.TestResultResponse, testType string, want modtypes.Verdict) {
	t.Helper()
	if stored.Verdict != want {
		t.Errorf("run verdict = %q, want %q", stored.Verdict, want)
	}
	step := stored.Steps[0]
	if step.Result == nil || step.Result.Verdict != want {
		t.Fatalf("step result = %+v, want verdict %q", step.Result, want)
	}
	if want != modtypes.VerdictPass && step.Error == "" && step.Result.Message == "" {
		t.Error("the step does not say why it is not a pass")
	}
	// The stored run is the record of the test, so it says which test this was,
	// what it measured and what it was judged against (#2495).
	if stored.TestType != testType || step.TestType != testType || stored.Module != step.Module {
		t.Errorf("run is %q on %q, step %q on %q; want %q",
			stored.TestType, stored.Module, step.TestType, step.Module, testType)
	}
	judged := want == modtypes.VerdictPass || want == modtypes.VerdictFail
	if judged && len(step.Result.Criteria) == 0 {
		t.Error("the step was judged but does not say against what")
	}
	if (judged || want == modtypes.VerdictInconclusive) && step.Result.Data == nil {
		t.Error("the step dropped its measurement")
	}
}

func stopRun(t *testing.T, s *api.Server, token string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/test/stop", nil)
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("stop = %d: %s", w.Code, w.Body.String())
	}
}

// A run is Passed only when every test in it is: one without criteria leaves
// the run without a verdict, and does not stop the tests after it.
func TestRunOfSeveralTestsPassesOnlyWhenAllDo(t *testing.T) {
	cases := verdictCases()
	s, token, iface := startModuleServer(t, func(module string) (api.TestExecutor, error) {
		if module == measure.ModuleName {
			return (&scriptedDataplane{measurement: cases["y1731_loss"].ungraded}).executor(module)
		}
		return (&scriptedDataplane{measurement: cases["rfc2544_throughput"].passed}).executor(module)
	})

	stats := runPlanUntil(t, s, token, iface,
		`{"testType":"rfc2544_throughput"},{"testType":"y1731_loss"},{"testType":"rfc2544_throughput"}`, "completed")
	assertStepStatuses(t, stats, "passed", "inconclusive", "passed")
	stored := storedResult(t, s, token)
	if stored.Verdict != modtypes.VerdictInconclusive {
		t.Errorf("run verdict = %q, want inconclusive", stored.Verdict)
	}
	if stored.TestType != "rfc2544_throughput, y1731_loss" || stored.Module != "benchmark, measure" {
		t.Errorf("run is %q on %q, want each test and module named once", stored.TestType, stored.Module)
	}

	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"},{"testType":"rfc2544_throughput"}`, "completed")
	if got := storedResult(t, s, token).Verdict; got != modtypes.VerdictPass {
		t.Errorf("run verdict = %q, want pass", got)
	}
}

// An executor that forgets its verdict is broken, not successful.
func TestAResultWithNoVerdictIsAnError(t *testing.T) {
	s, token, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return verdictlessExecutor{}, nil })
	stats := runPlanUntilFailed(t, s, token, iface, `{"testType":"tsn"}`)
	assertStepStatuses(t, stats, "failed")
	if got := storedResult(t, s, token).Verdict; got != modtypes.VerdictError {
		t.Errorf("run verdict = %q, want error", got)
	}
}

type verdictlessExecutor struct{}

func (verdictlessExecutor) Close() {}
func (verdictlessExecutor) Execute(testType string, _ *modtypes.TestConfig) (*modtypes.Result, error) {
	return &modtypes.Result{TestType: testType}, nil
}

// startModuleServer is startPlanServer with the executor chosen by module.
func startModuleServer(
	t *testing.T,
	executor func(module string) (api.TestExecutor, error),
) (*api.Server, string, string) {
	t.Helper()
	s, token, iface := startPlanServer(t, nil)
	s.UseTestExecutorResolver(func(module string) (api.TestExecutorFactory, bool) {
		return func(string) (api.TestExecutor, error) { return executor(module) }, true
	})
	return s, token, iface
}

func storedResult(t *testing.T, s *api.Server, token string) api.TestResultResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/test/result", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("result = %d: %s", w.Code, w.Body.String())
	}
	var result api.TestResultResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return result
}
