// SPDX-License-Identifier: BUSL-1.1

package trafficgen

import (
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Load is the stream's rate on the wire.
func Load(cfg *modtypes.TestConfig) modtypes.Load {
	const percent, bitsPerMegabit = 100, 1e6
	ratePct := buildTrafficGenConfig(cfg).RatePct
	return modtypes.Load{
		Field: "ratePct", Name: fmt.Sprintf("A rate of %g %%", ratePct),
		Mbps: ratePct / percent * float64(cfg.LinkBps) / bitsPerMegabit, WireShare: 1,
		Hint: "Choose at most 100 % of the link's speed.",
	}
}
