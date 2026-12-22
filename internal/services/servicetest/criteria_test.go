// SPDX-License-Identifier: BUSL-1.1

package servicetest_test

import (
	"maps"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
)

// A result states the limits the operator set, zero included: zero is the
// strictest limit, not a request for the default (#2494).
func TestResultStatesTheCriteriaTheOperatorSet(t *testing.T) {
	params := map[string]any{"fd_threshold_ms": 7.5, "fdv_threshold_ms": 2.0, "flr_threshold_pct": 0.0}
	service := modtypes.Criteria{"maxFdMs": 7.5, "maxFdvMs": 2, "maxFlrPct": 0}
	// MEF names the mean and the 99.9th percentile above the minimum (MEF 48.1).
	mef := modtypes.Criteria{"maxMfdMs": 7.5, "maxFdrMs": 2, "maxFlrPct": 0}
	withAvailability := maps.Clone(mef)
	withAvailability["minAvailabilityPct"] = 99.99

	for testType, want := range map[string]modtypes.Criteria{
		"y1564_config": service, "y1564_perf": service, "y1564": service,
		"mef_config": mef, "mef_perf": withAvailability, "mef": withAvailability,
	} {
		result, err := servicetest.NewExecutorWithDataplane(passingDataplane()).
			Execute(testType, &modtypes.TestConfig{Interface: "eth0", Duration: 1, Params: params})
		if err != nil {
			t.Fatalf("%s: %v", testType, err)
		}
		if !maps.Equal(result.Criteria, want) {
			t.Errorf("%s criteria = %v, want %v", testType, result.Criteria, want)
		}
	}
}
