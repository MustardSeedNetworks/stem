// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Without the time for a trial of the next rates, what the trial before decided stays.
func TestTheEndOfTheTimeTakesNoEarlierVerdictBack(t *testing.T) {
	s := &search{test: Test{Longest: 1}, seconds: ConfirmSeconds, number: 2}
	s.last = judged{slowed: [2]bool{Up: true}, verdict: [2]modtypes.Verdict{modtypes.VerdictFail, modtypes.VerdictPass}}
	if err := s.try(t.Context()); err != nil || s.out.Doubt != NotEnoughTime {
		t.Fatalf("%v, %q; want the time to be over", err, s.out.Doubt)
	}
	if s.last.verdict[Up] != modtypes.VerdictFail {
		t.Errorf("the verdict is now %q", s.last.verdict[Up])
	}
}
