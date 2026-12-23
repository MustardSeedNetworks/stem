// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Latency at a load the computer could not reach is not latency at the target: a
// run that met its limits there is not a pass, and one that missed them is still
// a fail.
func TestTSNLatencyBelowItsLoadIsNotAPass(t *testing.T) {
	for _, tc := range []struct {
		name            string
		passed, limited bool
		want            modtypes.Verdict
		reason          string
	}{
		{"loaded, met", true, false, modtypes.VerdictPass, ""},
		{"loaded, missed", false, false, modtypes.VerdictFail, reasonCriteriaNotMet},
		{"not loaded, met", true, true, modtypes.VerdictInconclusive, "sent 12.3% of line rate of the 50% target"},
		{"not loaded, missed", false, true, modtypes.VerdictFail, reasonCriteriaNotMet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mark := load{sent: 10, short: tc.limited}.mark(tc.passed)
			r := TSNLatencyResult{
				Limits:           TSNMarks{MaxLatency: mark, MeanDeviation: mark, Loss: mark},
				Samples:          10,
				GeneratorLimited: tc.limited,
				TargetLoadPct:    50,
				OfferedLoadPct:   12.3,
			}
			got := r.Judge()
			if got.Verdict != tc.want || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("judged %q %q, want %q %q", got.Verdict, got.Reason, tc.want, tc.reason)
			}
		})
	}
}
