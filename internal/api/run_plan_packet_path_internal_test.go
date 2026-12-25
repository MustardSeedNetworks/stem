// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"reflect"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

type pathExecutor struct {
	path  packetpath.PacketPath
	known bool
}

func (*pathExecutor) Close() {}

func (*pathExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	return &modtypes.Result{Verdict: modtypes.VerdictPass}, nil
}

func (e *pathExecutor) PacketPath() (packetpath.PacketPath, bool) { return e.path, e.known }

type pathlessExecutor struct{}

func (pathlessExecutor) Close() {}

func (pathlessExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	return &modtypes.Result{Verdict: modtypes.VerdictPass}, nil
}

// Each step's result records the packet path the test master ran on, so a
// result read later says whether it measured XDP or the AF_PACKET fallback.
func TestRunPlanRecordsTheStepsPacketPath(t *testing.T) {
	xdp := packetpath.FromFacts(packetpath.Facts{
		Path: packetpath.PathXDP, Attach: packetpath.AttachNative, Queues: 1,
	}, true)
	tests := []struct {
		name string
		exec testExecutor
		want *packetpath.PacketPath
	}{
		{"known path", &pathExecutor{path: xdp, known: true}, &xdp},
		{"no run has prepared a path", &pathExecutor{known: false}, nil},
		{"executor without a packet path", pathlessExecutor{}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(t)
			s.executorResolver = func(string) (executorFactory, bool) {
				return func(string) (testExecutor, error) { return tt.exec, nil }, true
			}
			plan, err := newRunPlan("", TestStartRequest{
				Peer:  "198.51.100.9",
				Tests: []TestStepRequest{{TestType: "udp_probe"}},
			})
			if err != nil {
				t.Fatalf("newRunPlan: %v", err)
			}
			runID, beginErr := s.beginRunPlan(plan)
			if beginErr != nil {
				t.Fatalf("beginRunPlan: %v", beginErr)
			}
			s.startRunPlan(runID, "lo", plan.ID, func() {})
			waitForTestStatus(t, s, statusCompleted)

			s.statsMu.RLock()
			result := s.runPlan.Steps[0].Result
			s.statsMu.RUnlock()
			if result == nil {
				t.Fatal("the step has no result")
			}
			if !reflect.DeepEqual(result.PacketPath, tt.want) {
				t.Errorf("packetPath = %+v, want %+v", result.PacketPath, tt.want)
			}
		})
	}
}

// The run's result says when its tests did not all take the same path.
func TestRunPlanSaysWhenPacketPathsDiffer(t *testing.T) {
	path := func(p packetpath.Path) *packetpath.PacketPath {
		s := packetpath.FromFacts(packetpath.Facts{Path: p, Attach: packetpath.AttachNative}, true)
		return &s
	}
	for name, tc := range map[string]struct {
		second *TestResultResponse
		want   bool
	}{
		"the same":     {&TestResultResponse{PacketPath: path(packetpath.PathXDP)}, false},
		"another":      {&TestResultResponse{PacketPath: path(packetpath.PathAFPacket)}, true},
		"not known":    {&TestResultResponse{}, false},
		"it never ran": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t)
			s.runPlan = &runPlan{Steps: []RunPlanStep{
				{TestType: "udp_probe", Result: &TestResultResponse{PacketPath: path(packetpath.PathXDP)}},
				{TestType: "udp_probe", Result: tc.second},
			}}
			if got := s.planResult(modtypes.VerdictPass, "").PacketPathsDiffer; got != tc.want {
				t.Errorf("packetPathsDiffer = %v, want %v", got, tc.want)
			}
		})
	}
}

// An edition without the reflector dataplane says so in the reflector
// statistics; one with it reports a path only while a reflector runs.
func TestReflectorStatsWithoutAReflectorReportsOnlyAMissingDataplane(t *testing.T) {
	s := newTestServer(t)
	got := s.buildFallbackReflectorStats(0).PacketPath
	if reflectorDP.Available() {
		if got != nil {
			t.Errorf("packetPath = %+v, want none while no reflector runs", *got)
		}
		return
	}
	if got == nil || got.FallbackReason == nil || *got.FallbackReason != packetpath.ReasonNotBuilt {
		t.Errorf("packetPath = %+v, want not_built", got)
	}
}
