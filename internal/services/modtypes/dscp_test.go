// SPDX-License-Identifier: BUSL-1.1

package modtypes_test

import (
	"reflect"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func TestAChangedDSCPValueFailsOnlyWhenTheFarEndKeepsIt(t *testing.T) {
	const most = "7 of 10 frames sent with DSCP 46 came back with another value, most often 0"
	mixed := []modtypes.DSCPCount{{Value: 0, Frames: 5}, {Value: 8, Frames: 2}, {Value: 46, Frames: 3}}
	for name, tc := range map[string]struct {
		dscp    modtypes.DSCP
		seen    []modtypes.DSCPCount
		verdict modtypes.Verdict
		reason  string
		want    *modtypes.DSCPResult
	}{
		"not chosen": {modtypes.DSCP{}, mixed, modtypes.VerdictPass, "", nil},
		"kept": {
			modtypes.DSCP{Chosen: true, Value: 46},
			mixed[2:], modtypes.VerdictPass, "",
			&modtypes.DSCPResult{Sent: 46, Compared: 3, Limit: modtypes.Mark{State: modtypes.Met}},
		},
		"0 is a value too": {
			modtypes.DSCP{Chosen: true},
			[]modtypes.DSCPCount{{Value: 10, Frames: 4}},
			modtypes.VerdictInconclusive,
			"4 of 4 frames sent with DSCP 0 came back with 10",
			&modtypes.DSCPResult{
				Compared: 4, Changed: 4, CameBack: []modtypes.DSCPCount{{Value: 10, Frames: 4}},
				Limit: modtypes.Unjudged(modtypes.FarEndUnknown),
			},
		},
		"changed, known": {
			modtypes.DSCP{Chosen: true, Value: 46, KeptByFarEnd: true},
			mixed, modtypes.VerdictFail, most,
			&modtypes.DSCPResult{
				Sent: 46, Compared: 10, Changed: 7, CameBack: mixed[:2], Limit: modtypes.Mark{State: modtypes.NotMet},
			},
		},
		"nothing came back": {
			modtypes.DSCP{Chosen: true, Value: 46},
			nil, modtypes.VerdictInconclusive,
			"no frame came back whose DSCP value could be compared",
			&modtypes.DSCPResult{Sent: 46, Limit: modtypes.Unjudged(modtypes.Unmeasured)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			result := &modtypes.Result{Verdict: modtypes.VerdictPass}
			result.WithMarks(&modtypes.TestConfig{DSCP: tc.dscp}, modtypes.MarksSeen{DSCP: tc.seen})
			if result.Verdict != tc.verdict || result.Reason != tc.reason {
				t.Errorf("%s: %q, want %s: %q", result.Verdict, result.Reason, tc.verdict, tc.reason)
			}
			if !reflect.DeepEqual(result.DSCP, tc.want) {
				t.Errorf("DSCP %+v, want %+v", result.DSCP, tc.want)
			}
		})
	}
}

func TestCombinedDSCPNamesTheMostFrequentValueOfAll(t *testing.T) {
	met, notMet := modtypes.Mark{State: modtypes.Met}, modtypes.Mark{State: modtypes.NotMet}
	first := &modtypes.DSCPResult{
		Sent: 46, Compared: 10, Changed: 6, Limit: notMet,
		CameBack: []modtypes.DSCPCount{{Value: 0, Frames: 4}, {Value: 8, Frames: 2}},
	}
	second := &modtypes.DSCPResult{
		Sent: 46, Compared: 10, Changed: 3, Limit: notMet, CameBack: []modtypes.DSCPCount{{Value: 8, Frames: 3}},
	}
	want := &modtypes.DSCPResult{
		Sent: 46, Compared: 30, Changed: 9, Limit: notMet,
		CameBack: []modtypes.DSCPCount{{Value: 8, Frames: 5}, {Value: 0, Frames: 4}},
	}
	kept := &modtypes.DSCPResult{Sent: 46, Compared: 10, Limit: met}
	if got := modtypes.CombineDSCP(first, nil, kept, second); !reflect.DeepEqual(got, want) {
		t.Errorf("combined %+v, want %+v", got, want)
	}
	if first.CameBack[0].Frames != 4 {
		t.Error("combining changed one of the results")
	}
	if modtypes.CombineDSCP(nil) != nil {
		t.Error("measurements without a value have one")
	}
}
