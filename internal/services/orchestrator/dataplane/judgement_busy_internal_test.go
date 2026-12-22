// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// A run this computer could not drive says nothing about the device, so its
// reason has to tell the operator what to do about the computer.
func TestARunThisComputerLimitedSaysWhatToDo(t *testing.T) {
	limited := map[string]modtypes.Judgement{
		"throughput": (&ThroughputResultCLI{OfferedRatePct: 50, MaxRatePPS: 1000, GeneratorLimited: true}).Judge(),
		"service":    belowTarget(3.5, 5),
		"back to back": (&BackToBackResultCLI{
			FramesSent: 10, FramesReceived: 10, GeneratorLimited: true, LineSharePct: 70,
		}).Judge(),
		"recovery": (&RecoveryResultCLI{GeneratorLimited: true}).Judge(),
		"reset":    (&ResetResultCLI{GeneratorLimited: true}).Judge(),
	}
	for name, got := range limited {
		if got.Verdict != modtypes.VerdictInconclusive || !strings.HasSuffix(got.Reason, adviceBusy) {
			t.Errorf("%s: %s: %q, want inconclusive and ending %q", name, got.Verdict, got.Reason, adviceBusy)
		}
	}
}
