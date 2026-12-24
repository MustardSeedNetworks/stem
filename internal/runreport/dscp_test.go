// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func remarkedRun(t *testing.T, dscp modtypes.DSCPResult, verdict modtypes.Verdict, status string) runstore.Record {
	t.Helper()
	stored := y1564Run(t, y1564Config())
	var response api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &response); err != nil {
		t.Fatal(err)
	}
	step := &response.Steps[0]
	step.Status, step.Result.Verdict, step.Result.DSCP = status, verdict, &dscp
	if verdict == modtypes.VerdictFail {
		step.Result.Error = "the value changed"
	} else if verdict != modtypes.VerdictPass {
		step.Result.Message = "the value changed"
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result, stored.Verdict = encoded, string(verdict)
	return stored
}

// The value is named also when it was not judged.
func TestTheReportSaysWhatBecameOfTheDSCPValue(t *testing.T) {
	t.Parallel()
	mixed := []modtypes.DSCPCount{{Value: 0, Frames: 5}, {Value: 8, Frames: 2}}
	var many []modtypes.DSCPCount
	for i := range uint8(18) {
		many = append(many, modtypes.DSCPCount{Value: 20 + i, Frames: uint64(20 - i)})
	}
	for name, tc := range map[string]struct {
		dscp             modtypes.DSCPResult
		verdict          modtypes.Verdict
		status           string
		english, spanish []string
	}{
		"kept": {
			modtypes.DSCPResult{Sent: 46, Compared: 9, Limit: met()},
			modtypes.VerdictPass, "passed",
			[]string{"46, in the IPv4 header of every test frame", "46 | 46 | 0 of 9 | Pass"},
			[]string{"46, en la cabecera IPv4 de cada trama", "46 | 46 | 0 de 9 | Cumple"},
		},
		"changed": {
			modtypes.DSCPResult{Sent: 46, Compared: 9, Changed: 7, CameBack: mixed, Limit: missed()},
			modtypes.VerdictFail, "failed",
			[]string{"46 | 0\u00a0(5\u00a0frames), 8\u00a0(2\u00a0frames) | 7 of 9 | Fail", "DSCP value 46 changed on 7 of 9 frames", "in either direction"},
			[]string{"46 | 0\u00a0(5\u00a0tramas), 8\u00a0(2\u00a0tramas) | 7 de 9 | No cumple", "valor DSCP 46 cambió en 7 de 9 tramas"},
		},
		"changed to many": {
			modtypes.DSCPResult{Sent: 46, Compared: 200, Changed: 189, CameBack: many, Limit: missed()},
			modtypes.VerdictFail, "failed",
			[]string{"24\u00a0(16\u00a0frames) and 13 more | 189 of 200", "24\u00a0(16\u00a0frames) and 13 more."},
			[]string{"24\u00a0(16\u00a0tramas) y 13 más | 189 de 200"},
		},
		"changed, far end unknown": {
			modtypes.DSCPResult{
				Compared: 9, Changed: 7, CameBack: mixed[1:], Limit: modtypes.Unjudged(modtypes.FarEndUnknown),
			},
			modtypes.VerdictInconclusive, "inconclusive",
			[]string{"0, in the IPv4 header", "7 of 9 | Not judged", "in either direction", "INCONCLUSIVE"},
			[]string{"0, en la cabecera IPv4", "en cualquiera de los dos sentidos"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stored := remarkedRun(t, tc.dscp, tc.verdict, tc.status)
			for language, want := range map[runreport.Language][]string{
				runreport.English: tc.english, runreport.Spanish: tc.spanish,
			} {
				text := written(build(t, stored, language))
				for _, part := range want {
					if !strings.Contains(text, part) {
						t.Errorf("no %q in\n%s", part, text)
					}
				}
			}
		})
	}
}

func TestAPassWithAChangedDSCPValueIsNoReport(t *testing.T) {
	t.Parallel()
	dscp := modtypes.DSCPResult{Sent: 46, Compared: 9, Changed: 9, Limit: missed()}
	_, err := runreport.Build(remarkedRun(t, dscp, modtypes.VerdictPass, "passed"), options(runreport.English))
	if !errors.Is(err, runreport.ErrInconsistent) {
		t.Errorf("error %v, want the record to contradict itself", err)
	}
}
