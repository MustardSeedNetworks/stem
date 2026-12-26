// SPDX-License-Identifier: BUSL-1.1

package servicetest

import (
	"cmp"
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// TestsAboveCIR reports whether testType is a Y.1564 test that has steps above the
// CIR, which the EIR and policing settings are for.
func TestsAboveCIR(testType string) bool { return modtypes.UsesSetting(testType, "eir") }

// Load is the most testType offers its service. The CIR and the EIR count frame
// bits, so the wire carries more of them the smaller the frames are.
func Load(testType string, cfg *modtypes.TestConfig) modtypes.Load {
	service := (&Executor{}).buildY1564Service(cfg)
	frames := fmt.Sprintf("%d-byte frames", service.FrameSize)
	if cfg.FrameMix != nil {
		frames = "this frame mix"
	}
	load := modtypes.Load{
		Field: "cir", Name: "The CIR", Mbps: service.SLA.CIRMbps,
		WireShare: wireShare(cfg, service.FrameSize), Frames: frames,
		Hint: "Lower the CIR, or use larger frames: each frame also takes 20 bytes of preamble and gap.",
	}
	if highest := highestRateMbps(
		testType,
		service.SLA.CIRMbps,
		service.SLA.EIRMbps,
		service.Policing,
	); highest > load.Mbps {
		load.Field, load.Name, load.Mbps = "eir", "The highest rate this test sends, above the CIR,", highest
		load.Hint = "Lower the EIR or the CIR, turn off the policing check, or use larger frames."
	}
	return load
}

// wireShare is how many bits the wire carries for each bit of a frame.
func wireShare(cfg *modtypes.TestConfig, frameSize uint32) float64 {
	mean := float64(cmp.Or(frameSize, defaultFrameSize))
	if cfg.FrameMix != nil {
		mean = modtypes.FrameMixMean(cfg.FrameMix)
	}
	return (mean + modtypes.WireOverheadBytes) / mean
}

// DefaultCIR is the CIR of a test that names none: less than usual where the link
// carries less.
func DefaultCIR(cfg *modtypes.TestConfig) float64 {
	return cfg.DefaultMbps(defaultCIRMbps, wireShare(cfg, cfg.FrameSize))
}

// highestRateMbps is the most a test offers, as an information rate: the policing
// test's rate (Y.1564 clause 8, C.2) is the highest.
func highestRateMbps(testType string, cir, eir float64, policing bool) float64 {
	const smallEIR, overProfile = 0.2, 1.25
	switch {
	case !TestsAboveCIR(testType):
		return cir
	case !policing:
		return cir + eir
	case eir < smallEIR*cir:
		return overProfile*cir + eir
	default:
		return cir + overProfile*eir
	}
}
