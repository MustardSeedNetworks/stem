// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"net"
	"testing"
)

type step struct {
	iface  *net.Interface
	err    error
	reopen bool
}

func TestLinkWatchReopensOnlyWhenTheInterfaceReturnsWithANewIndex(t *testing.T) {
	missing := errors.New("no such network interface")
	address := net.HardwareAddr{2, 0, 0, 0, 0, 1}
	up := func(index int) *net.Interface {
		return &net.Interface{Index: index, Flags: net.FlagUp, HardwareAddr: address}
	}
	moved := &net.Interface{Index: 7, Flags: net.FlagUp, HardwareAddr: net.HardwareAddr{2, 0, 0, 0, 0, 2}}
	down := func(index int) *net.Interface { return &net.Interface{Index: index, HardwareAddr: address} }

	tests := []struct {
		name  string
		steps []step
	}{
		{"steady link", []step{{up(7), nil, false}, {up(7), nil, false}}},
		{"admin down and up keeps the index and heals by itself", []step{{down(7), nil, false}, {up(7), nil, false}}},
		{"removed then re-created", []step{{nil, missing, false}, {nil, missing, false}, {up(9), nil, true}}},
		{"another address on the same interface", []step{{up(7), nil, false}, {moved, nil, true}}},
		{"re-created but still down waits for up", []step{
			{nil, missing, false}, {down(9), nil, false}, {up(9), nil, true},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &linkWatch{name: "eth1", index: 7, address: address}
			for i, st := range tt.steps {
				if got := w.observe(st.iface, st.err); got != st.reopen {
					t.Fatalf("step %d: observe() = %v, want %v", i, got, st.reopen)
				}
			}
		})
	}
}

func TestLinkWatchStopsReopeningOnceReopened(t *testing.T) {
	w := &linkWatch{name: "eth1", index: 7}
	if !w.observe(&net.Interface{Index: 9, Flags: net.FlagUp}, nil) {
		t.Fatal("observe() = false for a re-created interface")
	}
	w.reopened(&net.Interface{Index: 9, Flags: net.FlagUp})
	if w.observe(&net.Interface{Index: 9, Flags: net.FlagUp}, nil) {
		t.Fatal("observe() = true after reopening on that index")
	}
}

func TestStatsAddCarriesCountersAndMergesLatency(t *testing.T) {
	first := Stats{
		PacketsReceived: 10, PacketsReflected: 9, SigProbeOT: 9, InterfaceReopens: 1,
		LatencyMin: 2, LatencyAvg: 4, LatencyMax: 8, LatencyCount: 10,
	}
	second := Stats{
		PacketsReceived: 5, PacketsReflected: 5, SigProbeOT: 5,
		LatencyMin: 1, LatencyAvg: 10, LatencyMax: 6, LatencyCount: 30,
	}
	want := Stats{
		PacketsReceived: 15, PacketsReflected: 14, SigProbeOT: 14, InterfaceReopens: 1,
		LatencyMin: 1, LatencyAvg: 8.5, LatencyMax: 8, LatencyCount: 40,
	}

	if got := first.add(second); got != want {
		t.Fatalf("add() = %+v, want %+v", got, want)
	}
	if got := (Stats{}).add(second); got != second {
		t.Fatalf("add() onto empty = %+v, want %+v", got, second)
	}
	if got := first.add(Stats{}); got != first {
		t.Fatalf("add(empty) = %+v, want %+v", got, first)
	}
}
