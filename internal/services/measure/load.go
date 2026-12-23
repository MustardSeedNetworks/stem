// SPDX-License-Identifier: BUSL-1.1

package measure

import (
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Load is the rate the probes make, on the wire.
func Load(cfg *modtypes.TestConfig) modtypes.Load {
	const bitsPerByte, perMillisecond = 8, 1e3 // bits per millisecond in one Mbps
	probe := buildProbeConfig(cfg)
	return modtypes.Load{
		Field: "intervalMs",
		Name:  fmt.Sprintf("One %d-byte frame every %d ms", probe.FrameSize, probe.IntervalMs),
		Mbps: float64(
			probe.FrameSize+modtypes.WireOverheadBytes,
		) * bitsPerByte / (float64(probe.IntervalMs) * perMillisecond),
		WireShare: 1,
		Hint:      "Send the frames further apart, or make them smaller.",
	}
}
