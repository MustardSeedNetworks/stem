// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"math"
	"reflect"
	"sync"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// mixRecorder records the size and the mix of every execution.
type mixRecorder struct {
	mu    sync.Mutex
	sizes []uint32
	mixes [][]modtypes.FrameMixEntry
}

func (*mixRecorder) Close() {}

func (r *mixRecorder) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sizes = append(r.sizes, cfg.FrameSize)
	r.mixes = append(r.mixes, cfg.FrameMix)
	return &modtypes.Result{TestType: testType, Verdict: modtypes.VerdictPass}, nil
}

// IMIX and EMIX run once each after the step's fixed sizes, carrying the mix
// to the module, and report as one row labelled with the mix's mean size.
func TestRunPlanMeasuresTheMixAfterTheSizes(t *testing.T) {
	emix := []modtypes.FrameMixEntry{{Size: 128, Weight: 4}, {Size: 512, Weight: 2}, {Size: 1518, Weight: 1}}
	tests := []struct {
		name      string
		testType  string
		config    *TestConfig
		wantSizes []uint32
		wantMix   []modtypes.FrameMixEntry
		wantLabel string
		wantMean  float64
	}{
		{
			name:     "RFC 2544 sizes then IMIX",
			testType: "rfc2544_throughput",
			config: &TestConfig{RFC2544: &RFC2544TestConfig{
				Duration: 1, Trials: 1, FrameSizes: []uint32{64, 1518}, Imix: modtypes.SimpleIMIX(),
			}},
			wantSizes: []uint32{64, 1518, defaultFrameSize},
			wantMix:   modtypes.SimpleIMIX(),
			wantLabel: "IMIX",
			wantMean:  4246.0 / 12,
		},
		{
			name:      "Y.1564 EMIX alone",
			testType:  "y1564_perf",
			config:    &TestConfig{Y1564: &Y1564TestConfig{Emix: emix}},
			wantSizes: []uint32{defaultFrameSize},
			wantMix:   emix,
			wantLabel: "EMIX",
			wantMean:  (4*128 + 2*512 + 1518) / 7.0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &mixRecorder{}
			step := runMixPlan(t, recorder, tc.testType, tc.config)
			checkExecutions(t, recorder, tc.wantSizes, tc.wantMix)

			rows, ok := step.Result.Data.([]frameSizeResult)
			if !ok || len(rows) != len(tc.wantSizes) {
				t.Fatalf("step data = %#v, want %d rows", step.Result.Data, len(tc.wantSizes))
			}
			row := rows[len(rows)-1]
			if row.Mix != tc.wantLabel || row.FrameSize != 0 || math.Abs(row.AvgFrameSize-tc.wantMean) > 1e-9 {
				t.Errorf("mix row = %+v, want %s with frame size 0 and mean %.4f", row, tc.wantLabel, tc.wantMean)
			}
		})
	}
}

// checkExecutions holds the fixed sizes ran without a mix and the last run
// carried wantMix.
func checkExecutions(t *testing.T, recorder *mixRecorder, wantSizes []uint32, wantMix []modtypes.FrameMixEntry) {
	t.Helper()
	if !reflect.DeepEqual(recorder.sizes, wantSizes) {
		t.Errorf("executed sizes = %v, want %v", recorder.sizes, wantSizes)
	}
	last := len(recorder.mixes) - 1
	for i, mix := range recorder.mixes[:last] {
		if mix != nil {
			t.Errorf("fixed-size run %d carried a mix %v", i, mix)
		}
	}
	if !reflect.DeepEqual(recorder.mixes[last], wantMix) {
		t.Errorf("mix run carried %v, want %v", recorder.mixes[last], wantMix)
	}
}

func runMixPlan(t *testing.T, recorder *mixRecorder, testType string, config *TestConfig) RunPlanStep {
	t.Helper()
	s := newTestServer(t)
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return recorder, nil }, true
	}
	plan, err := newRunPlan("", TestStartRequest{
		Peer:  "198.51.100.9",
		Tests: []TestStepRequest{{TestType: testType, Config: config}},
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
	defer s.statsMu.RUnlock()
	return s.runPlan.Steps[0]
}

// The estimate counts the IMIX run as one more execution.
func TestEstimateStepSecondsCountsTheMix(t *testing.T) {
	step := RunPlanStep{
		TestType: "rfc2544_throughput",
		Config: &TestConfig{RFC2544: &RFC2544TestConfig{
			Duration: 10, Warmup: 2, Resolution: 0.1, FrameSizes: []uint32{64, 1518}, Imix: modtypes.SimpleIMIX(),
		}},
	}
	if got := estimateStepSeconds(step); got == nil || *got != 3*120 {
		t.Fatalf("estimate = %v, want %d", got, 3*120)
	}
}

func TestValidateFrameMixes(t *testing.T) {
	tests := []struct {
		name     string
		testType string
		config   *TestConfig
		valid    bool
	}{
		{
			"IMIX on throughput", "rfc2544_throughput",
			&TestConfig{RFC2544: &RFC2544TestConfig{Imix: modtypes.SimpleIMIX()}}, true,
		},
		{
			"IMIX on latency", "rfc2544_latency",
			&TestConfig{RFC2544: &RFC2544TestConfig{Imix: modtypes.SimpleIMIX()}}, true,
		},
		{
			"IMIX on back-to-back", "rfc2544_back_to_back",
			&TestConfig{RFC2544: &RFC2544TestConfig{Imix: modtypes.SimpleIMIX()}}, false,
		},
		{
			"IMIX with a repeated size", "rfc2544_throughput",
			&TestConfig{RFC2544: &RFC2544TestConfig{Imix: []modtypes.FrameMixEntry{
				{Size: 64, Weight: 1}, {Size: 64, Weight: 1},
			}}}, false,
		},
		{
			"EMIX on Y.1564", "y1564",
			&TestConfig{Y1564: &Y1564TestConfig{Emix: []modtypes.FrameMixEntry{{Size: 70, Weight: 1}}}}, true,
		},
		{
			"Simple IMIX as an EMIX", "y1564",
			&TestConfig{Y1564: &Y1564TestConfig{Emix: modtypes.SimpleIMIX()}}, false,
		},
		{
			"EMIX on MEF", "mef",
			&TestConfig{Y1564: &Y1564TestConfig{Emix: []modtypes.FrameMixEntry{{Size: 128, Weight: 1}}}}, false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateFrameSizes(RunPlanStep{TestType: tc.testType, Config: tc.config})
			if tc.valid != (err == nil) {
				t.Fatalf("validateFrameSizes = %v, want valid=%v", err, tc.valid)
			}
		})
	}
}
