// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// A run this computer could not drive says nothing about the device, so its
// reason has to tell the operator what to do about the computer.
func TestARunThisComputerLimitedSaysWhatToDo(t *testing.T) {
	limited := map[string]modtypes.Judgement{
		"throughput": (&ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000, GeneratorLimited: true}).Judge(),
		"service":    belowTarget(3.5, 5),
		"back to back": (&BackToBackResultCLI{
			FramesSent: 10, FramesReceived: 10, GeneratorLimited: true, LineSharePct: 70,
		}).Judge(),
		"recovery": (&RecoveryResultCLI{GeneratorLimited: true}).Judge(),
		"reset":    (&ResetResultCLI{GeneratorLimited: true}).Judge(),
	}
	for name, got := range limited {
		if got.Verdict != modtypes.VerdictInconclusive || !strings.HasSuffix(got.Reason, adviceBusy) {
			t.Errorf("%s: %s: %q, want inconclusive and ending %q", name, got.Verdict, got.Reason, adviceBusy)
		}
	}
}

// allMarks marks a service that sent and timed everything and met every limit or none.
func allMarks(passed, short, explained bool) ServiceMarks {
	return serviceMarks(load{sent: 10, short: short, explained: explained}, passed, passed, passed, 10, 0)
}

// A limit missed through this computer's own doing is not the service's failure.
// One miss that it does not explain is.
func TestAMissThisComputerExplainsIsInconclusive(t *testing.T) {
	step := func(passed, explained bool) Y1564StepResult {
		return Y1564StepResult{FramesTx: 10, FramesRx: 10, FramesTimed: 10, Limits: allMarks(passed, false, explained)}
	}
	mefStep := func(passed, explained bool) MEFStepResult {
		return MEFStepResult{FramesTx: 10, FramesRx: 10, FramesTimed: 10, Limits: allMarks(passed, false, explained)}
	}
	mef := func(steps ...MEFStepResult) *MEFConfigResult {
		r := &MEFConfigResult{NumSteps: uint32(len(steps))}
		copy(r.Steps[:], steps)
		return r
	}
	met, miss := modtypes.Mark{State: modtypes.Met}, modtypes.Mark{State: modtypes.NotMet}
	behind := modtypes.Unjudged(modtypes.ComputerBehind)
	const explained, service = modtypes.VerdictInconclusive, modtypes.VerdictFail
	steps := func(second, third Y1564StepResult) *Y1564ConfigResult {
		return &Y1564ConfigResult{Steps: [4]Y1564StepResult{step(true, false), second, third, step(true, false)}}
	}
	above := func(excess, policing *Y1564RateCheck) *Y1564ConfigResult {
		r := steps(step(true, false), step(true, false))
		r.Excess, r.Policing = excess, policing
		return r
	}
	for name, tc := range map[string]struct {
		result modtypes.Judged
		want   modtypes.Verdict
	}{
		"Y.1564 step": {steps(step(true, false), step(false, true)), explained},
		"Y.1564, one step explained and one not": {
			steps(step(false, true), step(false, false)), service,
		},
		"EIR": {above(&Y1564RateCheck{Rate: behind}, nil), explained},
		"policing": {
			above(&Y1564RateCheck{Rate: met}, &Y1564RateCheck{Rate: miss}), service,
		},
		"Y.1564 performance":                  {&Y1564PerfResult{FramesTx: 10, FramesRx: 10, Limits: allMarks(false, false, true)}, explained},
		"MEF step":                            {mef(mefStep(true, false), mefStep(false, true)), explained},
		"MEF, one step explained and one not": {mef(mefStep(false, true), mefStep(false, false)), service},
		"MEF performance":                     {&MEFPerfResult{FramesTx: 10, FramesRx: 10, Limits: allMarks(false, false, true)}, explained},
		"TSN latency":                         {&TSNLatencyResult{Samples: 10, Limits: TSNMarks{MaxLatency: behind, MeanDeviation: met, Loss: met}}, explained},
		"path check": {
			&PathThroughputResult{
				Path:   PathRTTResult{FramesTx: 10, RTTSamples: 10, Limits: PathRTTMarks{MinRTT: met, MaxRTT: met}},
				Limits: PathMarks{Rate: behind, Delivery: behind},
			}, explained,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := tc.result.Judge()
			if got.Verdict != tc.want {
				t.Fatalf("judged %q %q, want %q", got.Verdict, got.Reason, tc.want)
			}
			if tc.want == explained && !strings.HasSuffix(got.Reason, adviceBusy) {
				t.Errorf("reason %q does not say what to do", got.Reason)
			}
		})
	}
}

// The loss curve has no pass or fail, but a row this computer spoiled is not the
// device's.
func TestALossCurveSaysWhatThisComputerSpoiled(t *testing.T) {
	row := func(offered, sent, loss, host float64) FrameLossResultCLI {
		return FrameLossResultCLI{
			FramesTx:    10,
			FramesRx:    5,
			OfferedPct:  offered,
			SentPct:     sent,
			LossPct:     loss,
			HostLossPct: host,
		}
	}
	for name, tc := range map[string]struct {
		rows   FrameLossResults
		reason string
	}{
		"clean":     {FrameLossResults{row(100, 99, 40, 0), row(50, 50, 0, 0)}, reasonNoCriteria},
		"spoiled":   {FrameLossResults{row(100, 99, 40, 3), row(50, 50, 0, 0)}, "at 1 of the 2 rates this computer could have"},
		"sent less": {FrameLossResults{row(100, 40, 0, 0), row(50, 40, 0, 0)}, "at 2 of the 2 rates this computer sent less"},
	} {
		got := tc.rows.Judge()
		if got.Verdict != modtypes.VerdictInconclusive || !strings.Contains(got.Reason, tc.reason) {
			t.Errorf("%s: judged %q %q, want %q", name, got.Verdict, got.Reason, tc.reason)
		}
		if name != "clean" && !strings.HasSuffix(got.Reason, adviceBusy) {
			t.Errorf("%s: %q does not say what to do", name, got.Reason)
		}
	}
}
