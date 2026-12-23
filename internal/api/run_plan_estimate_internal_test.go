// SPDX-License-Identifier: BUSL-1.1

package api

import "testing"

// The estimate counts the trials each test runs, not the trials setting, which
// most of them do not have (stem#2502). ui/src/forms/rfc2544Estimate.test.ts
// holds the form to the same table.
func TestRFC2544SecondsFollowsWhatEachTestRuns(t *testing.T) {
	config := RFC2544TestConfig{Duration: 10, Warmup: 2, Trials: 3, Resolution: 0.1, StepSize: 10}
	for testType, want := range map[string]int64{
		"rfc2544_throughput":      120, // ten halvings from 100 % to 0.1 %
		"rfc2544_latency":         132,
		"rfc2544_frame_loss":      120, // 100 % down to 10 %
		"rfc2544_back_to_back":    72,
		"rfc2544_system_recovery": 330,
		"rfc2544_reset":           420,
	} {
		if got := rfc2544Seconds(testType, &config); got != want {
			t.Errorf("%s: %d s, want %d", testType, got, want)
		}
	}
}
