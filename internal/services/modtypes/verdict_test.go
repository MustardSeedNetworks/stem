// SPDX-License-Identifier: BUSL-1.1

package modtypes_test

import (
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func TestOverallVerdictPassesOnlyWhenEveryPartPassed(t *testing.T) {
	t.Parallel()
	const (
		pass         = modtypes.VerdictPass
		fail         = modtypes.VerdictFail
		inconclusive = modtypes.VerdictInconclusive
		failed       = modtypes.VerdictError
	)
	tests := []struct {
		name  string
		parts []modtypes.Verdict
		want  modtypes.Verdict
	}{
		{"nothing ran", nil, inconclusive},
		{"all passed", []modtypes.Verdict{pass, pass}, pass},
		{"one had no criteria", []modtypes.Verdict{pass, inconclusive}, inconclusive},
		{"one failed", []modtypes.Verdict{pass, inconclusive, fail}, fail},
		{"one did not measure", []modtypes.Verdict{fail, failed, pass}, failed},
		{"one has no verdict", []modtypes.Verdict{pass, ""}, failed},
		{"one has an unknown verdict", []modtypes.Verdict{pass, "passed"}, failed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := modtypes.OverallVerdict(tc.parts...); got != tc.want {
				t.Errorf("OverallVerdict(%q) = %q, want %q", tc.parts, got, tc.want)
			}
		})
	}
}

type judged modtypes.Judgement

func (j judged) Judge() modtypes.Judgement { return modtypes.Judgement(j) }

func sameReason(got *modtypes.Result, want modtypes.Judgement) bool {
	if want.Verdict == modtypes.VerdictPass {
		return got.Reason == "" && got.Why == nil
	}
	return got.Reason == want.Reason.String() && got.Why.Code == want.Reason.Code
}

func TestResultsTakeTheirVerdictFromTheMeasurement(t *testing.T) {
	t.Parallel()
	for _, want := range []modtypes.Judgement{
		modtypes.Pass(), modtypes.Fail(i18n.ServiceMissed.Why()), modtypes.Inconclusive(i18n.NoCriteria.Why()),
		modtypes.NotMeasured(i18n.NothingReturned.Why()),
	} {
		got := modtypes.NewResult("tsn", "certify", modtypes.Criteria{"maxJitterNs": 1}, judged(want))
		if got.Verdict != want.Verdict || !sameReason(got, want) || got.Data == nil || len(got.Criteria) != 1 {
			t.Errorf("NewResult(%+v) = %+v", want, got)
		}
	}
	got := modtypes.NewErrorResult("tsn", "certify", errors.New("no socket"))
	if got.Verdict != modtypes.VerdictError || got.Reason != "no socket" {
		t.Errorf("NewErrorResult = %+v", got)
	}
}
