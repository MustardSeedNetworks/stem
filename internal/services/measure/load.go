// SPDX-License-Identifier: BUSL-1.1

package measure

import (
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Load is the rate the probes make, on the wire.
func Load(cfg *modtypes.TestConfig) modtypes.Load {
	const bitsPerByte, perMillisecond = 8, 1e3 // bits per millisecond in one Mbps
	probe := buildProbeConfig(cfg)
	return modtypes.Load{
		Field: "intervalMs",
		Mbps: float64(
			probe.FrameSize+modtypes.WireOverheadBytes,
		) * bitsPerByte / (float64(probe.IntervalMs) * perMillisecond),
		WireShare: 1,
		Values:    map[string]any{"size": probe.FrameSize, "interval": probe.IntervalMs},
	}
}
