// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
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
	if link := s.runPlan.Link; link.Mbps > 0 {
		result.LinkSpeed = &link
	}
	result.PacketPathsDiffer = packetpath.Differ(s.runPlan.packetPaths())
	s.stampRunRecordLocked(result)
	return result
}

// packetPaths are the paths of the plan's steps, nil for a step whose path is not known.
func (p *runPlan) packetPaths() []*packetpath.PacketPath {
	paths := make([]*packetpath.PacketPath, len(p.Steps))
	for i, step := range p.Steps {
		if step.Result != nil {
			paths[i] = step.Result.PacketPath
		}
	}
	return paths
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
	runs := int64(max(1, len(stepFrameRuns(step))))
	seconds := rfc2544Seconds(step.TestType, step.Config.RFC2544) * runs
	return &seconds
}

// rfc2544Seconds is about how long one frame size takes, from what each test
// runs: a search halves the load until it is within the resolution, a sweep
// steps it down from line rate to 10 %.
func rfc2544Seconds(testType string, c *RFC2544TestConfig) int64 {
	const (
		defaultResolution, defaultStep, defaultTrials = 0.1, 10.0, 3
		sweepPct, linePct                             = 90.0, 100.0
		// A burst of up to two seconds and its rest, for about eight sizes.
		burstSearchSeconds = 8 * 3
		overloadSeconds    = 60
		resetWaitSeconds   = 300
	)
	trial := int64(c.Duration + c.Warmup)
	search := trial * int64(math.Ceil(math.Log2(linePct/cmp.Or(c.Resolution, defaultResolution))))
	trials := int64(cmp.Or(c.Trials, defaultTrials))
	switch testType {
	case "rfc2544_latency":
		return search + trial
	case "rfc2544_frame_loss":
		return trial * (1 + int64(sweepPct/cmp.Or(c.StepSize, defaultStep)))
	case "rfc2544_back_to_back":
		return trials * burstSearchSeconds
	case "rfc2544_system_recovery":
		return search + trials*(overloadSeconds+int64(c.Duration))
	case "rfc2544_reset":
		return search + resetWaitSeconds
	default:
		return search
	}
}
