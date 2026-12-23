// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"testing"
	"time"
)

func TestTheWindowIsTheOneThatHeldTCPBack(t *testing.T) {
	sample := func(window uint32, held time.Duration) tcpInfo {
		return tcpInfo{peerWindow: window, windowLimited: held}
	}
	for name, tt := range map[string]struct {
		samples []tcpInfo
		want    uint32
	}{
		"small at first, large later": {
			[]tcpInfo{sample(16_000, time.Second), sample(4_000_000, time.Second), sample(4_000_000, time.Second)}, 16_000,
		},
		"two that held it back": {
			[]tcpInfo{sample(10_000, 3*time.Second), sample(50_000, 4*time.Second)}, 20_000,
		},
		"none did": {[]tcpInfo{sample(10_000, 0), sample(50_000, 0)}, 50_000},
	} {
		t.Run(name, func(t *testing.T) {
			var h heldWindow
			for _, info := range tt.samples {
				h.add(info)
			}
			if got := h.mean(); got != tt.want {
				t.Errorf("the window was %d bytes, want %d", got, tt.want)
			}
		})
	}
}
