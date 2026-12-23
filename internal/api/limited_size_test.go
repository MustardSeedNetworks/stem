// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// sizesDataplane answers each frame size of a sweep with its own measurement.
type sizesDataplane struct {
	scriptedDataplane

	throughput []*dp.ThroughputResultCLI
}

func (d *sizesDataplane) RunThroughputTest() (*dp.ThroughputResultCLI, error) {
	next := d.throughput[0]
	d.throughput = d.throughput[1:]
	return next, nil
}

// A size this computer could not drive is inconclusive and keeps the rate it
// reached; the sizes that were measured keep their own verdicts (stem#2549).
func TestALimitedFrameSizeKeepsTheOthers(t *testing.T) {
	dataplane := &sizesDataplane{throughput: []*dp.ThroughputResultCLI{
		{OfferedRatePct: 50, MaxRatePPS: 1_400_000, GeneratorLimited: true},
		{OfferedRatePct: 100, MaxRatePPS: 812_743},
	}}
	s, token, iface := startModuleServer(t, func(string) (api.TestExecutor, error) {
		return benchmark.NewExecutorWithDataplane(dataplane), nil
	})
	runPlanUntil(t, s, token, iface,
		`{"testType":"rfc2544_throughput","config":{"rfc2544":{"duration":1,"frameSizes":[64,1518]}}}`, "completed")

	step := storedResult(t, s, token).Steps[0]
	if step.Result.Verdict != modtypes.VerdictInconclusive {
		t.Errorf("step verdict = %q, want inconclusive", step.Result.Verdict)
	}
	body, err := json.Marshal(step.Result.Data)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		FrameSize uint32
		Verdict   modtypes.Verdict
		Reason    string
		Data      struct{ MaxRatePPS float64 }
	}
	if err = json.Unmarshal(body, &rows); err != nil || len(rows) != 2 {
		t.Fatalf("rows = %s (%v), want one for each size", body, err)
	}
	limited, measured := rows[0], rows[1]
	if limited.Verdict != modtypes.VerdictInconclusive || limited.Data.MaxRatePPS != 1_400_000 ||
		!strings.Contains(
			limited.Reason,
			"everything up to 1400000 frames a second, the most this computer could test it at",
		) {
		t.Errorf("limited size = %+v, want inconclusive with the rate it reached", limited)
	}
	if measured.Verdict != modtypes.VerdictPass || measured.Data.MaxRatePPS != 812_743 {
		t.Errorf("measured size = %+v, want its own pass", measured)
	}
}
