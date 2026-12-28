// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"math"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// fewestDelayParts is how many parts need frames before their course says anything.
const fewestDelayParts = 5

// DelayOf is by how much the delay grew over a trial's measured part: the line of least squares
// through the means of its parts, with the line's standard error. It is nil with too few parts.
func DelayOf(parts []dataplane.DelayPart) *refsession.DelayGrowth {
	var n, at, mean float64
	for i, part := range parts {
		if part.Frames > 0 {
			n++
			at += float64(i)
			mean += part.MeanMs
		}
	}
	if n < fewestDelayParts {
		return nil
	}
	at, mean = at/n, mean/n
	var apart, rises float64
	for i, part := range parts {
		if part.Frames > 0 {
			beside := float64(i) - at
			apart += beside * beside
			rises += beside * (part.MeanMs - mean)
		}
	}
	slope := rises / apart
	var off float64
	for i, part := range parts {
		if part.Frames > 0 {
			beside := part.MeanMs - mean - slope*(float64(i)-at)
			off += beside * beside
		}
	}
	const fitted = 2 // the line's height and its slope
	whole := float64(len(parts))
	return &refsession.DelayGrowth{GrowthMs: slope * whole, UncertainMs: whole * math.Sqrt(off/(n-fitted)/apart)}
}
