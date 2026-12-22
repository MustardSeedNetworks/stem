// SPDX-License-Identifier: BUSL-1.1

package benchmark

import (
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// DefaultLoadLevelsForTest exposes default load levels for tests.
func DefaultLoadLevelsForTest() []float64 {
	return defaultLoadLevels()
}

// LoadLevelsForTest exposes load level parsing for tests.
func LoadLevelsForTest(exec *Executor, cfg *modtypes.TestConfig) []float64 {
	return exec.getLoadLevels(cfg)
}

// ConfigureContextForTest exposes context configuration for tests.
func ConfigureContextForTest(exec *Executor, cfg *modtypes.TestConfig) error {
	return exec.configureContext(cfg)
}

// DefaultResolutionForTest exposes default resolution.
func DefaultResolutionForTest() float64 {
	return defaultResolution
}

// DefaultAcceptableLossForTest exposes default acceptable loss.
func DefaultAcceptableLossForTest() float64 {
	return defaultAcceptableLoss
}

// DefaultTrialsForTest exposes default trial count.
func DefaultTrialsForTest() uint32 {
	return defaultTrials
}

// BuildDataplaneConfigForTest exposes the config that crosses into the C
// dataplane. Neither Configure implementation can show it to a test: the stub
// discards its argument and the cgo one only builds on Linux.
func BuildDataplaneConfigForTest(cfg *modtypes.TestConfig) *dataplane.Config {
	return buildDataplaneConfig(cfg)
}

// DefaultInitialRatePctForTest exposes the throughput search's starting rate.
func DefaultInitialRatePctForTest() float64 {
	return defaultInitialRatePct
}

// DefaultMaxIterationsForTest exposes the throughput search's iteration cap.
func DefaultMaxIterationsForTest() uint32 {
	return defaultMaxIterations
}
