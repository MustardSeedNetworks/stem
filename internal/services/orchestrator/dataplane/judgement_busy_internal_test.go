// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	noCriteria     = "measured, with no acceptance criteria to judge it against"
	criteriaNotMet = "the service did not meet its acceptance criteria"
	// busyAdvice ends the reason of every run this computer could not drive.
	busyAdvice = "then run the test again"
)

// A run this computer could not drive says nothing about the device, so its
// reason has to tell the operator what to do about the computer.
func TestARunThisComputerLimitedSaysWhatToDo(t *testing.T) {
	limited := map[string]modtypes.Judgement{
		"throughput": (&ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000, GeneratorLimited: true}).Judge(),
		"service":    belowTarget(3.5, 5, catchUpMs, nil),
		"back to back": (&BackToBackResultCLI{
			FramesSent: 10, FramesReceived: 10, GeneratorLimited: true, LineSharePct: 70,
		}).Judge(),
		"recovery": (&RecoveryResultCLI{GeneratorLimited: true}).Judge(),
		"reset":    (&ResetResultCLI{GeneratorLimited: true}).Judge(),
	}
	for name, got := range limited {
		if got.Verdict != modtypes.VerdictInconclusive || !strings.HasSuffix(got.Reason.String(), busyAdvice) {
			t.Errorf("%s: %s: %q, want inconclusive and ending %q", name, got.Verdict, got.Reason.String(), busyAdvice)
		}
	}
}

// A step that stood still needs other advice than one from a slow computer, and says
// when its repeat fell short as well.
func TestAStreamSentTooSlowlySaysWhy(t *testing.T) {
	const at = "this computer sent 9.88 Mbps of the 10 Mbps target"
	first := &FirstAttempt{OfferedRateMbps: 9.8}
	step := func(change func(*Y1564StepResult)) *Y1564ConfigResult {
		r := &Y1564ConfigResult{}
		for i := range r.Steps {
			met := serviceMarks(load{sent: 1}, true, true, true, 1, 0)
			r.Steps[i] = Y1564StepResult{FramesTx: 1, FramesRx: 1, FramesTimed: 1, Limits: met}
		}
		change(&r.Steps[3])
		return r
	}
	short := func(s *Y1564StepResult) {
		s.TargetRateMbps, s.OfferedRateMbps, s.GeneratorLimited = 10, 9.88, true
		s.Limits = serviceMarks(load{sent: 1, short: true}, true, true, true, 1, 0)
	}
	for name, tt := range map[string]struct {
		run    *Y1564ConfigResult
		want   modtypes.Verdict
		reason string
	}{
		"slow": {
			step(short), modtypes.VerdictInconclusive,
			at + "; the service met its limits at that rate, but was not tested at its target. " +
				"This computer may be too busy: close other programs, use larger frames or use a faster computer, " + busyAdvice,
		},
		"stopped, twice": {
			step(func(s *Y1564StepResult) {
				short(s)
				s.HostStallMaxMs, s.FirstAttempt = 31, first
			}), modtypes.VerdictInconclusive,
			at + ", even when the stream was repeated; the service met its limits at that rate, but was not tested " +
				"at its target. Something held Stem up for as long as 31 ms, as another program or hardware " +
				"monitoring can: test for longer, at a lower rate or from another computer",
		},
		"stopped once": {step(func(s *Y1564StepResult) { s.FirstAttempt = first }), modtypes.VerdictPass, ""},
	} {
		if got := tt.run.Judge(); got.Verdict != tt.want || got.Reason.String() != tt.reason {
			t.Errorf("%s: %s: %q, want %s: %q", name, got.Verdict, got.Reason, tt.want, tt.reason)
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
			if tc.want == explained && !strings.HasSuffix(got.Reason.String(), busyAdvice) {
				t.Errorf("reason %q does not say what to do", got.Reason)
			}
		})
	}
}

// A delay test has no pass or fail either, but may have run at less than its load.
func TestADelaySaysWhenLessWasSent(t *testing.T) {
	for name, tc := range map[string]struct {
		rows   LatencyResults
		reason string
	}{
		"all sent": {LatencyResults{{HostMeanNs: 250e3, HostMaxNs: 1e6}}, noCriteria},
		"sent less": {
			LatencyResults{{SentShort: true}, {}},
			"at 1 of the 2 loads this computer sent less than it should, so the delay shown there is at the lower rate it sent",
		},
	} {
		got := tc.rows.Judge()
		if got.Verdict != modtypes.VerdictInconclusive || !strings.HasPrefix(got.Reason.String(), tc.reason) {
			t.Errorf("%s: judged %q %q, want %q", name, got.Verdict, got.Reason, tc.reason)
		}
	}
}

// The loss curve has no pass or fail, but a row this computer spoiled is not the
// device's.
func TestALossCurveSaysWhatThisComputerSpoiled(t *testing.T) {
	short := func(row FrameLossResultCLI) FrameLossResultCLI {
		row.SentShort = true
		return row
	}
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
		"clean":   {FrameLossResults{row(100, 99, 40, 0), row(50, 50, 0, 0)}, noCriteria},
		"spoiled": {FrameLossResults{row(100, 99, 40, 3), row(50, 50, 0, 0)}, "at 1 of the 2 rates this computer could have"},
		// The engine says which rates were short: 99.98 % for a full line is not.
		"full line": {FrameLossResults{row(100, 99.98, 0, 0)}, noCriteria},
		"sent less": {
			FrameLossResults{short(row(100, 99.97, 0, 0)), row(50, 50, 0, 0)}, "at 1 of the 2 rates this computer sent less",
		},
	} {
		got := tc.rows.Judge()
		if got.Verdict != modtypes.VerdictInconclusive || !strings.Contains(got.Reason.String(), tc.reason) {
			t.Errorf("%s: judged %q %q, want %q", name, got.Verdict, got.Reason, tc.reason)
		}
		if tc.reason != noCriteria && !strings.HasSuffix(got.Reason.String(), busyAdvice) {
			t.Errorf("%s: %q does not say what to do", name, got.Reason)
		}
	}
}
