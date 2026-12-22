// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"fmt"
	"math"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const maxPercent = 100.0

// validateTestSettings refuses a setting the step's test cannot honour, naming
// the field. A setting that was accepted and then ignored would leave the run
// judged on something other than what was asked.
func validateTestSettings(step RunPlanStep) error {
	if step.Config == nil {
		return nil
	}
	if tsn := step.Config.TSN; tsn != nil && isTSNTest(step.TestType) {
		return checkPercent("maxLossPct", "TSN loss limit", tsn.MaxLossPct)
	}
	return nil
}

func checkPercent(field, name string, value float64) error {
	if value >= 0 && value <= maxPercent {
		return nil
	}
	return apierr.Invalid(field,
		fmt.Sprintf("The %s %g%% is outside 0%% to 100%%.", name, value),
		"Choose a percentage from 0 to 100. 0 allows no loss.")
}

// checkCIRFitsTheLine refuses a CIR that the line cannot carry at one of a
// step's frame sizes: the CIR counts frame bits, and each frame also takes a
// preamble and gap (D-STEM-150). A line rate of 0 is unknown.
func checkCIRFitsTheLine(steps []RunPlanStep, lineBps uint64) error {
	const wireOverheadBytes, bitsPerMegabit, hundredths = 20, 1e6, 100
	lineMbps := float64(lineBps) / bitsPerMegabit
	for _, step := range steps {
		if lineBps == 0 || step.Config == nil || step.Config.Y1564 == nil || !IsServiceActivationTest(step.TestType) {
			continue
		}
		cir := step.Config.Y1564.CIR
		for _, run := range stepFrameRuns(step) {
			mean, frames := float64(run.size), fmt.Sprintf("%d-byte frames", run.size)
			if run.mix != nil {
				mean, frames = modtypes.FrameMixMean(run.mix), "this frame mix"
			}
			highest := lineMbps * mean / (mean + wireOverheadBytes)
			if cir <= highest {
				continue
			}
			return apierr.Invalid("cir",
				fmt.Sprintf("A %g Mbps line cannot carry a CIR of %g Mbps with %s.", lineMbps, cir, frames),
				fmt.Sprintf("The highest CIR it carries is %.2f Mbps, because each frame also takes 20 bytes of "+
					"preamble and gap. Lower the CIR, or use larger frames.", math.Floor(highest*hundredths)/hundredths))
		}
	}
	return nil
}
