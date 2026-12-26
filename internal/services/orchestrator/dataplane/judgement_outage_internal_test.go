// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// RFC 2544 sets no limit for these three, so none is ever a pass or a fail, and
// each says why when its figure is not the device's (stem#2550).
func TestOutageTestsReportAFigureOrWhyNot(t *testing.T) {
	recovery := func(change func(*RecoveryResultCLI)) *RecoveryResultCLI {
		r := &RecoveryResultCLI{
			ThroughputPct:   80,
			OverloadRatePct: 88,
			WatchSec:        60,
			Trials:          3,
			RecoveryMaxMs:   40,
			ResolutionMs:    4.2,
			FramesSent:      1000,
			FramesReceived:  900,
		}
		change(r)
		return r
	}
	reset := func(change func(*ResetResultCLI)) *ResetResultCLI {
		r := &ResetResultCLI{ThroughputPct: 80, FramesSent: 1000, FramesReceived: 900, ResetSeen: true, Resumed: true}
		change(r)
		return r
	}
	burst := func(change func(*BackToBackResultCLI)) *BackToBackResultCLI {
		r := &BackToBackResultCLI{FramesSent: 1000, FramesReceived: 900}
		change(r)
		return r
	}
	for _, tc := range []struct {
		name   string
		result modtypes.Judged
		want   modtypes.Verdict
		reason string
	}{
		{"burst", burst(func(*BackToBackResultCLI) {}), modtypes.VerdictInconclusive, noCriteria},
		{
			"burst, slow master",
			burst(func(r *BackToBackResultCLI) { r.GeneratorLimited, r.LineSharePct = true, 41.2 }),
			modtypes.VerdictInconclusive, "at 41.2% of line rate",
		},
		{
			"burst, longer ones had a gap",
			burst(func(r *BackToBackResultCLI) { r.LowerBound, r.MeanBurstFrames, r.BurstsResent = true, 935.7, 43 }),
			modtypes.VerdictInconclusive,
			"at least 935 frames; this computer paused during longer bursts",
		},
		{
			"burst, limit hidden by the clocks",
			burst(func(r *BackToBackResultCLI) { r.LowerBound, r.NearLineRate, r.MeanBurstFrames = true, true, 941.7 }),
			modtypes.VerdictInconclusive,
			"at least 941 frames. The device forwards so close to line rate",
		},
		{
			"burst, nothing left by the clocks",
			burst(func(r *BackToBackResultCLI) { r.GeneratorLimited, r.LowerBound, r.NearLineRate = true, true, true }),
			modtypes.VerdictInconclusive,
			"hides the longest burst it returns whole",
		},
		{
			"burst, a loss no full buffer explains",
			burst(func(r *BackToBackResultCLI) { r.EarlyLossFrame, r.MaxBurstFrames, r.LowerBound = 3, 124, true }),
			modtypes.VerdictInconclusive,
			"a burst of 124 frames came back whole, and another one lost its frame number 3",
		},
		{
			"burst, some sent again", burst(func(r *BackToBackResultCLI) { r.BurstsResent = 3 }),
			modtypes.VerdictInconclusive, "bursts sent again because this computer paused during them: 3",
		},
		{
			"burst, silent peer", burst(func(r *BackToBackResultCLI) { r.FramesReceived = 0 }),
			modtypes.VerdictError, ErrNoFramesReturned.Error(),
		},
		{
			"burst, own drops", burst(func(r *BackToBackResultCLI) { r.HostDrops = 7 }),
			modtypes.VerdictInconclusive, "this computer dropped 7",
		},
		{"recovery", recovery(func(*RecoveryResultCLI) {}), modtypes.VerdictInconclusive, noCriteria},
		{
			"recovery, line-rate device",
			recovery(func(r *RecoveryResultCLI) { r.ThroughputPct, r.OverloadRatePct = 100, 100 }),
			modtypes.VerdictInconclusive, "one port cannot overload it",
		},
		{
			"recovery, too short to time", recovery(func(r *RecoveryResultCLI) { r.RecoveryMaxMs = 0 }),
			modtypes.VerdictInconclusive, "recovered within 4.2 ms",
		},
		{
			"recovery, paused in it", recovery(func(r *RecoveryResultCLI) { r.Paused, r.RecoveryMaxMs = true, 0 }),
			modtypes.VerdictInconclusive, "this computer was too slow: it stopped sending while the device recovered",
		},
		{
			"recovery, still losing", recovery(func(r *RecoveryResultCLI) { r.Unrecovered = 2 }),
			modtypes.VerdictInconclusive, "still losing frames 60 seconds after the rate dropped: 2 of 3",
		},
		{
			"recovery, no throughput", recovery(func(r *RecoveryResultCLI) { r.ThroughputPct = 0 }),
			modtypes.VerdictError, ErrThroughputNoPassingRate.Error(),
		},
		{"reset", reset(func(*ResetResultCLI) {}), modtypes.VerdictInconclusive, noCriteria},
		{
			"reset, none seen", reset(func(r *ResetResultCLI) { r.ResetSeen = false }),
			modtypes.VerdictInconclusive, "no reset was seen",
		},
		{
			"reset, no return", reset(func(r *ResetResultCLI) { r.Resumed = false }),
			modtypes.VerdictInconclusive, "had not resumed",
		},
		{
			"reset, slow master", reset(func(r *ResetResultCLI) { r.GeneratorLimited = true }),
			modtypes.VerdictInconclusive, "this computer could not send fast enough",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.result.Judge()
			if got.Verdict != tc.want || !strings.Contains(got.Reason.String(), tc.reason) {
				t.Errorf("judged %q %q, want %q %q", got.Verdict, got.Reason, tc.want, tc.reason)
			}
		})
	}
}
