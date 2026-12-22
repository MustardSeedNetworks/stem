// SPDX-License-Identifier: BUSL-1.1

package api

import "github.com/MustardSeedNetworks/stem/internal/services/modtypes"

// ModuleConfigsForTest is every config the run plan hands step's module: one
// for each size and mix it measures. The error is what the API answers with.
func ModuleConfigsForTest(step TestStepRequest) ([]*modtypes.TestConfig, error) {
	plan, err := newRunPlan("settings", TestStartRequest{Peer: "192.0.2.1", Tests: []TestStepRequest{step}})
	if err != nil {
		return nil, err
	}
	planned := plan.Steps[0]
	if err = validateTestSettings(planned); err != nil {
		return nil, err
	}
	runs := stepFrameRuns(planned)
	if len(runs) == 0 {
		runs = []frameRun{{}}
	}
	configs := make([]*modtypes.TestConfig, len(runs))
	for i, run := range runs {
		configs[i] = plan.moduleConfig("eth0", planned, run)
	}
	return configs, nil
}
