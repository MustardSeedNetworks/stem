//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// FD and FDV need a frame back to be measured (stem#1732). Against a peer that
// answered nothing, a step sent 1170 frames, got none back and still reported
// both delay limits met with every delay at 0.
func TestY1564DelayNeedsAFrameBack(t *testing.T) {
	requireRoot(t)
	t.Run("reflected", func(t *testing.T) { y1564DelayJudged(t, true) })
	t.Run("unanswered", func(t *testing.T) { y1564DelayJudged(t, false) })
}

// y1564DelayJudged runs a Y.1564 performance test over a veth pair whose far
// end reflects or stays silent, and requires the delay criteria to be measured
// exactly when frames came back. Whether they are then met is not asked: the
// reflector shares this computer, and a stall of the far end is the path's.
func y1564DelayJudged(t *testing.T, reflected bool) {
	t.Helper()
	var master *Context
	if reflected {
		master, _ = newReflectedLink(t, 1, false)
	} else {
		addVethPair(t, 1)
		master = newLinkMaster(t)
	}
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}

	results, err := master.RunY1564PerfTest([]*Y1564Service{{
		ServiceID: 1, ServiceName: "delay", FrameSize: 512, Enabled: true,
		SLA: Y1564SLA{CIRMbps: 10, FDThresholdMs: 10, FDVThresholdMs: 5, FLRThresholdPct: 1},
	}}, 1)
	if err != nil {
		t.Fatalf("Y.1564: %v", err)
	}
	res := results[0]
	t.Logf("tx %d, rx %d, delay measured %t, limits %+v",
		res.FramesTx, res.FramesRx, res.DelayMeasured, res.Limits)
	if res.FramesTx == 0 {
		t.Fatal("sent nothing")
	}
	if got := res.FramesRx > 0; got != reflected {
		t.Fatalf("frames back = %t, want %t", got, reflected)
	}
	if res.DelayMeasured != reflected {
		t.Errorf("delay measured %t, want %t", res.DelayMeasured, reflected)
	}
	unmeasured := modtypes.Unjudged(modtypes.Unmeasured)
	for name, limit := range map[string]modtypes.Mark{
		"delay": res.Limits.Delay, "delay variation": res.Limits.DelayVariation,
	} {
		if (limit != unmeasured) != reflected {
			t.Errorf("%s limit %+v", name, limit)
		}
	}
	if lost := (modtypes.Mark{State: modtypes.NotMet}); !reflected && res.Limits.Loss != lost {
		t.Errorf("loss limit %+v, want %+v", res.Limits.Loss, lost)
	}
}
