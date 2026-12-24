// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

// A limit that was really missed fails the run, whichever it is and whatever kept the
// others from being judged.
func TestOneRealMissFailsWhateverElseIsInDoubt(t *testing.T) {
	type marked interface {
		modtypes.Judged
		modtypes.Marked
	}
	step := Y1564StepResult{FramesTx: 10, FramesRx: 10, FramesTimed: 10, GeneratorLimited: true}
	mefStep := MEFStepResult{FramesTx: 10, FramesRx: 10, FramesTimed: 10, GeneratorLimited: true}
	y1564 := &Y1564ConfigResult{
		Steps: [4]Y1564StepResult{step, step, step, step}, Excess: &Y1564RateCheck{}, Policing: &Y1564RateCheck{},
	}
	mef := &MEFConfigResult{NumSteps: 2, Steps: [4]MEFStepResult{mefStep, mefStep}}
	rtt := PathRTTResult{FramesTx: 10, RTTSamples: 10}
	given := modtypes.Unjudged(modtypes.ComputerBehind)
	way := tcptest.Direction{
		GoodputMbps: 10, Marks: tcptest.Marks{TransferTimeRatio: given, Efficiency: given, BufferDelay: given},
	}
	for _, result := range []marked{
		y1564, &Y1564PerfResult{FramesTx: 10, FramesRx: 10, FramesTimed: 10, GeneratorLimited: true},
		mef, &MEFPerfResult{FramesTx: 10, FramesRx: 10, FramesTimed: 10, GeneratorLimited: true},
		&rtt, &PathThroughputResult{Path: rtt, GeneratorLimited: true, Limits: PathMarks{Window: given}},
		&TSNLatencyResult{Samples: 10, FramesTx: 10, FramesRx: 10, GeneratorLimited: true},
		&tcptest.Result{Limits: tcptest.Limits{MaxTransferTimeRatio: 1}, Upstream: way, Downstream: way},
	} {
		marks := result.LimitMarks()
		for _, reason := range []modtypes.MarkReason{modtypes.ComputerBehind, modtypes.SentTooLittle} {
			for i, mark := range marks {
				modtypes.TakeMarks(result, reason)
				*mark = modtypes.Mark{State: modtypes.NotMet}
				if got := result.Judge(); got.Verdict != modtypes.VerdictFail {
					t.Errorf("%T: limit %d of %d missed, the others %s: judged %q %q",
						result, i+1, len(marks), reason, got.Verdict, got.Reason)
				}
			}
		}
	}
}
