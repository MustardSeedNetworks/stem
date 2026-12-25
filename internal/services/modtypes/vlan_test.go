// SPDX-License-Identifier: BUSL-1.1

package modtypes_test

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func TestAChangedTagFailsOnlyWhenTheFarEndKeepsTags(t *testing.T) {
	known, unknown := modtypes.VLAN{ID: 100, Priority: 5, KeptByFarEnd: true}, modtypes.VLAN{ID: 100, Priority: 5}
	same := modtypes.TagsSeen{Compared: 10}
	remarked := modtypes.TagsSeen{Compared: 10, Changed: 10, ChangedTo: &modtypes.Tag{ID: 100}}
	removed := modtypes.TagsSeen{Compared: 10, Changed: 4}
	const (
		remarkedReason = "10 of 10 frames sent on VLAN 100 with priority 5 came back on VLAN 100 with priority 0"
		removedReason  = "4 of 10 frames sent on VLAN 100 with priority 5 came back without a VLAN tag"
	)
	met, notMet := modtypes.Mark{State: modtypes.Met}, modtypes.Mark{State: modtypes.NotMet}
	farEnd := modtypes.Unjudged(modtypes.FarEndUnknown)
	ended := func(verdict modtypes.Verdict, reason string) modtypes.Result {
		return modtypes.Result{Verdict: verdict, Reason: reason}
	}
	for name, tc := range map[string]struct {
		before  modtypes.Result
		vlan    modtypes.VLAN
		seen    modtypes.TagsSeen
		verdict modtypes.Verdict
		reason  string
		limit   modtypes.Mark
	}{
		"kept":                    {ended(modtypes.VerdictPass, ""), unknown, same, modtypes.VerdictPass, "", met},
		"kept, no other limit":    {ended(modtypes.VerdictInconclusive, "x"), known, same, modtypes.VerdictInconclusive, "x", met},
		"remarked":                {ended(modtypes.VerdictPass, ""), known, remarked, modtypes.VerdictFail, remarkedReason, notMet},
		"removed":                 {ended(modtypes.VerdictPass, ""), known, removed, modtypes.VerdictFail, removedReason, notMet},
		"removed, no other limit": {ended(modtypes.VerdictInconclusive, "x"), known, removed, modtypes.VerdictFail, removedReason, notMet},
		"remarked, unknown":       {ended(modtypes.VerdictPass, ""), unknown, remarked, modtypes.VerdictInconclusive, remarkedReason, farEnd},
		"failed already":          {ended(modtypes.VerdictFail, "loss"), known, removed, modtypes.VerdictFail, "loss", notMet},
		"error":                   {ended(modtypes.VerdictError, "x"), known, removed, modtypes.VerdictError, "x", notMet},
		"nothing came back": {
			ended(modtypes.VerdictFail, "loss"), known,
			modtypes.TagsSeen{},
			modtypes.VerdictFail, "loss",
			modtypes.Unjudged(modtypes.Unmeasured),
		},
	} {
		t.Run(name, func(t *testing.T) {
			result := &tc.before
			result.WithMarks(&modtypes.TestConfig{VLAN: tc.vlan}, modtypes.MarksSeen{Tags: tc.seen})
			if result.Verdict != tc.verdict || result.Reason != tc.reason {
				t.Errorf("%s: %q, want %s: %q", result.Verdict, result.Reason, tc.verdict, tc.reason)
			}
			if result.VLAN == nil || result.VLAN.Limit != tc.limit {
				t.Errorf("tag %+v, want limit %+v", result.VLAN, tc.limit)
			}
		})
	}
	untagged := &modtypes.Result{Verdict: modtypes.VerdictPass}
	if untagged.WithMarks(&modtypes.TestConfig{}, modtypes.MarksSeen{}); untagged.VLAN != nil {
		t.Errorf("an untagged test has %+v", untagged.VLAN)
	}
}

func TestCombinedTagsAreAsBadAsTheWorst(t *testing.T) {
	sent, back := modtypes.Tag{ID: 100, Priority: 5}, &modtypes.Tag{ID: 100}
	kept := &modtypes.TagResult{Sent: sent, Compared: 10, Limit: modtypes.Mark{State: modtypes.Met}}
	silent := &modtypes.TagResult{Sent: sent, Limit: modtypes.Unjudged(modtypes.Unmeasured)}
	changed := &modtypes.TagResult{
		Sent: sent, Compared: 10, Changed: 3, CameBack: back, Limit: modtypes.Mark{State: modtypes.NotMet},
	}
	got := modtypes.CombineTags(nil, kept, silent, changed, kept)
	if got.Compared != 30 || got.Changed != 3 || got.CameBack != back || got.Limit != changed.Limit ||
		got.Sent != sent {
		t.Errorf("combined %+v", got)
	}
	if got = modtypes.CombineTags(kept, silent); got.Limit != silent.Limit {
		t.Errorf("a size without answers is hidden: %+v", got)
	}
	if modtypes.CombineTags(nil, nil) != nil {
		t.Error("untagged measurements have a tag")
	}
}
