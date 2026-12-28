// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

func tcpCriteria() modtypes.Criteria {
	return modtypes.Criteria{"maxTransferTimeRatio": 1.2, "minEfficiencyPct": 99, "maxBufferDelayPct": 200}
}

func tcpConfig() api.TestConfig {
	return api.TestConfig{RFC6349: &api.RFC6349TestConfig{
		BottleneckMbps: 100, Streams: 4, Duration: 31, WindowBytes: 1048576,
		MaxTransferTimeRatio: 1.2, MinEfficiencyPct: 99, MaxBufferDelayPct: 200,
	}}
}

// tcpResult is a 100 Mbps path of 20 ms that met its limits, but for change.
func tcpResult(change func(*tcptest.Result)) *tcptest.Result {
	way := tcptest.Direction{
		GoodputMbps: 91.2, AchievableMbps: 94.15, TransferTimeRatio: 1.032, BDPBytes: 250000,
		SenderMeasured: true, EfficiencyPct: 99.98, RetransmittedBytes: 72400, RTTSamples: 124, LoadedRTTMs: 41.3,
		BufferDelayPct: 106.5, MSS: 1448, PathMTU: 1500, BusyPct: 100, SendBufferBytes: 6000000,
		ReceiveWindowBytes: 12000000, PerStream: make([]tcptest.StreamResult, 4),
		Marks: tcptest.Marks{TransferTimeRatio: met(), Efficiency: met(), BufferDelay: met()},
	}
	r := &tcptest.Result{
		BaselineRTTMs: 20, BottleneckMbps: 100, Streams: 4, Upstream: way, Downstream: way,
		Limits: tcptest.Limits{MaxTransferTimeRatio: 1.2, MinEfficiencyPct: 99, MaxBufferDelayPct: 200},
	}
	if change != nil {
		change(r)
	}
	return r
}

func twoWayConfig() api.TestConfig {
	return api.TestConfig{TwoWay: &api.TwoWayTestConfig{
		UpMbps: 100, DownMbps: 20, MaxLossUpPct: 0.1, FrameSize: 1518, Duration: 60,
	}}
}

func twoWayCriteria() modtypes.Criteria {
	return modtypes.Criteria{"upMbps": 100, "upMaxLossPct": 0.1, "downMbps": 20, "downMaxLossPct": 0}
}

// twoWayResult is what Stem finds on a path that carries up and 20 Mbps down, when both ends
// count as alter says.
func twoWayResult(up float64, alter func(*twoway.Trial)) *twoway.RatePair {
	return twoWayResultIn(60, up, alter)
}

// twoWayResultIn has trials of that many seconds.
func twoWayResultIn(seconds int, up float64, alter func(*twoway.Trial)) *twoway.RatePair {
	test := twoway.Test{
		Asked:     [2]twoway.Asked{{Mbps: 100, LossPct: 0.1}, {Mbps: 20}},
		FrameSize: 1518, Seconds: seconds,
	}
	run := func(_ context.Context, asked refsession.Trial) (*twoway.Trial, error) {
		frames := func(mbps float64) uint64 { return uint64(mbps * 1e6 / 8 / 1518 * float64(asked.Seconds)) }
		way := func(mbps, carries float64) refsession.TrialCounts {
			return refsession.TrialCounts{
				Sent: frames(mbps), Received: frames(min(mbps, carries)), Seconds: float64(asked.Seconds),
				Dropped: new(uint64), Delay: new(refsession.DelayGrowth), Overlapped: true,
			}
		}
		toReflector, fromReflector := way(asked.UpMbps, up), way(asked.DownMbps, 20)
		toReflector.Received, fromReflector.Received = fromReflector.Received, toReflector.Received
		trial := twoway.Of(asked, toReflector, fromReflector)
		if alter != nil {
			alter(trial)
		}
		return trial, nil
	}
	out, err := twoway.Run(context.Background(), test, run)
	if err != nil {
		panic(err) // run gives none
	}
	return out.Result(test)
}

// unmeasuredSender is a direction as a reflector outside Linux sent it.
func unmeasuredSender(d tcptest.Direction) tcptest.Direction {
	return tcptest.Direction{
		GoodputMbps: d.GoodputMbps, AchievableMbps: d.AchievableMbps, TransferTimeRatio: d.TransferTimeRatio,
		BDPBytes: d.BDPBytes, MSS: d.MSS, PathMTU: d.PathMTU, PerStream: d.PerStream,
		Marks: tcptest.Marks{
			TransferTimeRatio: d.Marks.TransferTimeRatio,
			Efficiency:        modtypes.Unjudged(modtypes.Unmeasured),
			BufferDelay:       modtypes.Unjudged(modtypes.Unmeasured),
		},
	}
}

// sized is a measurement of a step that runs several frame sizes, as the API
// stores it.
type sized struct {
	FrameSize    uint32           `json:"frameSize"`
	Mix          string           `json:"mix,omitempty"`
	AvgFrameSize float64          `json:"avgFrameSize,omitempty"`
	Verdict      modtypes.Verdict `json:"verdict"`
	Data         any              `json:"data"`

	why *i18n.Why
}

// measured is one test of a run. Its verdict and reason are what the
// measurement says of itself, as they are in a real run.
type measured struct {
	testType string
	config   api.TestConfig
	criteria modtypes.Criteria
	data     modtypes.Judged
	sizes    []sized
}

func size(bytes uint32, data modtypes.Judged) sized {
	judgement := data.Judge()
	return sized{FrameSize: bytes, Verdict: judgement.Verdict, why: &judgement.Reason, Data: data}
}

func (m measured) step(t *testing.T) api.RunPlanStep {
	t.Helper()
	module := services.GetModuleForTest(m.testType)
	if module == nil {
		t.Fatalf("no module runs %s", m.testType)
	}
	verdict, data := modtypes.VerdictPass, any(m.data)
	var why *i18n.Why
	if m.data != nil {
		judgement := m.data.Judge()
		verdict, why = judgement.Verdict, &judgement.Reason
	} else {
		data = m.sizes
		for _, row := range m.sizes {
			if overall := modtypes.OverallVerdict(verdict, row.Verdict); overall != verdict {
				verdict, why = overall, row.why
			}
		}
	}
	result := &api.TestResultResponse{
		Status: "completed", TestType: m.testType, Module: module.Name(), Verdict: verdict,
		Criteria: m.criteria, Data: data,
		PacketPath:      xdpPath(),
		FarEndUnchecked: !certify.NeedsPairing(m.testType),
	}
	status, reason := "passed", ""
	if verdict != modtypes.VerdictPass {
		result.Why, reason = why, why.String()
	}
	switch verdict {
	case modtypes.VerdictPass:
	case modtypes.VerdictInconclusive:
		result.Message, status = reason, "inconclusive"
	case modtypes.VerdictError:
		result.Error, status = reason, "failed"
		modtypes.TakeMarks(m.data, modtypes.EndedInError)
		for _, row := range m.sizes {
			modtypes.TakeMarks(row.Data, modtypes.EndedInError)
		}
	case modtypes.VerdictFail:
		result.Error, status = reason, "failed"
	}
	return api.RunPlanStep{
		TestType: m.testType, Module: module.Name(), Status: status, Config: &m.config, Result: result,
	}
}

// record is a stored run of tests.
func record(t *testing.T, tests ...measured) runstore.Record {
	t.Helper()
	zone := time.FixedZone("", -7*60*60)
	response := api.TestResultResponse{Status: "completed", Verdict: modtypes.VerdictPass}
	paired := slices.ContainsFunc(tests, func(m measured) bool { return certify.NeedsPairing(m.testType) })
	for _, test := range tests {
		step := test.step(t)
		step.Result.DeviceProven = paired
		response.Steps = append(response.Steps, step)
		response.Verdict = modtypes.OverallVerdict(response.Verdict, step.Result.Verdict)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	stored := runstore.Record{
		ID:       "run-1",
		TestType: tests[0].testType,
		Module:   response.Steps[0].Module,
		Status:   response.Status,
		Verdict:  string(response.Verdict),
		StartedAt: time.Date(
			2026,
			12,
			22,
			9,
			0,
			4,
			0,
			zone,
		),
		CompletedAt: time.Date(2026, 12, 22, 9, 19, 31, 0, zone),
		Interface:   "enp3s0",
		LinkSpeed:   linkspeed.Speed{Mbps: 1000, Source: linkspeed.Reported},
		Peer:        "192.0.2.20",
		PeerPort:    3842,
		StartedBy:   "admin",
		StemVersion: "0.55.0",
		StemCommit:  "0000000",
		Result:      encoded,
	}
	if paired {
		stored.Fingerprint = reflectorCertificate
	}
	return stored
}

const reflectorCertificate = "0A:1B:2C:3D"

func rfc2544(sizes ...uint32) api.TestConfig {
	return api.TestConfig{RFC2544: &api.RFC2544TestConfig{Duration: 60, FrameSizes: sizes, Resolution: 0.1, Warmup: 2}}
}

func y1564(eir float64) api.TestConfig {
	return api.TestConfig{Y1564: &api.Y1564TestConfig{
		CIR: 100, EIR: eir, FrameSizes: []uint32{1518}, ConfigStepDuration: 60, PerfTestDuration: 900,
		FLRThreshold: 0.01, FDThreshold: 10, FDVThreshold: 5,
	}}
}

func y1564Criteria() modtypes.Criteria {
	return modtypes.Criteria{"maxFlrPct": 0.01, "maxFdMs": 10, "maxFdvMs": 5}
}

func mefCriteria() modtypes.Criteria {
	return modtypes.Criteria{"maxFlrPct": 0.01, "maxMfdMs": 10, "maxFdrMs": 5}
}

const percentileErrorPct = 0.78

// Marks as the tests decide them.
func met() modtypes.Mark           { return modtypes.Mark{State: modtypes.Met} }
func missed() modtypes.Mark        { return modtypes.Mark{State: modtypes.NotMet} }
func sentTooLittle() modtypes.Mark { return modtypes.Unjudged(modtypes.SentTooLittle) }

func allLimits(mark modtypes.Mark) dp.ServiceMarks {
	return dp.ServiceMarks{Loss: mark, Delay: mark, DelayVariation: mark}
}

func y1564Config() *dp.Y1564ConfigResult {
	result := &dp.Y1564ConfigResult{ServiceID: 1}
	frames := []uint64{123518, 247036, 370553, 494071}
	for i := range result.Steps {
		rate := float64(25 * (i + 1))
		result.Steps[i] = dp.Y1564StepResult{
			Step: uint32(
				i + 1,
			),
			OfferedRatePct:     rate,
			TargetRateMbps:     rate,
			OfferedRateMbps:    rate,
			ReceivedRateMbps:   rate,
			FramesTx:           frames[i],
			FramesRx:           frames[i],
			FramesTimed:        frames[i],
			FDAvgMs:            1.8 + rate/1000,
			FDMinMs:            1.7,
			FDMaxMs:            2.6,
			FDVMs:              0.2 + rate/500,
			PercentileErrorPct: percentileErrorPct,
			DelayMeasured:      true,
			Limits:             allLimits(met()),
		}
	}
	return result
}

// missing is the configuration test of a service that drops frames and varies
// its delay at its full rate.
func y1564Missing() *dp.Y1564ConfigResult {
	result := y1564Config()
	last := &result.Steps[3]
	last.FramesRx, last.FramesTimed, last.ReceivedRateMbps = 489722, 489722, 99.12
	last.FLRPct, last.FDAvgMs, last.FDVMs = 0.8802, 6.83, 5.41
	last.Limits.Loss, last.Limits.DelayVariation = missed(), missed()
	return result
}

func y1564Perf() *dp.Y1564PerfResult {
	return &dp.Y1564PerfResult{
		ServiceID: 1, DurationSec: 900, TargetRateMbps: 100, OfferedRateMbps: 100, ReceivedRateMbps: 99.9998,
		FramesTx: 7411067, FramesRx: 7411055, FLRPct: 0.000162, FramesTimed: 7411055,
		FDAvgMs: 1.96, FDMinMs: 1.7, FDMaxMs: 3.1, FDVMs: 0.47, PercentileErrorPct: percentileErrorPct,
		DelayMeasured: true, Limits: allLimits(met()),
	}
}

func mefConfig() *dp.MEFConfigResult {
	result := &dp.MEFConfigResult{NumSteps: 4}
	frames := []uint64{123518, 247036, 370553, 494071}
	for i := range result.Steps {
		pct := uint32(25 * (i + 1))
		result.Steps[i] = dp.MEFStepResult{
			StepPct: pct, TargetRateMbps: float64(pct), OfferedRateMbps: float64(pct), ReceivedRateMbps: float64(pct),
			FramesTx: frames[i], FramesRx: frames[i], FramesTimed: frames[i],
			MFDUs: 1840, FDMinUs: 1700, FDMaxUs: 2600, FDRUs: 310, Limits: allLimits(met()),
		}
	}
	return result
}

func mefPerf() *dp.MEFPerfResult {
	return &dp.MEFPerfResult{
		DurationSec: 900, FramesTx: 7411067, FramesRx: 7411067, FramesTimed: 7411067,
		TargetRateMbps: 100, OfferedRateMbps: 100, ReceivedRateMbps: 100,
		FDMinUs: 1700, MFDUs: 1960, FDMaxUs: 3100, FDRUs: 470,
		Limits: allLimits(met()),
	}
}

func latency(load float64) dp.LatencyResultCLI {
	return dp.LatencyResultCLI{
		FrameSize: 1518, AvgFrameSize: 1518, LoadPct: load, OfferedRatePct: load * 0.98,
		SentPct: load * 0.98, HostMeanNs: 2100, HostMaxNs: 40300,
		Latency: dp.LatencyStats{
			Count: 487000, MinNs: 18200, AvgNs: 24610, MaxNs: 91800, MeanDeviationNs: 1350,
			P50Ns: 24100, P95Ns: 29900, P99Ns: 38400, P999Ns: 61200, PercentileErrorPct: percentileErrorPct,
		},
	}
}

func pathRTT() dp.PathRTTResult {
	return dp.PathRTTResult{
		PacketBytes: 1500, RTTMinMs: 12.4, RTTAvgMs: 12.9, RTTMaxMs: 15.2, BDPBytes: 155000, FramesTx: 4280,
		RTTSamples: 4280, Limits: dp.PathRTTMarks{MinRTT: met(), MaxRTT: met()},
	}
}

func pathConfig() api.TestConfig {
	return api.TestConfig{PathCheck: &api.PathCheckTestConfig{
		TargetRateMbps: new(100.0), MaxRTTMs: 50, RWNDSize: 262144, Duration: 30, ParallelStreams: 1, MSS: 1460,
	}}
}

// fixtures is a run for each golden report: every test type, and the outcomes
// a report must not make look better than they are.
func fixtures() map[string][]measured {
	noLoss := modtypes.Criteria{"maxLossPct": 0}
	path := pathRTT()
	repeated := rfc2544(1518)
	repeated.RFC2544.Trials = 3

	return map[string][]measured{
		"rfc2544_throughput": {{
			testType: "rfc2544_throughput", config: rfc2544(64, 1518), criteria: noLoss,
			sizes: []sized{
				size(64, &dp.ThroughputResultCLI{
					FrameSize: 64, AvgFrameSize: 64, MaxRatePct: 81.24, MaxRateMbps: 618.97, MaxRatePPS: 1208929,
					OfferedRatePct: 81.24, GeneratorLimited: true, Iterations: 9,
				}),
				size(1518, &dp.ThroughputResultCLI{
					FrameSize: 1518, AvgFrameSize: 1518, MaxRatePct: 99.98, MaxRateMbps: 986.8, MaxRatePPS: 81258,
					OfferedRatePct: 100, Iterations: 1,
				}),
			},
		}},
		"rfc2544_latency": {{
			testType: "rfc2544_latency", config: rfc2544(1518),
			sizes: []sized{size(1518, dp.LatencyResults{latency(50), latency(100)})},
		}},
		"rfc2544_frame_loss": {{
			testType: "rfc2544_frame_loss", config: rfc2544(1518),
			sizes: []sized{size(1518, dp.FrameLossResults{
				{
					FrameSize:   1518,
					OfferedPct:  100,
					SentPct:     99.99,
					FramesTx:    4875000,
					FramesRx:    4826000,
					LossPct:     1.005128,
					HostLossPct: 0.4,
				},
				{
					FrameSize:  1518,
					OfferedPct: 90,
					SentPct:    90,
					FramesTx:   4387500,
					FramesRx:   4387499,
					LossPct:    0.0000228,
				},
				{
					FrameSize:  1518,
					OfferedPct: 80,
					SentPct:    79.95,
					SentShort:  true,
					FramesTx:   3897562,
					FramesRx:   3897562,
				},
			})},
		}},
		"rfc2544_back_to_back": {{
			testType: "rfc2544_back_to_back", config: repeated,
			sizes: []sized{size(1518, &dp.BackToBackResultCLI{
				FrameSize: 1518, MeanBurstFrames: 162548, MinBurstFrames: 162548, MaxBurstFrames: 162548,
				LongestTriedFrames: 162548, Trials: 3, FramesSent: 487644, FramesReceived: 487644, LineSharePct: 100,
			})},
		}},
		"rfc2544_back_to_back_bound": {{
			testType: "rfc2544_back_to_back", config: repeated,
			sizes: []sized{size(1518, &dp.BackToBackResultCLI{
				FrameSize: 1518, MeanBurstFrames: 934.67, MinBurstFrames: 934, MaxBurstFrames: 935,
				LongestTriedFrames: 162548, Trials: 3, FramesSent: 1406210, FramesReceived: 1402330,
				LowerBound: true, LineSharePct: 97.2, BurstsResent: 43,
			})},
		}},
		"rfc2544_back_to_back_ended_early": {{
			testType: "rfc2544_back_to_back", config: repeated,
			sizes: []sized{size(1518, &dp.BackToBackResultCLI{
				FrameSize: 1518, MeanBurstFrames: 934.5, MinBurstFrames: 934, MaxBurstFrames: 935,
				LongestTriedFrames: 162548, Trials: 2, TrialsWithout: 1, FramesSent: 1406210, FramesReceived: 1402330,
				LowerBound: true, LineSharePct: 97.2, BurstsResent: 43,
			})},
		}},
		"rfc2544_back_to_back_near_line_rate": {{
			testType: "rfc2544_back_to_back", config: repeated,
			sizes: []sized{size(1518, &dp.BackToBackResultCLI{
				FrameSize: 1518, MeanBurstFrames: 941, MinBurstFrames: 941, MaxBurstFrames: 941,
				LongestTriedFrames: 162548, Trials: 3, FramesSent: 981733, FramesReceived: 980749,
				LowerBound: true, NearLineRate: true, LineSharePct: 100,
			})},
		}},
		"rfc2544_back_to_back_early_loss": {{
			testType: "rfc2544_back_to_back", config: repeated,
			sizes: []sized{size(1518, &dp.BackToBackResultCLI{
				FrameSize: 1518, MeanBurstFrames: 59, MinBurstFrames: 17, MaxBurstFrames: 124,
				LongestTriedFrames: 162548, Trials: 3, FramesSent: 975288, FramesReceived: 965535,
				LineSharePct: 100, EarlyLossFrame: 3,
			})},
		}},
		"rfc2544_system_recovery": {{
			testType: "rfc2544_system_recovery", config: repeated,
			sizes: []sized{size(1518, &dp.RecoveryResultCLI{
				FrameSize:       1518,
				ThroughputPct:   80,
				OverloadRatePct: 88,
				ReducedRatePct:  44,
				OverloadSec:     60,
				WatchSec:        60,
				RecoveryTimeMs:  41.2,
				RecoveryMinMs:   38.9,
				RecoveryMaxMs:   44.7,
				ResolutionMs:    0.03,
				Trials:          3,
				FramesSent:      19300000,
				FramesReceived:  18100000,
			})},
		}},
		"rfc2544_system_recovery_paused": {{
			testType: "rfc2544_system_recovery", config: rfc2544(1518),
			sizes: []sized{size(1518, &dp.RecoveryResultCLI{
				FrameSize:       1518,
				ThroughputPct:   80,
				OverloadRatePct: 88,
				ReducedRatePct:  44,
				OverloadSec:     60,
				WatchSec:        60,
				ResolutionMs:    15.01,
				Trials:          1,
				FramesSent:      6400000,
				FramesReceived:  6000000,
				Paused:          true,
			})},
		}},
		"rfc2544_reset": {{
			testType: "rfc2544_reset", config: rfc2544(1518),
			sizes: []sized{size(1518, &dp.ResetResultCLI{
				FrameSize: 1518, ThroughputPct: 98, ResetSeen: true, LongestGapMs: 184000, ResolutionMs: 0.02,
				FramesSent: 23900000, FramesReceived: 9200000, FramesLost: 14700000,
			})},
		}},
		"rfc2889_forwarding": {{
			testType: "rfc2889_forwarding", criteria: noLoss,
			config: api.TestConfig{RFC2889: &api.RFC2889TestConfig{FrameSize: 1518, Duration: 60, Warmup: 2}},
			data: &dp.RFC2889ForwardingResult{
				FrameSize: 1518, ThroughputFps: 78003, ThroughputPct: 95.97, ThroughputMbps: 959.7, OfferedRatePct: 96,
				GeneratorLimited: true, MaxForwardingFps: 80410, MaxForwardingOfferedFps: 81274,
				FullLoadForwardingFps: 80410, FullLoadOfferedFps: 81274, FramesTx: 4680180, FramesRx: 4680180,
			},
		}},
		"rfc2889_broadcast": {{
			testType: "rfc2889_broadcast", criteria: noLoss,
			config: api.TestConfig{RFC2889: &api.RFC2889TestConfig{FrameSize: 512, Duration: 60, Warmup: 2}},
			data: &dp.RFC2889BroadcastResult{
				FrameSize: 512, ThroughputFps: 23496, ThroughputPct: 10, ThroughputMbps: 100, OfferedRatePct: 10,
				MaxForwardingFps: 23510, MaxForwardingOfferedFps: 46992,
				FullLoadForwardingFps: 23498, FullLoadOfferedFps: 234962, FramesTx: 1409760, FramesRx: 1409760,
				LatencyFrames: 9, LatencyMinUs: 212.4, LatencyAvgUs: 240.1, LatencyMaxUs: 391.7,
			},
		}},
		"rfc2889_broadcast_untimed": {{
			testType: "rfc2889_broadcast", criteria: noLoss,
			config: api.TestConfig{RFC2889: &api.RFC2889TestConfig{FrameSize: 512, Duration: 60, Warmup: 2}},
			data: &dp.RFC2889BroadcastResult{
				FrameSize: 512, ThroughputFps: 23496, ThroughputPct: 10, ThroughputMbps: 100, OfferedRatePct: 10,
				MaxForwardingFps: 23510, MaxForwardingOfferedFps: 23510, GeneratorLimited: true,
				FullLoadForwardingFps: 23498, FullLoadOfferedFps: 23498, FramesTx: 1409760, FramesRx: 1409760,
			},
		}},
		"y1564": {{
			testType: "y1564", config: y1564(0), criteria: y1564Criteria(),
			sizes: []sized{size(1518, &dp.Y1564FullResult{Config: y1564Config(), Performance: y1564Perf()})},
		}},
		"y1564_config": {{
			testType: "y1564_config", config: y1564(20), criteria: y1564Criteria(),
			sizes: []sized{size(1518, y1564Missing())},
		}},
		"y1564_eir": {{
			testType: "y1564_config", config: y1564(20), criteria: y1564Criteria(),
			sizes: []sized{size(1518, func() *dp.Y1564ConfigResult {
				result := y1564Config()
				result.Excess = &dp.Y1564RateCheck{
					TargetRateMbps: 120, OfferedRateMbps: 120, ReceivedRateMbps: 119.4, LowestPassingMbps: 99.99,
					HighestPassingMbps: 120, FramesTx: 592885, FramesRx: 589920, FLRPct: 0.5, Rate: met(),
				}
				result.Policing = &dp.Y1564RateCheck{
					TargetRateMbps: 125, OfferedRateMbps: 125, ReceivedRateMbps: 125, LowestPassingMbps: 99.99,
					HighestPassingMbps: 122, FramesTx: 617588, FramesRx: 617588, Rate: missed(),
				}
				return result
			}())},
		}},
		"y1564_perf": {{
			testType: "y1564_perf", config: y1564(0), criteria: y1564Criteria(),
			sizes: []sized{size(1518, func() *dp.Y1564PerfResult {
				result := y1564Perf()
				result.OfferedRateMbps, result.ReceivedRateMbps, result.GeneratorLimited = 93.5, 93.5, true
				result.Limits = allLimits(sentTooLittle())
				return result
			}())},
		}},
		"mef": {{
			testType: "mef", config: y1564(0), criteria: mefCriteria(),
			sizes: []sized{size(1518, func() *dp.MEFFullResult {
				config := mefConfig()
				config.Steps[3].MFDUs, config.Steps[3].Limits.Delay = 12400, missed()
				return &dp.MEFFullResult{Config: config}
			}())},
		}},
		"mef_config": {{
			testType: "mef_config", config: y1564(0), criteria: mefCriteria(), sizes: []sized{size(1518, mefConfig())},
		}},
		"mef_perf": {{
			testType: "mef_perf", config: y1564(0), criteria: mefCriteria(), sizes: []sized{size(1518, mefPerf())},
		}},
		"rfc6349_throughput": {{
			testType: "rfc6349_throughput", config: tcpConfig(), criteria: tcpCriteria(), data: tcpResult(nil),
		}},
		"rfc6349_throughput_small_buffer": {{
			testType: "rfc6349_throughput", config: tcpConfig(), criteria: tcpCriteria(),
			data: tcpResult(func(r *tcptest.Result) {
				r.Downstream.GoodputMbps, r.Downstream.TransferTimeRatio = 24.1, 3.91
				r.Downstream.SendBufferBytes, r.Downstream.SendBufferAtLimit = 131072, true
				r.Downstream.Marks.TransferTimeRatio = modtypes.Unjudged(modtypes.ComputerBehind)
			}),
		}},
		"rfc6349_throughput_fail": {{
			testType: "rfc6349_throughput", config: tcpConfig(), criteria: tcpCriteria(),
			data: tcpResult(func(r *tcptest.Result) {
				r.Upstream.GoodputMbps, r.Upstream.TransferTimeRatio = 24.1, 3.91
				r.Upstream.SendBufferBytes, r.Upstream.SendBufferAtLimit = 131072, true
				r.Upstream.Marks.TransferTimeRatio = modtypes.Unjudged(modtypes.ComputerBehind)
				r.Downstream.EfficiencyPct, r.Downstream.RetransmittedBytes = 98.94, 3860000
				r.Downstream.Marks.Efficiency = missed()
				r.Downstream.BusyPct = 40 // needs no explanation: it was fast enough
			}),
		}},
		"rfc6349_throughput_one_side": {{
			testType: "rfc6349_throughput", config: tcpConfig(), criteria: tcpCriteria(),
			data: tcpResult(func(r *tcptest.Result) { r.Downstream = unmeasuredSender(r.Downstream) }),
		}},
		"rfc6349_throughput_no_data": {{
			testType: "rfc6349_throughput", config: tcpConfig(), criteria: tcpCriteria(),
			data: tcpResult(func(r *tcptest.Result) {
				r.Downstream = unmeasuredSender(r.Downstream)
				r.Downstream.GoodputMbps, r.Downstream.TransferTimeRatio = 0, 0
			}),
		}},
		"rfc6349_throughput_ungraded": {{
			testType: "rfc6349_throughput", config: api.TestConfig{RFC6349: &api.RFC6349TestConfig{}},
			data: tcpResult(func(r *tcptest.Result) {
				r.Limits, r.Upstream.Marks, r.Downstream.Marks = tcptest.Limits{}, tcptest.Marks{}, tcptest.Marks{}
				r.Downstream.GoodputMbps, r.Downstream.TransferTimeRatio, r.Downstream.Note = 94.9, 0.993, "above"
			}),
		}},
		"two_way_throughput": {
			{
				testType: "two_way_throughput",
				config:   twoWayConfig(),
				criteria: twoWayCriteria(),
				data:     twoWayResult(100, nil),
			},
		},
		"two_way_throughput_fail": {{
			testType: "two_way_throughput", config: twoWayConfig(), criteria: twoWayCriteria(),
			data: twoWayResult(63.7, nil),
		}},
		"two_way_throughput_slow_computer": {{
			testType: "two_way_throughput", config: twoWayConfig(), criteria: twoWayCriteria(),
			data: twoWayResult(100, func(trial *twoway.Trial) {
				w := &trial.Ways[twoway.Up]
				w.NotSent, w.Sent = w.Sent/2, w.Sent-w.Sent/2
				w.Received = w.Sent
			}),
		}},
		"two_way_throughput_unconfirmed": {{
			testType: "two_way_throughput", config: twoWayConfig(), criteria: twoWayCriteria(),
			data: twoWayResultIn(5, 100, func(trial *twoway.Trial) {
				if trial.Ways[twoway.Up].Seconds >= twoway.ConfirmSeconds {
					trial.Ways[twoway.Down].Dropped = nil
				}
			}),
		}},
		"two_way_throughput_no_higher_rates": {{
			testType: "two_way_throughput", config: twoWayConfig(), criteria: twoWayCriteria(),
			data: twoWayResult(63.7, func(trial *twoway.Trial) {
				trial.Ways[twoway.Up].Delay.GrowthMs = -0.3
				if trial.Number > 2 {
					trial.Ways[twoway.Down].Dropped = nil
				}
			}),
		}},
		"two_way_throughput_no_lower_rates": {{
			testType: "two_way_throughput", config: twoWayConfig(), criteria: twoWayCriteria(),
			data: twoWayResult(63.7, func(trial *twoway.Trial) {
				if trial.Ways[twoway.Up].Mbps < 100 {
					trial.Ways[twoway.Down].Dropped = nil
				}
			}),
		}},
		"pathcheck_throughput": {{
			testType: "pathcheck_throughput", config: pathConfig(),
			criteria: modtypes.Criteria{
				"targetRateMbps": 100, "minOfTargetPct": 90, "minDeliveryPct": 95, "minRttMs": 0, "maxRttMs": 50,
				"rwndBytes": 262144, "parallelStreams": 1,
			},
			data: &dp.PathThroughputResult{
				Path: path, TargetRateMbps: 100, OfferedRateMbps: 100, DeliveredRateMbps: 71.3, WindowLimitMbps: 169.1,
				FramesTx: 256849, FramesRx: 183134, DeliveryPct: 71.3, LoadedRTTAvgMs: 38.2, RTTRisePct: 208,
				TestDurationMs: 30000,
				Limits:         dp.PathMarks{Rate: missed(), Delivery: missed(), Window: met()},
			},
		}},
		"pathcheck_rtt": {{
			testType: "pathcheck_rtt", config: pathConfig(), criteria: modtypes.Criteria{"minRttMs": 0, "maxRttMs": 50},
			data: &path,
		}},
		"udp_probe": {{
			testType: "udp_probe",
			config:   api.TestConfig{Probe: &api.ProbeTestConfig{FrameSize: 128, Count: 100, IntervalMs: 100}},
			data: &dp.ProbeResult{
				FramesSent: 100, FramesReceived: 99, FramesLost: 1, LossPct: 1, RTTSamples: 98, Untimed: 1,
				RTTMinUs: 812, RTTAvgUs: 940.5, RTTMaxUs: 2210, RTTRangeUs: 1398,
			},
		}},
		"tsn_latency": {{
			testType: "tsn_latency",
			config: api.TestConfig{TSN: &api.TSNTestConfig{
				Duration: 60, Warmup: 2, FrameSize: 128, MaxLatencyNs: 100000, MaxMeanDeviationNs: 5000,
			}},
			criteria: modtypes.Criteria{"maxLatencyNs": 100000, "maxMeanDeviationNs": 5000, "maxLossPct": 0},
			data: &dp.TSNLatencyResult{
				Samples: 25337000, PercentileErrorPct: percentileErrorPct, LatencyMinNs: 18200, LatencyAvgNs: 24610,
				LatencyMaxNs: 131800, Latency99Ns: 38400, Latency999Ns: 61200, MeanDeviationNs: 1350,
				TargetLoadPct: 50, OfferedLoadPct: 50, HostExplains: true, FramesTx: 25337000, FramesRx: 25337000,
				Limits: dp.TSNMarks{
					MaxLatency: modtypes.Unjudged(modtypes.ComputerBehind), MeanDeviation: met(), Loss: met(),
				},
			},
		}},
		"custom_stream": {{
			testType: "custom_stream",
			config: api.TestConfig{TrafficGen: &api.TrafficGenTestConfig{
				FrameSize: 512, RatePct: 10, Duration: 60, Warmup: 2, StreamID: 1,
			}},
			data: &dp.TrafficGenResult{
				PacketsSent: 1409774, PacketsRecv: 1409774, BytesSent: 721804288, ElapsedSec: 60, AchievedPPS: 23496,
				AchievedMbps: 96.24,
			},
		}},
	}
}

func xdpPath() *packetpath.PacketPath {
	path := packetpath.FromFacts(packetpath.Facts{
		Path: packetpath.PathXDP, Attach: packetpath.AttachNative, ZeroCopy: true, Queues: 1,
	}, true)
	return &path
}
