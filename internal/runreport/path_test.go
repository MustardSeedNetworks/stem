// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"encoding/json"
	"strings"
	"syscall"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

// ranOn is a run of one test on each of the paths.
func ranOn(t *testing.T, paths ...*packetpath.PacketPath) runstore.Record {
	t.Helper()
	stored := y1564Run(t, y1564Config())
	var response api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &response); err != nil {
		t.Fatal(err)
	}
	first := response.Steps[0]
	response.Steps = nil
	for _, path := range paths {
		step, result := first, *first.Result
		result.PacketPath, step.Result = path, &result
		response.Steps = append(response.Steps, step)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result = encoded
	return stored
}

func TestTheReportSaysWhichPathEachTestTook(t *testing.T) {
	t.Parallel()
	fallback := packetpath.FromFacts(packetpath.Facts{
		Path: packetpath.PathAFPacket, FailedStage: packetpath.StageBind, FailedErrno: syscall.ENOMEM,
	}, true)
	const (
		english = "Don't compare their delays or their highest rates"
		spanish = "No compare entre sí sus retardos ni sus tasas máximas"
	)
	for name, tc := range map[string]struct {
		paths  []*packetpath.PacketPath
		want   []string
		differ bool
	}{
		"the same path": {
			[]*packetpath.PacketPath{xdpPath(), xdpPath()},
			[]string{"Packet path in the test computer: XDP (native, zero-copy)\n"},
			false,
		},
		"two paths": {
			[]*packetpath.PacketPath{xdpPath(), &fallback},
			[]string{
				"Packet path in the test computer: XDP (native, zero-copy), AF_PACKET\n",
				"Packet path in the test computer: XDP (native, zero-copy)\n", "Packet path in the test computer: AF_PACKET\n",
			},
			true,
		},
		"no path recorded": {
			[]*packetpath.PacketPath{nil, nil},
			[]string{"Packet path in the test computer: Not recorded\n"},
			false,
		},
		"a test without one": {
			[]*packetpath.PacketPath{xdpPath(), nil},
			[]string{"Packet path in the test computer: XDP (native, zero-copy)\n"},
			false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stored := ranOn(t, tc.paths...)
			text := written(build(t, stored, runreport.English))
			for _, part := range tc.want {
				if !strings.Contains(text, part) {
					t.Errorf("no %q in\n%s", part, text)
				}
			}
			if got := strings.Contains(text, english); got != tc.differ {
				t.Errorf("the English report says the tests cannot be compared: %v, want %v", got, tc.differ)
			}
			if got := strings.Contains(written(build(t, stored, runreport.Spanish)), spanish); got != tc.differ {
				t.Errorf("the Spanish report says the tests cannot be compared: %v, want %v", got, tc.differ)
			}

			c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
			doc, err := runreport.BuildCampaign(c, func(string) (runstore.Record, error) {
				return stored, nil
			}, options(runreport.English))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(written(doc), english); got != tc.differ {
				t.Errorf("the campaign's report says the tests cannot be compared: %v, want %v", got, tc.differ)
			}
		})
	}
}
