// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// The stored run names the value that was sent, also when nothing was judged, and counts
// what came back over every frame size.
func TestARunStoresWhatBecameOfTheDSCPValue(t *testing.T) {
	const plan = `{"testType":"rfc2544_throughput","config":{"rfc2544":{"frameSizes":[128,256]%s}}}`
	var dataplane *scriptedDataplane
	s, token, iface := startModuleServer(t, func(module string) (api.TestExecutor, error) {
		return dataplane.executor(module)
	})
	api.PairPeerForTest(t, s, "192.0.2.1")

	for name, tc := range map[string]struct {
		setting string
		seen    []modtypes.DSCPCount
		verdict modtypes.Verdict
		sent    modtypes.DSCP
		want    *modtypes.DSCPResult
	}{
		"no choice": {
			seen: []modtypes.DSCPCount{{Value: 8, Frames: 5}}, verdict: modtypes.VerdictPass,
		},
		"kept": {
			setting: `,"dscp":0`, seen: []modtypes.DSCPCount{{Value: 0, Frames: 5}},
			verdict: modtypes.VerdictPass, sent: modtypes.DSCP{Chosen: true},
			want: &modtypes.DSCPResult{Compared: 10, Limit: modtypes.Mark{State: modtypes.Met}},
		},
		"changed": {
			setting: `,"dscp":46`,
			seen:    []modtypes.DSCPCount{{Value: 8, Frames: 1}, {Value: 0, Frames: 3}, {Value: 46, Frames: 1}},
			verdict: modtypes.VerdictInconclusive, sent: modtypes.DSCP{Chosen: true, Value: 46},
			want: &modtypes.DSCPResult{
				Sent: 46, Compared: 10, Changed: 8,
				CameBack: []modtypes.DSCPCount{{Value: 0, Frames: 6}, {Value: 8, Frames: 2}},
				Limit:    modtypes.Unjudged(modtypes.FarEndUnknown),
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dataplane = &scriptedDataplane{
				measurement: verdictCases()["rfc2544_throughput"].passed, marks: modtypes.MarksSeen{DSCP: tc.seen},
			}
			runPlanUntil(t, s, token, iface, fmt.Sprintf(plan, tc.setting), "completed")
			stored := storedResult(t, s, token)
			if stored.Verdict != tc.verdict {
				t.Errorf("verdict %q, want %q", stored.Verdict, tc.verdict)
			}
			if got := stored.Steps[0].Result.DSCP; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("stored %+v, want %+v", got, tc.want)
			}
			for _, given := range dataplane.given {
				if cfg, ok := given.(dp.Config); ok && cfg.DSCP != tc.sent {
					t.Errorf("the dataplane was given %+v, want %+v", cfg.DSCP, tc.sent)
				}
			}
		})
	}
}
