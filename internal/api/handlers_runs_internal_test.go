// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Every way a run ends puts it in the history exactly once.
func TestEveryEndedRunIsRecordedOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		drive   func(*testing.T, *Server)
		status  string
		verdict modtypes.Verdict
	}{
		"completed": {drivePassingPlan, statusCompleted, modtypes.VerdictPass},
		"failed":    {driveFailingPlan, statusError, modtypes.VerdictError},
		"reflector": {driveStoppedReflector, statusStopped, ""},
		"unstarted": {driveUnstartableExecutor, statusError, modtypes.VerdictError},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTimingTestServer(t)
			tc.drive(t, s)
			runs := s.runs.List()
			if len(runs) != 1 || runs[0].Status != tc.status || runs[0].Verdict != string(tc.verdict) {
				t.Errorf("history = %+v, want one %s run with verdict %q", runs, tc.status, tc.verdict)
			}
		})
	}
}

// A run cut short by a shutdown keeps the steps that finished, says it was
// stopped, is never a pass, and is on disk before Shutdown returns.
func TestShutdownRecordsTheRunInFlight(t *testing.T) {
	s := newTimingTestServer(t)
	plan, err := newRunPlan("", TestStartRequest{
		Peer:  "198.51.100.9",
		Tests: []TestStepRequest{{TestType: "rfc2544_throughput"}, {TestType: "rfc2544_latency"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := s.beginRunPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	step, _ := s.startPlanStep(runID, 0)
	s.finishPlanStep(runID, 0, stepResponse(step, &modtypes.Result{Verdict: modtypes.VerdictPass}), nil)
	s.startPlanStep(runID, 1)
	if err = s.Shutdown(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openRuns(s.dataDir, s.stateTrust)
	if err != nil {
		t.Fatal(err)
	}
	runs := reopened.List()
	if len(runs) != 1 || runs[0].Status != statusStopped || runs[0].Verdict != string(modtypes.VerdictInconclusive) {
		t.Fatalf("history after shutdown = %+v, want one stopped, inconclusive run", runs)
	}
	steps := s.testResult.Steps
	if steps[0].Status != stepPassed || steps[1].Status != statusCancelled {
		t.Errorf("steps = %s, %s; want passed, cancelled", steps[0].Status, steps[1].Status)
	}
}
