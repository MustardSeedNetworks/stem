// SPDX-License-Identifier: BUSL-1.1

package twoway_test

import (
	"math"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

func TestTheGrowthOfADelayComesWithItsUncertainty(t *testing.T) {
	course := func(mean func(part int) float64) []dataplane.DelayPart {
		parts := make([]dataplane.DelayPart, 20)
		for i := range parts {
			parts[i] = dataplane.DelayPart{Frames: 10, MeanMs: -7e6 + mean(i)} // two clocks that differ by hours
		}
		return parts
	}
	either := func(i int) float64 { return float64(i%2*2 - 1) }
	for name, tc := range map[string]struct {
		parts             []dataplane.DelayPart
		grows, within     float64
		uncertain, beside float64
	}{
		"steady":           {course(func(int) float64 { return 0 }), 0, 1e-6, 0, 1e-6},
		"a queue fills":    {course(func(i int) float64 { return 5 * float64(i) }), 100, 1e-6, 0, 1e-6},
		"a queue empties":  {course(func(i int) float64 { return -5 * float64(i) }), -100, 1e-6, 0, 1e-6},
		"it only varies":   {course(func(i int) float64 { return 10 * either(i) }), 0, 4, 8, 1},
		"it varies, grows": {course(func(i int) float64 { return 5*float64(i) + 10*either(i) }), 100, 4, 8, 1},
		"it jumps once":    {course(func(i int) float64 { return 50 * float64(i/10) }), 75, 1, 10, 1},
	} {
		got := twoway.DelayOf(tc.parts)
		if got == nil || math.Abs(got.GrowthMs-tc.grows) > tc.within ||
			math.Abs(got.UncertainMs-tc.uncertain) > tc.beside {
			t.Errorf("%s: %+v, want %v ms, uncertain by %v", name, got, tc.grows, tc.uncertain)
		}
	}
}

func TestADelayNeedsFramesInFiveParts(t *testing.T) {
	parts := make([]dataplane.DelayPart, 20)
	for i := range 4 {
		parts[5*i] = dataplane.DelayPart{Frames: 1, MeanMs: float64(5 * i)}
	}
	if got := twoway.DelayOf(parts); got != nil {
		t.Errorf("%+v from four parts", got)
	}
	parts[19] = dataplane.DelayPart{Frames: 1, MeanMs: 19}
	if got := twoway.DelayOf(parts); got == nil || math.Abs(got.GrowthMs-20) > 1e-6 {
		t.Errorf("%+v from five parts, want 20 ms", got)
	}
}
