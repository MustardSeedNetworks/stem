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

// taggedRun is a service that met its limits, with what became of its VLAN tag.
func taggedRun(t *testing.T, tag modtypes.TagResult, verdict modtypes.Verdict, status, reason string) runstore.Record {
	t.Helper()
	stored := y1564Run(t, y1564Config())
	var response api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &response); err != nil {
		t.Fatal(err)
	}
	step := &response.Steps[0]
	step.Status, step.Result.Verdict, step.Result.VLAN = status, verdict, &tag
	if verdict == modtypes.VerdictFail {
		step.Result.Error = reason
	} else {
		step.Result.Message = reason
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result, stored.Verdict = encoded, string(verdict)
	return stored
}

func TestTheReportSaysWhatBecameOfTheVLANTag(t *testing.T) {
	t.Parallel()
	sent, back := modtypes.Tag{ID: 100, Priority: 5}, &modtypes.Tag{ID: 100}
	for name, tc := range map[string]struct {
		tag              modtypes.TagResult
		verdict          modtypes.Verdict
		status           string
		english, spanish []string
	}{
		"kept": {
			modtypes.TagResult{Sent: sent, Compared: 9, Limit: met()},
			modtypes.VerdictPass, "passed",
			[]string{"VLAN 100, priority 5 | VLAN 100, priority 5 | 0 of 9 | Pass", "count the 4 bytes"},
			[]string{"VLAN 100, prioridad 5 | VLAN 100, prioridad 5 | 0 de 9 | Cumple"},
		},
		"removed": {
			modtypes.TagResult{Sent: sent, Compared: 9, Changed: 4, Limit: missed()},
			modtypes.VerdictFail, "failed",
			[]string{"| no tag | 4 of 9 | Fail", "The VLAN tag changed on 4 of 9 frames, which came back with no tag."},
			[]string{"| ninguna etiqueta | 4 de 9 | No cumple", "La etiqueta VLAN cambió en 4 de 9 tramas"},
		},
		"changed by nobody knows whom": {
			modtypes.TagResult{
				Sent: sent, Compared: 9, Changed: 9, CameBack: back, Limit: modtypes.Unjudged(modtypes.FarEndUnknown),
			},
			modtypes.VerdictInconclusive, "inconclusive",
			[]string{"VLAN 100, priority 0 | 9 of 9 | Not judged", "not held against the path", "INCONCLUSIVE"},
			[]string{"| 9 de 9 | No evaluado", "no se atribuye a la ruta"},
		},
		"back with a second tag": {
			modtypes.TagResult{
				Sent: sent, Compared: 9, Changed: 9, CameBack: &modtypes.Tag{ID: 5, Service: true}, CameBackInner: &sent,
				Limit: modtypes.Unjudged(modtypes.FarEndUnknown),
			},
			modtypes.VerdictInconclusive, "inconclusive",
			[]string{"two tags: service VLAN 5, priority 0, then VLAN 100, priority 5 | 9 of 9 | Not judged"},
			[]string{"dos etiquetas: VLAN de servicio 5, prioridad 0, luego VLAN 100, prioridad 5 | 9 de 9"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stored := taggedRun(t, tc.tag, tc.verdict, tc.status, "the tag changed")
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

func TestAPassWithAChangedTagIsNoReport(t *testing.T) {
	t.Parallel()
	tag := modtypes.TagResult{Sent: modtypes.Tag{ID: 100}, Compared: 9, Changed: 9, Limit: missed()}
	_, err := runreport.Build(
		taggedRun(t, tag, modtypes.VerdictPass, "passed", ""), options(runreport.English))
	if !errors.Is(err, runreport.ErrInconsistent) {
		t.Errorf("error %v, want the record to contradict itself", err)
	}
}
