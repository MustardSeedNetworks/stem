// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// RFC 2544 sets no limit for its back-to-back, recovery and reset tests, so none
// of them passes or fails: each reports its figure, or why it has none.

// Judge is inconclusive: the burst is a figure, not a limit.
func (r *BackToBackResultCLI) Judge() modtypes.Judgement {
	switch {
	case r.FramesSent == 0:
		return notMeasured(i18n.NoTrials)
	case r.FramesReceived == 0:
		return notMeasured(i18n.NothingReturned)
	case r.GeneratorLimited && r.NearLineRate:
		return modtypes.Inconclusive(i18n.BurstLostInClocks.Why())
	case r.GeneratorLimited:
		return modtypes.Inconclusive(i18n.BurstAt(r.LineSharePct))
	case r.HostDrops > 0:
		return hostDropped(r.HostDrops)
	case r.EarlyLossFrame > 0:
		return modtypes.Inconclusive(i18n.BurstLostEarly(r.EarlyLossFrame, r.MaxBurstFrames))
	case r.NearLineRate:
		return modtypes.Inconclusive(i18n.BurstHiddenByClocks(r.MeanBurstFrames))
	case r.LowerBound:
		return modtypes.Inconclusive(i18n.BurstAtLeast(r.MeanBurstFrames))
	case r.BurstsResent > 0:
		return modtypes.Inconclusive(i18n.BurstsAgain(r.BurstsResent))
	default:
		return modtypes.Inconclusive(i18n.NoCriteria.Why())
	}
}

// Judge is inconclusive: the recovery time is a figure, not a limit.
func (r *RecoveryResultCLI) Judge() modtypes.Judgement {
	if j, ok := unmeasuredStream(r.ThroughputPct, r.GeneratorLimited, r.FramesReceived, r.HostDrops); ok {
		return j
	}
	switch {
	case r.Paused:
		return modtypes.Inconclusive(i18n.RecoveryPaused.Why())
	case r.Unrecovered > 0:
		return modtypes.Inconclusive(i18n.StillLosing(r.Unrecovered, r.Trials, r.WatchSec))
	case r.OverloadRatePct <= r.ThroughputPct:
		return modtypes.Inconclusive(i18n.NoOverload.Why())
	case r.RecoveryMaxMs == 0:
		return modtypes.Inconclusive(i18n.RecoveredIn(r.ResolutionMs))
	default:
		return modtypes.Inconclusive(i18n.NoCriteria.Why())
	}
}

// Judge is inconclusive: the reset time is a figure, not a limit.
func (r *ResetResultCLI) Judge() modtypes.Judgement {
	if j, ok := unmeasuredStream(r.ThroughputPct, r.GeneratorLimited, r.FramesReceived, r.HostDrops); ok {
		return j
	}
	switch {
	case !r.ResetSeen:
		return modtypes.Inconclusive(i18n.NoReset.Why())
	case !r.Resumed:
		return modtypes.Inconclusive(i18n.NotResumed.Why())
	default:
		return modtypes.Inconclusive(i18n.NoCriteria.Why())
	}
}

// unmeasuredStream is why a test that times a stream at the device's own
// throughput has nothing to say about the device, and false when it has.
func unmeasuredStream(
	throughputPct float64, generatorLimited bool, framesReceived, hostDrops uint64,
) (modtypes.Judgement, bool) {
	switch {
	case generatorLimited:
		return modtypes.Inconclusive(i18n.HostTooSlow.Why()), true
	case throughputPct <= 0:
		return notMeasured(i18n.NoPassingRate), true
	case framesReceived == 0:
		return notMeasured(i18n.NothingReturned), true
	case hostDrops > 0:
		return hostDropped(hostDrops), true
	default:
		return modtypes.Judgement{}, false
	}
}

// hostDropped is a run whose losses may be this computer's own.
func hostDropped(frames uint64) modtypes.Judgement {
	return modtypes.Inconclusive(i18n.DroppedHere(frames))
}
