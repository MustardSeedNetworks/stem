//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import "testing"

// A limit of zero reaches the dataplane as zero. Read as "use the default", it
// judged a service asked to lose nothing against 0.1 % and passed it (#2494).
func TestZeroLimitsReachTheDataplane(t *testing.T) {
	t.Parallel()
	mef := cMEFConfig(&MEFConfig{})
	if mef.sla.fd_threshold_us != 0 || mef.sla.fdv_threshold_us != 0 || mef.sla.flr_threshold_pct != 0 {
		t.Errorf("MEF limits = %+v, want zero", mef.sla)
	}
	tsn := cTSNConfig(&TSNConfig{})
	if tsn.max_latency_ns != 0 || tsn.max_jitter_ns != 0 || tsn.max_sync_offset_ns != 0 {
		t.Errorf("TSN limits = %d, %d, %d; want zero",
			tsn.max_latency_ns, tsn.max_jitter_ns, tsn.max_sync_offset_ns)
	}
}
