// SPDX-License-Identifier: BUSL-1.1

package dataplane

import "github.com/MustardSeedNetworks/stem/internal/services/modtypes"

// Results is a zero value of each type a test's result can hold as its data.
func Results() []modtypes.Judged {
	return []modtypes.Judged{
		&ThroughputResultCLI{},
		LatencyResults{},
		FrameLossResults{},
		&BackToBackResultCLI{}, &RecoveryResultCLI{}, &ResetResultCLI{},
		&Y1564ConfigResult{}, &Y1564PerfResult{}, &Y1564FullResult{},
		&MEFConfigResult{}, &MEFPerfResult{}, &MEFFullResult{},
		&RFC2889ForwardingResult{}, &RFC2889BroadcastResult{},
		&PathThroughputResult{}, &PathRTTResult{},
		&TSNLatencyResult{}, &TrafficGenResult{}, &ProbeResult{},
	}
}
