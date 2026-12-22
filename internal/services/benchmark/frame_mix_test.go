// SPDX-License-Identifier: BUSL-1.1

package benchmark_test

import (
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Back-to-back, system recovery and reset size their bursts from one frame
// size, so they refuse IMIX before touching the dataplane rather than
// measure a fixed size under the IMIX label.
func TestBurstTestsRefuseIMIX(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)
	for _, testType := range []string{"rfc2544_back_to_back", "rfc2544_system_recovery", "rfc2544_reset", "rfc2544_frame_loss"} {
		_, err := exec.Execute(testType, &modtypes.TestConfig{FrameMix: modtypes.SimpleIMIX()})
		if !errors.Is(err, modtypes.ErrInvalidFrameMix) {
			t.Errorf("Execute(%s) with IMIX = %v, want ErrInvalidFrameMix", testType, err)
		}
	}
}
