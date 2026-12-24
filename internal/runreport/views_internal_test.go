// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"slices"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// A setting in a report reads as if it counted, so only those that the test uses are there.
func TestAReportListsOnlySettingsTheTestUses(t *testing.T) {
	t.Parallel()
	for testType, used := range modtypes.TestSettings() {
		phases := phasesOf(testType)
		if len(phases) == 0 {
			t.Errorf("%s has no report", testType)
		}
		for _, phase := range phases {
			for _, listed := range phase.settings {
				if !slices.Contains(used, listed.name) {
					t.Errorf("the report of %s lists %s, which it does not use", testType, listed.name)
				}
				if listed.name == "warmup" && listed.zero != "" {
					t.Errorf("the report of %s calls a warm-up of 0 %s, and it is none", testType, listed.zero)
				}
			}
		}
	}
}
