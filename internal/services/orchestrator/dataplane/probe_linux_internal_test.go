//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// The probe sends exactly Count frames, one every IntervalMs (stem#1736), and
// a silent peer is an error, not a measurement of nothing (stem#1731).
func TestProbeSendsConfiguredCountAtInterval(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}

	probe := &ProbeConfig{FrameSize: 128, Count: 10, IntervalMs: 100}
	start := time.Now()
	r, err := master.RunProbeTest(probe)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if r.FramesSent != uint64(probe.Count) || r.FramesReceived != r.FramesSent || r.FramesLost != 0 {
		t.Errorf("sent %d, received %d, lost %d, want %d sent and returned",
			r.FramesSent, r.FramesReceived, r.FramesLost, probe.Count)
	}
	// Count frames, each followed by one interval for its reply.
	want := time.Duration(probe.Count) * time.Duration(probe.IntervalMs) * time.Millisecond
	if elapsed < want || elapsed > want+time.Second {
		t.Errorf("took %v, want %v", elapsed, want)
	}
}

func TestProbeOfASilentPeerIsAnError(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	master := newLinkMaster(t)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}
	r, err := master.RunProbeTest(&ProbeConfig{FrameSize: 128, Count: 3, IntervalMs: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Judge().Verdict; got != modtypes.VerdictError {
		t.Errorf("verdict = %q, want error", got)
	}
}
