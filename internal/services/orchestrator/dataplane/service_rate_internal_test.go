// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// A service that met its limits at less than its CIR was not tested at it; one
// that missed a limit even so has failed (stem#2549).
func TestServiceBelowItsTargetRateIsNotAPass(t *testing.T) {
	for _, tc := range []struct {
		name            string
		passed, limited bool
		want            modtypes.Verdict
	}{
		{"at its rate, met", true, false, modtypes.VerdictPass},
		{"at its rate, missed", false, false, modtypes.VerdictFail},
		{"below its rate, met", true, true, modtypes.VerdictInconclusive},
		{"below its rate, missed", false, true, modtypes.VerdictFail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var y1564Config Y1564ConfigResult
			for i := range y1564Config.Steps {
				y1564Config.Steps[i] = Y1564StepResult{
					FramesTx:    10,
					FramesRx:    10,
					FramesTimed: 10,
					Limits:      allMarks(tc.passed, false, false),
				}
			}
			y1564Config.Steps[3].GeneratorLimited = tc.limited
			y1564Config.Steps[3].Limits = allMarks(tc.passed, tc.limited, false)
			mefConfig := MEFConfigResult{NumSteps: 4}
			for i := range mefConfig.Steps {
				mefConfig.Steps[i] = MEFStepResult{
					FramesTx:    10,
					FramesRx:    10,
					FramesTimed: 10,
					Limits:      allMarks(tc.passed, false, false),
				}
			}
			mefConfig.Steps[3].GeneratorLimited = tc.limited
			mefConfig.Steps[3].Limits = allMarks(tc.passed, tc.limited, false)

			for name, result := range map[string]modtypes.Judged{
				"y1564_config": &y1564Config,
				"y1564_perf": &Y1564PerfResult{
					FramesTx: 10, FramesRx: 10, FramesTimed: 10, GeneratorLimited: tc.limited,
					Limits: allMarks(tc.passed, tc.limited, false),
				},
				"mef_config": &mefConfig,
				"mef_perf": &MEFPerfResult{
					FramesTx: 10, FramesRx: 10, FramesTimed: 10, GeneratorLimited: tc.limited,
					Limits: allMarks(tc.passed, tc.limited, false),
				},
			} {
				if got := result.Judge().Verdict; got != tc.want {
					t.Errorf("%s verdict = %q, want %q", name, got, tc.want)
				}
			}
		})
	}
}

// A search the test master ended by running out of speed says nothing about the
// device's own limit, so it is never a pass.
func TestSearchLimitedByTheMasterIsNotAPass(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result modtypes.Judged
		want   modtypes.Verdict
	}{
		{"throughput found", &ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000}, modtypes.VerdictPass},
		{
			"throughput, master limited",
			&ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000, GeneratorLimited: true}, modtypes.VerdictInconclusive,
		},
		{"no rate without loss", &ThroughputResultCLI{}, modtypes.VerdictFail},
		{
			"forwarding found",
			&RFC2889ForwardingResult{FramesTx: 10, FramesRx: 10, ThroughputFps: 1000}, modtypes.VerdictPass,
		},
		{
			"forwarding, master limited",
			&RFC2889ForwardingResult{FramesTx: 10, FramesRx: 10, ThroughputFps: 1000, GeneratorLimited: true},
			modtypes.VerdictInconclusive,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.result.Judge().Verdict; got != tc.want {
				t.Errorf("verdict = %q, want %q", got, tc.want)
			}
		})
	}
}

// Above its CIR a service can fail two ways, and the reason says which: a policer
// that is missing or too loose lets too much through, one that is too tight, or a
// device that collapses, takes the CIR with it (stem#2547).
func TestY1564ChecksAboveTheCIRSayWhatWentWrong(t *testing.T) {
	steps := [4]Y1564StepResult{}
	for i := range steps {
		steps[i] = Y1564StepResult{FramesTx: 100, FramesRx: 100, FramesTimed: 100, Limits: allMarks(true, false, false)}
	}
	check := func(received float64, passed, limited bool) *Y1564RateCheck {
		return &Y1564RateCheck{
			TargetRateMbps: 12.5, OfferedRateMbps: 11, ReceivedRateMbps: received,
			LowestPassingMbps: 9.9, HighestPassingMbps: 10.2, GeneratorLimited: limited,
			Rate: load{sent: 100, short: limited}.mark(passed),
		}
	}
	for _, tc := range []struct {
		name     string
		policing *Y1564RateCheck
		want     modtypes.Verdict
		reason   string
	}{
		{"in range", check(10, true, false), modtypes.VerdictPass, ""},
		{"not policed", check(12.4, false, false), modtypes.VerdictFail, "let 12.40 through, above the 10.20 Mbps"},
		{"loses its CIR", check(7, false, false), modtypes.VerdictFail, "carried 7.00, less than the 9.90 Mbps"},
		{"not offered", check(10, true, true), modtypes.VerdictInconclusive, "sent 11.00 Mbps of the 12.50"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Y1564ConfigResult{Steps: steps, Policing: tc.policing}
			got := r.Judge()
			if got.Verdict != tc.want || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("judged %q %q, want %q %q", got.Verdict, got.Reason, tc.want, tc.reason)
			}
		})
	}
}
