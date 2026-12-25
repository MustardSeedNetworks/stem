// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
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

// A changed mark fails a test only when the reflector says that it returns that mark as it
// came: each of the two for itself.
func TestAChangedMarkFailsOnlyWhereTheReflectorKeepsIt(t *testing.T) {
	const plan = `{"testType":"%s","config":{"%s":{%s"vlanId":100,"vlanPriority":5,"vlanSource":"192.0.2.77","dscp":46}}}`
	changed := modtypes.MarksSeen{
		Tags: modtypes.TagsSeen{Compared: 5, Changed: 5, ChangedTo: &modtypes.Tag{ID: 100}},
		DSCP: []modtypes.DSCPCount{{Value: 0, Frames: 5}},
	}
	notMet, unknown := modtypes.Mark{State: modtypes.NotMet}, modtypes.Unjudged(modtypes.FarEndUnknown)
	for name, tc := range map[string]struct {
		keepsTags, keepsDSCP bool
		verdict              modtypes.Verdict
		tag, dscp            modtypes.Mark
	}{
		"keeps both":     {true, true, modtypes.VerdictFail, notMet, notMet},
		"on a VLAN port": {false, true, modtypes.VerdictFail, unknown, notMet},
		"does not say":   {false, false, modtypes.VerdictInconclusive, unknown, unknown},
	} {
		for _, step := range [][3]string{
			{"rfc2544_throughput", "rfc2544", `"frameSizes":[128,256],`}, {"tsn_latency", "tsn", `"frameSize":128,`},
		} {
			t.Run(name+"/"+step[0], func(t *testing.T) {
				s, token, iface := startModuleServer(t, func(module string) (api.TestExecutor, error) {
					measured := verdictCases()[step[0]].passed
					return (&scriptedDataplane{measurement: measured, marks: changed}).executor(module)
				})
				api.PairPeerForTest(t, s, "192.0.2.1")
				s.ReflectorSaysForTest(refsession.State{
					Running: true, LinkMbps: 1e5, KeepsTags: tc.keepsTags, KeepsDSCP: tc.keepsDSCP,
				})
				status := "completed"
				if tc.verdict == modtypes.VerdictFail {
					status = "error"
				}
				runPlanUntil(t, s, token, iface, fmt.Sprintf(plan, step[0], step[1], step[2]), status)
				stored := storedResult(t, s, token)
				result := stored.Steps[0].Result
				if stored.Verdict != tc.verdict || result.VLAN.Limit != tc.tag || result.DSCP.Limit != tc.dscp {
					t.Errorf("%s, tag %+v, DSCP %+v; want %s, %+v, %+v",
						stored.Verdict, result.VLAN.Limit, result.DSCP.Limit, tc.verdict, tc.tag, tc.dscp)
				}
			})
		}
	}
}

// A paired device on a VLAN is refused before the start without this computer's own
// interface there. One that is not paired is tested with just an address.
func TestAPairedDeviceOnAVLANNeedsAnInterfaceThere(t *testing.T) {
	const step = `{"testType":"tsn_latency","config":{"tsn":{"frameSize":128,"vlanId":100,"vlanSource":"192.0.2.77"}}}`
	dataplane := &scriptedDataplane{measurement: verdictCases()["tsn_latency"].passed}
	s, token, iface := startModuleServer(t, dataplane.executor)
	runPlanUntil(t, s, token, iface, step, "completed")
	dataplane.given = nil

	api.PairPeerForTest(t, s, "192.0.2.1")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/test/start", strings.NewReader(
		`{"peer":"192.0.2.1","interface":"`+iface+`","tests":[`+step+`]}`))
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"field":"vlanId"`) {
		t.Errorf("paired: %d %s", w.Code, w.Body)
	}
	if len(dataplane.given) != 0 {
		t.Errorf("SECURITY: the dataplane was given %+v", dataplane.given)
	}
}
