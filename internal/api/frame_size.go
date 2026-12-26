// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"fmt"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// MinExtendedFrameSize is the smallest frame the extended payload formats
// (TSN, TrafficGen, Y.1564 and Y.1731) can carry. They use a 24-byte payload where the
// RFC 2544 measurement format uses 18, so the payload runs to offset 66 and a
// 70-byte frame is the first that holds one once the NIC's four-byte FCS is
// counted (ADR 0008).
//
// The single definition is EXTENDED_MIN_FRAME_SIZE in include/rfc2544.h;
// TestExtendedFrameMinimumMatchesTheHeader fails if the two drift apart.
const MinExtendedFrameSize = 70

// validateFrameSizes rejects a step whose configured frame size is below the
// minimum its payload format needs. Without this the dataplane returns a bare
// -22 from deep inside the trial (stem#1250).
func validateFrameSizes(step RunPlanStep) error {
	if step.Config == nil {
		return nil
	}
	if step.Config.marks(step.TestType).VLANID != 0 {
		return nil // validateTaggedSizes has them.
	}
	var sizes []uint32
	if tsn := step.Config.TSN; tsn != nil {
		sizes = append(sizes, tsn.FrameSize)
	}
	if gen := step.Config.TrafficGen; gen != nil {
		sizes = append(sizes, gen.FrameSize)
	}
	if probe := step.Config.Probe; probe != nil {
		sizes = append(sizes, probe.FrameSize)
	}
	if twoWay := step.Config.TwoWay; twoWay != nil {
		sizes = append(sizes, twoWay.FrameSize)
	}
	if y1564 := step.Config.Y1564; y1564 != nil {
		sizes = append(sizes, y1564.FrameSizes...)
	}
	for _, size := range sizes {
		if err := checkFrameSize(size); err != nil {
			return err
		}
	}
	if err := validateFrameMixes(step); err != nil {
		return unusableMix(err)
	}
	return nil
}

// unusableMix refuses a mix that the page offers for no test.
func unusableMix(err error) error {
	return apierr.Wrap(err, apierr.InvalidInput, "The "+err.Error()+".",
		fmt.Sprintf("Set the frame size to at least %d bytes, or 0 for the test's default.", MinExtendedFrameSize),
	).WithField("frameSize")
}

// validateFrameMixes checks the IMIX and EMIX streams a step carries, for
// the test types that run one. A mix on any other test would be ignored, so
// it is refused rather than measured as something else.
func validateFrameMixes(step RunPlanStep) error {
	if rfc := step.Config.RFC2544; rfc != nil && rfc.Imix != nil {
		if err := checkMixTest(step.TestType, imixLabel); err != nil {
			return err
		}
		if err := modtypes.ValidateFrameMix(rfc.Imix, modtypes.MinFrameMixSize); err != nil {
			return fmt.Errorf("IMIX: %w", err)
		}
	}
	if y1564 := step.Config.Y1564; y1564 != nil && y1564.Emix != nil {
		if err := checkMixTest(step.TestType, emixLabel); err != nil {
			return err
		}
		// Y.1564 frames carry the extended payload, which a 64-byte frame
		// cannot hold, so Simple IMIX is not an EMIX here.
		for _, entry := range y1564.Emix {
			if entry.Size < MinExtendedFrameSize {
				return fmt.Errorf("EMIX frame size %d is below the %d-byte minimum of the Y.1564 "+
					"payload; Simple IMIX's 64-byte frames cannot be used, so give sizes of %d or more",
					entry.Size, MinExtendedFrameSize, MinExtendedFrameSize)
			}
		}
		if err := modtypes.ValidateFrameMix(y1564.Emix, MinExtendedFrameSize); err != nil {
			return fmt.Errorf("EMIX: %w", err)
		}
	}
	return nil
}

// The names of the two kinds of mixed-size streams.
const (
	imixLabel = "IMIX"
	emixLabel = "EMIX"
)

// checkMixTest refuses a mix on a test that cannot send one.
func checkMixTest(testType, label string) error {
	switch {
	case modtypes.SupportsFrameMix(testType):
		return nil
	case label == imixLabel:
		return fmt.Errorf("%s cannot run IMIX: it runs with rfc2544_throughput and rfc2544_latency", testType)
	default:
		return fmt.Errorf("%s cannot run EMIX: it runs with the Y.1564 tests", testType)
	}
}

// checkFrameSize treats 0 as "unset": the module applies its own default,
// which the defaults tests hold at or above the minimum.
func checkFrameSize(size uint32) error {
	if size == 0 || size >= MinExtendedFrameSize {
		return nil
	}
	return refuse(apierr.InvalidInput, i18n.RefusedFrameSizeSmall,
		apierr.Values{"size": size, valueLimit: MinExtendedFrameSize}).WithField("frameSize")
}
