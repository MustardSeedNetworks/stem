// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// A target this computer could not send is not the path's failure, and does not
// hide one: a path that lost too much at the lower rate still fails.
func TestPathCheckBelowItsTargetDoesNotBlameThePath(t *testing.T) {
	for _, tc := range []struct {
		name      string
		delivered bool
		want      modtypes.Verdict
		reason    string
	}{
		{"every other limit met", true, modtypes.VerdictInconclusive, "sent 40.0 Mbps of the 100.0 Mbps target"},
		{"too many frames lost", false, modtypes.VerdictFail, reasonCriteriaNotMet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			met := modtypes.Mark{State: modtypes.Met}
			r := PathThroughputResult{
				Path: PathRTTResult{
					FramesTx:   10,
					RTTSamples: 10,
					Limits:     PathRTTMarks{MinRTT: met, MaxRTT: met},
				},
				TargetRateMbps:   100,
				OfferedRateMbps:  40,
				GeneratorLimited: true,
				Limits: PathMarks{
					Rate: modtypes.Unjudged(modtypes.SentTooLittle), Window: met,
					Delivery: load{sent: 10, short: true}.mark(tc.delivered),
				},
			}
			got := r.Judge()
			if got.Verdict != tc.want || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("judged %q %q, want %q %q", got.Verdict, got.Reason, tc.want, tc.reason)
			}
		})
	}
}
