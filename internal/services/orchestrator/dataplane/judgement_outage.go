// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// RFC 2544 sets no limit for its back-to-back, recovery and reset tests, so none
// of them passes or fails: each reports its figure, or why it has none.

// Judge is inconclusive: the burst is a figure, not a limit.
func (r *BackToBackResultCLI) Judge() modtypes.Judgement {
	switch {
	case r.FramesSent == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.FramesReceived == 0:
		return notMeasured(ErrNoFramesReturned)
	case r.GeneratorLimited:
		return modtypes.Inconclusive(fmt.Sprintf(
			"this computer sent the burst at %.1f%% of line rate, so it was not back to back and the device's "+
				"longest burst was not found"+adviceBusy, r.LineSharePct))
	case r.HostDrops > 0:
		return hostDropped(r.HostDrops)
	case r.BurstsResent > 0:
		return modtypes.Inconclusive(fmt.Sprintf(
			"%s; this computer paused during %d bursts, which were sent again", reasonNoCriteria, r.BurstsResent))
	default:
		return modtypes.Inconclusive(reasonNoCriteria)
	}
}

// Judge is inconclusive: the recovery time is a figure, not a limit.
func (r *RecoveryResultCLI) Judge() modtypes.Judgement {
	if j, ok := unmeasuredStream(r.ThroughputPct, r.GeneratorLimited, r.FramesReceived, r.HostDrops); ok {
		return j
	}
	switch {
	case r.Unrecovered > 0:
		return modtypes.Inconclusive(fmt.Sprintf(
			"in %d of %d trials the device was still losing frames %d seconds after the rate dropped",
			r.Unrecovered, r.Trials, r.WatchSec))
	case r.OverloadRatePct <= r.ThroughputPct:
		return modtypes.Inconclusive("the device forwards line rate, so one port cannot overload it")
	case r.RecoveryMaxMs == 0:
		return modtypes.Inconclusive(fmt.Sprintf(
			"no frame was lost after the rate dropped, so the device recovered within %.3g ms, the longest time "+
				"between two frames", r.ResolutionMs))
	default:
		return modtypes.Inconclusive(reasonNoCriteria)
	}
}

// Judge is inconclusive: the reset time is a figure, not a limit.
func (r *ResetResultCLI) Judge() modtypes.Judgement {
	if j, ok := unmeasuredStream(r.ThroughputPct, r.GeneratorLimited, r.FramesReceived, r.HostDrops); ok {
		return j
	}
	switch {
	case !r.ResetSeen:
		return modtypes.Inconclusive("no reset was seen: forwarding never stopped for 100 ms or longer")
	case !r.Resumed:
		return modtypes.Inconclusive("the device stopped forwarding and had not resumed when the test ended")
	default:
		return modtypes.Inconclusive(reasonNoCriteria)
	}
}

// unmeasuredStream is why a test that times a stream at the device's own
// throughput has nothing to say about the device, and false when it has.
func unmeasuredStream(
	throughputPct float64, generatorLimited bool, framesReceived, hostDrops uint64,
) (modtypes.Judgement, bool) {
	switch {
	case generatorLimited:
		return modtypes.Inconclusive(
			"this computer could not send fast enough to find or exceed the device's throughput" + adviceBusy,
		), true
	case throughputPct <= 0:
		return modtypes.NotMeasured(ErrThroughputNoPassingRate.Error()), true
	case framesReceived == 0:
		return notMeasured(ErrNoFramesReturned), true
	case hostDrops > 0:
		return hostDropped(hostDrops), true
	default:
		return modtypes.Judgement{}, false
	}
}

// hostDropped is a run whose losses may be this computer's own.
func hostDropped(frames uint64) modtypes.Judgement {
	return modtypes.Inconclusive(fmt.Sprintf(
		"this computer dropped %d returned frames before Stem read them, so the losses are not all the device's",
		frames,
	))
}
