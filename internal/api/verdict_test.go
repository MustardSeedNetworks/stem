// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
	"github.com/MustardSeedNetworks/stem/internal/services/trafficgen"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

// scriptedDataplane answers every test type's runner with the one measurement
// it was given, through the module executors the daemon really uses.
type scriptedDataplane struct {
	measurement any
	err         error
	// given is everything the executor handed the dataplane, in order.
	given []any
	marks modtypes.MarksSeen
	// farEnd is the other end of a two-way test.
	farEnd *scriptedFarEnd

	// started and cancelled make a runner wait to be stopped, when set.
	started, cancelled  chan struct{}
	startOnce, stopOnce sync.Once
}

var (
	_ benchmark.Dataplane          = (*scriptedDataplane)(nil)
	_ certify.Dataplane            = (*scriptedDataplane)(nil)
	_ measure.ProbeDataplane       = (*scriptedDataplane)(nil)
	_ servicetest.ServiceDataplane = (*scriptedDataplane)(nil)
	_ trafficgen.StreamDataplane   = (*scriptedDataplane)(nil)
)

func scripted[T any](d *scriptedDataplane, given ...any) (T, error) {
	d.given = append(d.given, given...)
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

func (d *scriptedDataplane) Configure(cfg *dp.Config) error {
	d.given = append(d.given, *cfg)
	return nil
}

func (d *scriptedDataplane) SetFrameSize(size uint32) { d.given = append(d.given, size) }

func (d *scriptedDataplane) SetFrameMix(mix []modtypes.FrameMixEntry) {
	d.given = append(d.given, mix)
}

func (*scriptedDataplane) Close() {}

func (d *scriptedDataplane) MarksSeen() modtypes.MarksSeen { return d.marks }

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

func (d *scriptedDataplane) RunLatencyTest(loads []float64) (dp.LatencyResults, error) {
	return scripted[dp.LatencyResults](d, loads)
}

func (d *scriptedDataplane) RunFrameLossTest() (dp.FrameLossResults, error) {
	return scripted[dp.FrameLossResults](d)
}

func (d *scriptedDataplane) RunBackToBackTest(trials uint32) (*dp.BackToBackResultCLI, error) {
	return scripted[*dp.BackToBackResultCLI](d, trials)
}

func (d *scriptedDataplane) RunSystemRecoveryTest(trials uint32) (*dp.RecoveryResultCLI, error) {
	return scripted[*dp.RecoveryResultCLI](d, trials)
}

func (d *scriptedDataplane) RunResetTest() (*dp.ResetResultCLI, error) {
	return scripted[*dp.ResetResultCLI](d)
}

func (d *scriptedDataplane) RunY1564ConfigTest(service *dp.Y1564Service) (*dp.Y1564ConfigResult, error) {
	if full, ok := d.measurement.(*dp.Y1564FullResult); ok {
		d.given = append(d.given, *service)
		d.awaitStop()
		return full.Config, nil
	}
	return scripted[*dp.Y1564ConfigResult](d, *service)
}

func (d *scriptedDataplane) RunY1564PerfTest(
	services []*dp.Y1564Service, duration uint32,
) ([]*dp.Y1564PerfResult, error) {
	if full, ok := d.measurement.(*dp.Y1564FullResult); ok {
		d.given = append(d.given, *services[0], duration)
		d.awaitStop()
		return []*dp.Y1564PerfResult{full.Performance}, nil
	}
	result, err := scripted[*dp.Y1564PerfResult](d, *services[0], duration)
	return []*dp.Y1564PerfResult{result}, err
}

func (d *scriptedDataplane) RunMEFConfigTest(cfg *dp.MEFConfig) (*dp.MEFConfigResult, error) {
	return scripted[*dp.MEFConfigResult](d, *cfg)
}

func (d *scriptedDataplane) RunMEFPerfTest(cfg *dp.MEFConfig) (*dp.MEFPerfResult, error) {
	return scripted[*dp.MEFPerfResult](d, *cfg)
}

func (d *scriptedDataplane) RunMEFFullTest(cfg *dp.MEFConfig) (*dp.MEFConfigResult, *dp.MEFPerfResult, error) {
	full, err := scripted[*dp.MEFFullResult](d, *cfg)
	if full == nil {
		return nil, nil, err
	}
	return full.Config, full.Performance, err
}

func (d *scriptedDataplane) RunProbeTest(cfg *dp.ProbeConfig) (*dp.ProbeResult, error) {
	return scripted[*dp.ProbeResult](d, *cfg)
}

func (d *scriptedDataplane) RunRFC2889ForwardingTest(cfg *dp.RFC2889Config) (*dp.RFC2889ForwardingResult, error) {
	return scripted[*dp.RFC2889ForwardingResult](d, *cfg)
}

func (d *scriptedDataplane) RunRFC2889BroadcastTest(
	cfg *dp.RFC2889Config, _ [16]byte,
) (*dp.RFC2889BroadcastResult, error) {
	return scripted[*dp.RFC2889BroadcastResult](d, *cfg)
}

func (d *scriptedDataplane) runTCP(
	_ context.Context, _ tcptest.Streams, cfg tcptest.Config,
) (*tcptest.Result, error) {
	return scripted[*tcptest.Result](d, cfg)
}

func (d *scriptedDataplane) RunPathCheckThroughputTest(cfg *dp.PathCheckConfig) (*dp.PathThroughputResult, error) {
	return scripted[*dp.PathThroughputResult](d, *cfg)
}

func (d *scriptedDataplane) RunPathCheckRTTTest(cfg *dp.PathCheckConfig) (*dp.PathRTTResult, error) {
	return scripted[*dp.PathRTTResult](d, *cfg)
}

func (d *scriptedDataplane) RunTSNLatencyTest(cfg *dp.TSNConfig) (*dp.TSNLatencyResult, error) {
	return scripted[*dp.TSNLatencyResult](d, *cfg)
}

// twoWayPath is what happens to the frames of a two-way test, the same in both directions.
type twoWayPath struct {
	sent    float64 // share of the frames due
	arrived float64 // share of those sent
}

func (p twoWayPath) counts(sentMbps, heardMbps float64, frameSize, seconds int) refsession.TrialCounts {
	due := func(mbps float64) uint64 { return uint64(mbps * 1e6 / 8 / float64(frameSize) * float64(seconds)) }
	sent := uint64(float64(due(sentMbps)) * p.sent)
	return refsession.TrialCounts{
		Sent: sent, NotSent: due(sentMbps) - sent, Seconds: float64(seconds), Dropped: new(uint64), Overlapped: true,
		Received: uint64(float64(due(heardMbps)) * p.sent * p.arrived), Delay: new(refsession.DelayGrowth),
	}
}

// scriptedFarEnd is the reflector's end of a two-way test over a scripted dataplane.
type scriptedFarEnd struct {
	trial  refsession.Trial
	counts refsession.TrialCounts
}

func (f *scriptedFarEnd) StartTrial(_ context.Context, trial refsession.Trial) error {
	f.trial = trial
	return nil
}

func (f *scriptedFarEnd) Heard(bool) {}

func (f *scriptedFarEnd) TrialCounts(context.Context, uint32) (refsession.TrialCounts, error) {
	return f.counts, nil
}

func (d *scriptedDataplane) TwoWayFramesHeard() (uint64, uint64) { return 0, 0 }

func (d *scriptedDataplane) RunTwoWayTrial(_ [16]byte, trial *dp.TwoWayTrial) (*dp.TwoWayOutcome, error) {
	asked := d.farEnd.trial
	path, err := scripted[twoWayPath](d, *trial, asked)
	size, seconds := int(trial.FrameSize), int(trial.Measured.Seconds())
	d.farEnd.counts = path.counts(asked.DownMbps, asked.UpMbps, size, seconds)
	here := path.counts(asked.UpMbps, asked.DownMbps, size, seconds)
	return &dp.TwoWayOutcome{
		Sent: here.Sent, NotSent: here.NotSent, Seconds: here.Seconds, Received: here.Received, Dropped: here.Dropped,
		Delays:     slices.Repeat([]dp.DelayPart{{Frames: 1}}, 20),
		Overlapped: true, Heard: here.Received > 0,
	}, err
}

func (d *scriptedDataplane) RunCustomStreamTest(cfg *dp.TrafficGenConfig) (*dp.TrafficGenResult, error) {
	return scripted[*dp.TrafficGenResult](d, *cfg)
}

// executor is the module's own executor over this dataplane.
func (d *scriptedDataplane) executor(module string) (api.TestExecutor, error) {
	switch module {
	case benchmark.ModuleName:
		return benchmark.NewExecutorWithDataplane(d), nil
	case certify.ModuleName:
		executor := certify.NewExecutorWithDataplane(d)
		executor.UseTCPRunner(d.runTCP)
		return executor, nil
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
// ungraded is nil for a type whose measurement is always judged, untimed is nil
// for a type judged on no delay, and unsure for one that has no limits.
type verdictCase struct {
	passed   any
	missed   any
	ungraded any
	silent   any // nothing sent, or nothing back; an error stands for a dataplane that refuses it
	unheard  any // frames sent and none back, at any rate
	untimed  any // a pass, but for frames that came back and could not be timed
	unsure   any // a pass, but for this computer, which could not keep up
}

func limitMark(pass bool) modtypes.Mark {
	if pass {
		return modtypes.Mark{State: modtypes.Met}
	}
	return modtypes.Mark{State: modtypes.NotMet}
}

func serviceLimits(pass bool) dp.ServiceMarks {
	return dp.ServiceMarks{Loss: limitMark(pass), Delay: limitMark(pass), DelayVariation: limitMark(pass)}
}

// shortLimits were kept at less than the rate to test at.
func shortLimits() dp.ServiceMarks {
	short := modtypes.Unjudged(modtypes.SentTooLittle)
	return dp.ServiceMarks{Loss: short, Delay: short, DelayVariation: short}
}

// y1564Steps are steps that sent framesTx frames each. In a service that
// passed, every step timed them all and met every limit.
func y1564Steps(framesTx uint64, pass bool) [4]dp.Y1564StepResult {
	var steps [4]dp.Y1564StepResult
	for i := range steps {
		steps[i] = dp.Y1564StepResult{
			FramesTx: framesTx, FramesRx: framesTx, FramesTimed: framesTx, DelayMeasured: true,
			Limits: serviceLimits(pass),
		}
	}
	return steps
}

func mefSteps(pass bool) [4]dp.MEFStepResult {
	var steps [4]dp.MEFStepResult
	for i := range steps {
		steps[i] = dp.MEFStepResult{
			FramesTx:    1000,
			FramesRx:    1000,
			FramesTimed: 1000,
			Limits:      serviceLimits(pass),
		}
	}
	return steps
}

func timedPath(untimed uint64) dp.PathRTTResult {
	return dp.PathRTTResult{
		FramesTx: 10, RTTSamples: 10 - untimed, Untimed: untimed,
		Limits: dp.PathRTTMarks{MinRTT: limitMark(true), MaxRTT: limitMark(true)},
	}
}

// tcpResult carried this much of a possible 95 Mbps each way.
func tcpResult(goodput float64, limits tcptest.Limits) *tcptest.Result {
	way := tcptest.Direction{
		GoodputMbps: goodput, AchievableMbps: 95, TransferTimeRatio: 95 / max(goodput, 1),
		PerStream: []tcptest.StreamResult{{GoodputMbps: goodput}},
	}
	if limits.MaxTransferTimeRatio > 0 {
		way.Marks.TransferTimeRatio = limitMark(way.TransferTimeRatio <= limits.MaxTransferTimeRatio)
	}
	return &tcptest.Result{Upstream: way, Downstream: way, Limits: limits}
}

func broadcastResult(rates dp.RFC2889ForwardingResult) *dp.RFC2889BroadcastResult {
	return &dp.RFC2889BroadcastResult{RFC2889ForwardingResult: rates}
}

// verdictCases covers every test type. TestEveryTestTypeHasVerdictCases fails
// when one is added without an entry here.
func verdictCases() map[string]verdictCase {
	untimedSteps := y1564Steps(1000, true)
	untimedSteps[3].FramesTimed, untimedSteps[3].FramesUntimed = 999, 1
	untimedMEFSteps := mefSteps(true)
	untimedMEFSteps[3].FramesTimed, untimedMEFSteps[3].FramesUntimed = 999, 1
	shortSteps := y1564Steps(1000, true)
	shortSteps[3].GeneratorLimited, shortSteps[3].Limits = true, shortLimits()
	shortMEFSteps := mefSteps(true)
	shortMEFSteps[3].GeneratorLimited, shortMEFSteps[3].Limits = true, shortLimits()
	shortY1564 := &dp.Y1564PerfResult{
		FramesTx: 1000, FramesRx: 1000, FramesTimed: 1000, DelayMeasured: true,
		GeneratorLimited: true, Limits: shortLimits(),
	}
	shortMEF := &dp.MEFPerfResult{
		FramesTx: 1000, FramesRx: 1000, FramesTimed: 1000, GeneratorLimited: true, Limits: shortLimits(),
	}
	shortTCP := tcpResult(50, tcptest.Limits{MaxTransferTimeRatio: 1.2})
	shortTCP.Upstream.SenderMeasured, shortTCP.Upstream.BusyPct = true, 10
	shortTCP.Upstream.Marks.TransferTimeRatio = modtypes.Unjudged(modtypes.ComputerBehind)
	shortTCP.Downstream.Marks.TransferTimeRatio = limitMark(true)
	behind := timedPath(0)
	behind.Limits.MaxRTT = modtypes.Unjudged(modtypes.ComputerBehind)
	noReturn := fmt.Errorf("test %w", dp.ErrNoFramesReturned)
	silentY1564, silentMEF := &dp.Y1564ConfigResult{}, &dp.MEFConfigResult{NumSteps: 4}
	for i := range silentY1564.Steps {
		silentY1564.Steps[i].FramesTx, silentMEF.Steps[i].FramesTx = 1000, 1000
	}
	y1564Config := func(pass bool) *dp.Y1564ConfigResult {
		return &dp.Y1564ConfigResult{Steps: y1564Steps(1000, pass)}
	}
	y1564Perf := func(pass bool) *dp.Y1564PerfResult {
		return &dp.Y1564PerfResult{
			FramesTx: 1000, FramesRx: 1000, FramesTimed: 1000, DelayMeasured: true,
			Limits: serviceLimits(pass),
		}
	}
	mefConfig := func(pass bool) *dp.MEFConfigResult {
		return &dp.MEFConfigResult{NumSteps: 4, Steps: mefSteps(pass)}
	}
	mefPerf := func(pass bool) *dp.MEFPerfResult {
		return &dp.MEFPerfResult{
			FramesTx: 1000, FramesRx: 1000, FramesTimed: 1000,
			Limits: serviceLimits(pass),
		}
	}

	rttMet, rttUntimed := timedPath(0), timedPath(1)
	return map[string]verdictCase{
		"rfc2544_throughput": {
			passed: &dp.ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000},
			missed: &dp.ThroughputResultCLI{Iterations: 10},
			// A frame above the MTU loses nothing, so a rate "passes" at 0 pps.
			silent:  &dp.ThroughputResultCLI{OfferedRatePct: 50, GeneratorLimited: true},
			unheard: noReturn,
			unsure:  &dp.ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000, GeneratorLimited: true},
		},
		"rfc2544_latency": {
			ungraded: dp.LatencyResults{{Latency: dp.LatencyStats{Count: 10}}},
			silent:   noReturn,
			unheard:  noReturn,
		},
		"rfc2544_frame_loss": {
			ungraded: dp.FrameLossResults{{FramesTx: 10, FramesRx: 1}},
			silent:   noReturn,
			unheard:  noReturn,
		},
		"rfc2544_back_to_back": {
			ungraded: &dp.BackToBackResultCLI{FramesSent: 9000, FramesReceived: 8000, MeanBurstFrames: 4096, Trials: 1},
			silent:   &dp.BackToBackResultCLI{},
			unheard:  &dp.BackToBackResultCLI{FramesSent: 9000},
		},
		"rfc2544_system_recovery": {
			ungraded: &dp.RecoveryResultCLI{
				ThroughputPct: 80, OverloadRatePct: 88, FramesReceived: 900, RecoveryTimeMs: 40, Trials: 1,
			},
			silent: &dp.RecoveryResultCLI{}, unheard: noReturn,
		},
		"rfc2544_reset": {
			ungraded: &dp.ResetResultCLI{
				ThroughputPct: 80, FramesReceived: 900, ResetSeen: true, Resumed: true, LongestGapMs: 4000,
			},
			silent: &dp.ResetResultCLI{ThroughputPct: 80}, unheard: noReturn,
		},
		"y1564_config": {
			passed: y1564Config(true), missed: y1564Config(false),
			silent:  &dp.Y1564ConfigResult{},
			unheard: silentY1564,
			untimed: &dp.Y1564ConfigResult{Steps: untimedSteps},
			unsure:  &dp.Y1564ConfigResult{Steps: shortSteps},
		},
		"y1564_perf": {
			unheard: &dp.Y1564PerfResult{FramesTx: 1000},
			unsure:  shortY1564,
			passed:  y1564Perf(true),
			missed:  y1564Perf(false),
			silent:  &dp.Y1564PerfResult{Limits: serviceLimits(true)},
			untimed: &dp.Y1564PerfResult{
				FramesTx:      1000,
				FramesRx:      1000,
				FramesTimed:   999,
				FramesUntimed: 1,
				Limits:        serviceLimits(true),
			},
		},
		"y1564": {
			unheard: &dp.Y1564FullResult{Config: silentY1564, Performance: &dp.Y1564PerfResult{FramesTx: 1000}},
			unsure:  &dp.Y1564FullResult{Config: y1564Config(true), Performance: shortY1564},
			passed:  &dp.Y1564FullResult{Config: y1564Config(true), Performance: y1564Perf(true)},
			missed:  &dp.Y1564FullResult{Config: y1564Config(true), Performance: y1564Perf(false)},
			silent: &dp.Y1564FullResult{
				Config:      y1564Config(true),
				Performance: &dp.Y1564PerfResult{Limits: serviceLimits(true)},
			},
		},
		"mef_config": {
			passed: mefConfig(true), missed: mefConfig(false),
			silent:  &dp.MEFConfigResult{NumSteps: 4},
			unheard: silentMEF,
			untimed: &dp.MEFConfigResult{NumSteps: 4, Steps: untimedMEFSteps},
			unsure:  &dp.MEFConfigResult{NumSteps: 4, Steps: shortMEFSteps},
		},
		"mef_perf": {
			unheard: &dp.MEFPerfResult{FramesTx: 1000},
			unsure:  shortMEF,
			passed:  mefPerf(true),
			missed:  mefPerf(false),
			silent:  &dp.MEFPerfResult{Limits: serviceLimits(true)},
			untimed: &dp.MEFPerfResult{
				FramesTx:      1000,
				FramesRx:      1000,
				FramesTimed:   999,
				FramesUntimed: 1,
				Limits:        serviceLimits(true),
			},
		},
		"mef": {
			unheard: &dp.MEFFullResult{Config: silentMEF},
			unsure:  &dp.MEFFullResult{Config: mefConfig(true), Performance: shortMEF},
			passed:  &dp.MEFFullResult{Config: mefConfig(true), Performance: mefPerf(true)},
			// The dataplane skips the performance test after a failed
			// configuration, and leaves its result empty.
			missed: &dp.MEFFullResult{Config: mefConfig(false)},
			silent: &dp.MEFFullResult{
				Config:      mefConfig(true),
				Performance: &dp.MEFPerfResult{Limits: serviceLimits(true)},
			},
		},
		"udp_probe": {
			ungraded: &dp.ProbeResult{FramesSent: 10, FramesReceived: 10},
			silent:   &dp.ProbeResult{},
			unheard:  &dp.ProbeResult{FramesSent: 10},
		},
		"rfc2889_forwarding": {
			passed: &dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 10, ThroughputFps: 10},
			missed: &dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 5},
			silent: &dp.RFC2889ForwardingResult{}, unheard: &dp.RFC2889ForwardingResult{FramesTx: 10},
			unsure: &dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 10, ThroughputFps: 10, GeneratorLimited: true},
		},
		"rfc6349_throughput": {
			passed:   tcpResult(94, tcptest.Limits{MaxTransferTimeRatio: 1.2}),
			missed:   tcpResult(10, tcptest.Limits{MaxTransferTimeRatio: 1.2}),
			silent:   tcpResult(0, tcptest.Limits{MaxTransferTimeRatio: 1.2}),
			unheard:  tcpResult(0, tcptest.Limits{}),
			ungraded: tcpResult(94, tcptest.Limits{}),
			unsure:   shortTCP,
		},
		"two_way_throughput": {
			passed:  twoWayPath{sent: 1, arrived: 1},
			missed:  twoWayPath{sent: 1, arrived: 0.5},
			silent:  twoWayPath{},
			unheard: twoWayPath{sent: 1},
			unsure:  twoWayPath{sent: 0.5, arrived: 1},
		},
		"rfc2889_broadcast": {
			passed:  broadcastResult(dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 10, ThroughputFps: 10}),
			missed:  broadcastResult(dp.RFC2889ForwardingResult{FramesTx: 10, FramesRx: 5}),
			silent:  broadcastResult(dp.RFC2889ForwardingResult{}),
			unheard: broadcastResult(dp.RFC2889ForwardingResult{FramesTx: 10}),
			unsure: broadcastResult(dp.RFC2889ForwardingResult{
				FramesTx: 10, FramesRx: 10, ThroughputFps: 10, GeneratorLimited: true,
			}),
		},
		"pathcheck_throughput": {
			passed: &dp.PathThroughputResult{
				Path:   timedPath(0),
				Limits: dp.PathMarks{Rate: limitMark(true), Delivery: limitMark(true), Window: limitMark(true)},
			},
			missed: &dp.PathThroughputResult{
				Path: timedPath(0), TargetRateMbps: 100, OfferedRateMbps: 100,
				Limits: dp.PathMarks{Rate: limitMark(false), Delivery: limitMark(false)},
			},
			silent:  &dp.PathThroughputResult{},
			unheard: &dp.PathThroughputResult{Path: dp.PathRTTResult{FramesTx: 10}},
			untimed: &dp.PathThroughputResult{Path: timedPath(1)},
			unsure: &dp.PathThroughputResult{
				Path: timedPath(0), TargetRateMbps: 100, OfferedRateMbps: 50, GeneratorLimited: true,
				Limits: dp.PathMarks{
					Rate:     modtypes.Unjudged(modtypes.SentTooLittle),
					Delivery: limitMark(true), Window: limitMark(true),
				},
			},
		},
		"pathcheck_rtt": {
			passed: &rttMet,
			missed: &dp.PathRTTResult{
				FramesTx: 10, RTTSamples: 10, RTTMinMs: 120,
				Limits: dp.PathRTTMarks{MinRTT: limitMark(true), MaxRTT: limitMark(false)},
			},
			silent:  &dp.PathRTTResult{},
			unheard: &dp.PathRTTResult{FramesTx: 10},
			untimed: &rttUntimed,
			unsure:  &behind,
		},
		"tsn_latency": {
			passed: &dp.TSNLatencyResult{
				Samples: 10,
				Limits: dp.TSNMarks{
					MaxLatency:    limitMark(true),
					MeanDeviation: limitMark(true),
					Loss:          limitMark(true),
				},
			},
			missed: &dp.TSNLatencyResult{
				Samples:  10,
				FramesTx: 100,
				FramesRx: 10,
				LossPct:  90,
				Limits: dp.TSNMarks{
					MaxLatency:    limitMark(true),
					MeanDeviation: limitMark(true),
					Loss:          limitMark(false),
				},
			},
			silent:  &dp.TSNLatencyResult{},
			unheard: &dp.TSNLatencyResult{FramesTx: 100},
			untimed: &dp.TSNLatencyResult{Samples: 9, Untimed: 1},
			unsure: &dp.TSNLatencyResult{
				Samples: 10, FramesTx: 100, FramesRx: 100, GeneratorLimited: true,
				Limits: dp.TSNMarks{
					MaxLatency:    modtypes.Unjudged(modtypes.SentTooLittle),
					MeanDeviation: modtypes.Unjudged(modtypes.SentTooLittle),
					Loss:          modtypes.Unjudged(modtypes.SentTooLittle),
				},
			},
		},
		"custom_stream": {
			ungraded: &dp.TrafficGenResult{PacketsSent: 10, PacketsRecv: 1},
			silent:   &dp.TrafficGenResult{},
			unheard:  &dp.TrafficGenResult{PacketsSent: 10},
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
		if c.unheard == nil {
			t.Errorf("%s does not say what it reports when no frame comes back", testType)
		}
		if c.passed == nil && c.ungraded == nil {
			t.Errorf("%s neither passes nor reports a measurement without criteria", testType)
		}
		if c.passed != nil && c.missed == nil {
			t.Errorf("%s can pass but has no failing case", testType)
		}
		if c.passed != nil && c.unsure == nil {
			t.Errorf("%s can pass but does not say what it reports when this computer could not keep up", testType)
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
	api.PairPeerForTest(t, s, "192.0.2.1")
	farEnd := new(scriptedFarEnd)
	s.FarEndForTest(farEnd)
	plan := `{"testType":"` + testType + `"}`

	for _, want := range []storedOutcome{
		{"passed", c.passed, modtypes.VerdictPass, "passed", "completed"},
		{"missed", c.missed, modtypes.VerdictFail, "failed", "error"},
		{"ungraded", c.ungraded, modtypes.VerdictInconclusive, "inconclusive", "completed"},
		{"unsure", c.unsure, modtypes.VerdictInconclusive, "inconclusive", "completed"},
		{"silent", c.silent, modtypes.VerdictError, "failed", "error"},
		{"unheard", c.unheard, modtypes.VerdictError, "failed", "error"},
		{"untimed", c.untimed, modtypes.VerdictError, "failed", "error"},
	} {
		if want.measurement == nil {
			continue
		}
		t.Run(want.name, func(t *testing.T) {
			dataplane = &scriptedDataplane{measurement: want.measurement, farEnd: farEnd}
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
			measurement: c.passed, farEnd: farEnd,
			started: make(chan struct{}), cancelled: make(chan struct{}),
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
			return (&scriptedDataplane{measurement: cases["udp_probe"].ungraded}).executor(module)
		}
		return (&scriptedDataplane{measurement: cases["rfc2544_throughput"].passed}).executor(module)
	})

	stats := runPlanUntil(t, s, token, iface,
		`{"testType":"rfc2544_throughput"},{"testType":"udp_probe"},{"testType":"rfc2544_throughput"}`, "completed")
	assertStepStatuses(t, stats, "passed", "inconclusive", "passed")
	stored := storedResult(t, s, token)
	if stored.Verdict != modtypes.VerdictInconclusive {
		t.Errorf("run verdict = %q, want inconclusive", stored.Verdict)
	}
	if stored.TestType != "rfc2544_throughput, udp_probe" || stored.Module != "benchmark, measure" {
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
	stats := runPlanUntilFailed(t, s, token, iface, `{"testType":"tsn_latency"}`)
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
