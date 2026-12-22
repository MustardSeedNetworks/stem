// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"slices"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func (s *Server) planResult(verdict modtypes.Verdict, message string) *TestResultResponse {
	result := &TestResultResponse{
		Status:   s.testStatus,
		TestType: s.runPlan.names(func(step RunPlanStep) string { return step.TestType }),
		Module:   s.runPlan.names(func(step RunPlanStep) string { return step.Module }),
		Verdict:  verdict,
		Message:  message,
		SuiteID:  s.runPlan.ID,
		Steps:    append([]RunPlanStep(nil), s.runPlan.Steps...),
	}
	s.stampRunRecordLocked(result)
	return result
}

// names lists what the plan's steps are called, each once, in plan order.
func (p *runPlan) names(of func(RunPlanStep) string) string {
	var names []string
	for _, step := range p.Steps {
		if name := of(step); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func estimateStepSeconds(step RunPlanStep) *int64 {
	if step.Config == nil || step.Config.RFC2544 == nil {
		return nil
	}
	config := step.Config.RFC2544
	runs := max(1, len(stepFrameRuns(step)))
	seconds := int64((config.Duration + config.Warmup) * config.Trials * runs)
	return &seconds
}
