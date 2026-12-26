// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"cmp"
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Load is the rate that a TCP test, a two-way test or a path check is asked to reach. The TCP
// test and the path check have none when it is left at 0, which means what the link carries.
func Load(testType string, cfg *modtypes.TestConfig) (modtypes.Load, bool) {
	if testType == TestTCPThroughput {
		return modtypes.Load{
			Field: "bottleneckMbps", Name: "The path's rate", Mbps: BuildTCPConfig(cfg).BottleneckMbps, WireShare: 1,
			Hint: "Enter the rate of the slowest link on the path, or 0 for this one's.",
		}, BuildTCPConfig(cfg).BottleneckMbps > 0
	}
	if testType == TestTwoWay {
		return twoWayLoad(cfg), true
	}
	path := buildPathCheckConfig(cfg)
	return modtypes.Load{
		Field:     "targetRateMbps",
		Name:      "The target rate",
		Mbps:      path.TargetRateMbps,
		WireShare: segmentWireShare(path.MSS, cfg.VLAN.Bytes()),
		Frames:    fmt.Sprintf("%d-byte segments", path.MSS),
		Hint:      "Lower the target, or set 0 for what the link carries. It counts only the segments' data.",
	}, path.TargetRateMbps > 0
}

// segmentWireShare is how many bits the wire carries for each bit of a segment's data,
// with a tag of tagBytes on each frame.
func segmentWireShare(mss, tagBytes uint32) float64 {
	// Ethernet, IPv4 and TCP headers without options, and the FCS.
	const headers = 18 + 40
	return (float64(mss) + headers + float64(tagBytes) + modtypes.WireOverheadBytes) / float64(mss)
}

func segmentSize(cfg *modtypes.TestConfig) uint32 {
	return cmp.Or(modtypes.GetUint32Param(cfg.Params, "mss", 0), defaultPathCheckMSS)
}

// DefaultTargetRate is the target of a path check that names none: less than usual
// where the link carries less.
func DefaultTargetRate(cfg *modtypes.TestConfig) float64 {
	return cfg.DefaultMbps(defaultPathCheckTargetRate, segmentWireShare(segmentSize(cfg), cfg.VLAN.Bytes()))
}

// PathCheckFrameSize is the size of the frames that a path check sends.
func PathCheckFrameSize(cfg *modtypes.TestConfig) float64 {
	mss := buildPathCheckConfig(cfg).MSS
	return float64(mss)*segmentWireShare(mss, cfg.VLAN.Bytes()) - modtypes.WireOverheadBytes
}
