// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// A reflector that answers nothing says nothing about the service. One that answered
// at some rate and not at another does.
func TestAServiceNobodyAnsweredIsNotJudged(t *testing.T) {
	limits := func(passed bool) ServiceMarks {
		mark := modtypes.Mark{State: modtypes.NotMet}
		if passed {
			mark.State = modtypes.Met
		}
		return ServiceMarks{Loss: mark, Delay: mark, DelayVariation: mark}
	}
	y1564 := func(passed bool, returned ...uint64) *Y1564ConfigResult {
		r := &Y1564ConfigResult{}
		for i := range r.Steps {
			r.Steps[i].FramesTx, r.Steps[i].Limits = 10, limits(passed)
		}
		for i, frames := range returned {
			r.Steps[i].FramesRx = frames
		}
		return r
	}
	mef := func(passed bool, returned ...uint64) *MEFConfigResult {
		r := &MEFConfigResult{NumSteps: uint32(len(returned))}
		for i, frames := range returned {
			r.Steps[i] = MEFStepResult{FramesTx: 10, FramesRx: frames, Limits: limits(passed)}
		}
		return r
	}
	above := y1564(false)
	above.Excess = &Y1564RateCheck{ReceivedRateMbps: 1}
	// Its frames are also explained by a busy computer: it is still nothing measured.
	busy := &Y1564PerfResult{FramesTx: 10, HostExplains: true}
	dead := limits(false)
	dead.Delay, dead.DelayVariation = modtypes.Unjudged(modtypes.Unmeasured), modtypes.Unjudged(modtypes.Unmeasured)

	const silent, service = modtypes.VerdictError, modtypes.VerdictFail
	for name, tc := range map[string]struct {
		result modtypes.Judged
		want   modtypes.Verdict
	}{
		"Y.1564 configuration, none back":        {y1564(false), silent},
		"Y.1564 configuration, one step back":    {y1564(false, 0, 1), service},
		"Y.1564 configuration, back above CIR":   {above, service},
		"Y.1564 performance, none back":          {&Y1564PerfResult{FramesTx: 10}, silent},
		"Y.1564 performance, none back and busy": {busy, silent},
		"Y.1564 performance, one back":           {&Y1564PerfResult{FramesTx: 10, FramesRx: 1, Limits: limits(false)}, service},
		"Y.1564, none back":                      {&Y1564FullResult{y1564(false), &Y1564PerfResult{FramesTx: 10}}, silent},
		"Y.1564, went dead after its first half": {
			&Y1564FullResult{y1564(true, 10, 10, 10, 10), &Y1564PerfResult{FramesTx: 10, Limits: dead}}, service,
		},
		"MEF configuration, none back":     {mef(false, 0, 0, 0, 0), silent},
		"MEF configuration, one step back": {mef(false, 0, 1), service},
		"MEF performance, none back":       {&MEFPerfResult{FramesTx: 10}, silent},
		"MEF performance, one back":        {&MEFPerfResult{FramesTx: 10, FramesRx: 1, Limits: limits(false)}, service},
		"MEF, none back":                   {&MEFFullResult{Config: mef(false, 0, 0)}, silent},
		"MEF, went dead after its first half": {
			&MEFFullResult{mef(true, 10, 10), &MEFPerfResult{FramesTx: 10, Limits: dead}}, service,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := tc.result.Judge()
			if got.Verdict != tc.want {
				t.Errorf("judged %q (%s), want %q", got.Verdict, got.Reason, tc.want)
			}
			if named := strings.Contains(
				got.Reason.String(),
				ErrNoFramesReturned.Error(),
			); named != (tc.want == silent) {
				t.Errorf("reason %q", got.Reason)
			}
		})
	}
}
