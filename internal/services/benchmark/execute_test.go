// SPDX-License-Identifier: BUSL-1.1

package benchmark_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// fakeDataplane records what the executor asks for and answers with a fixed
// measurement or err.
type fakeDataplane struct {
	benchmark.Dataplane

	err          error
	configureErr error

	ran        string
	loadLevels []float64
	trials     uint32
	frameSize  uint32
	mixSet     bool
	closed     int
}

func (f *fakeDataplane) Configure(*dataplane.Config) error    { return f.configureErr }
func (f *fakeDataplane) SetFrameSize(size uint32)             { f.frameSize = size }
func (f *fakeDataplane) SetFrameMix([]modtypes.FrameMixEntry) { f.mixSet = true }
func (f *fakeDataplane) MarksSeen() modtypes.MarksSeen        { return modtypes.MarksSeen{} }
func (f *fakeDataplane) Close()                               { f.closed++ }

func (f *fakeDataplane) RunThroughputTest() (*dataplane.ThroughputResultCLI, error) {
	f.ran = "rfc2544_throughput"
	return &dataplane.ThroughputResultCLI{MaxRateMbps: 940}, f.err
}

func (f *fakeDataplane) RunLatencyTest(levels []float64) (dataplane.LatencyResults, error) {
	f.ran, f.loadLevels = "rfc2544_latency", levels
	return dataplane.LatencyResults{{LoadPct: 100}}, f.err
}

func (f *fakeDataplane) RunFrameLossTest() (dataplane.FrameLossResults, error) {
	f.ran = "rfc2544_frame_loss"
	return dataplane.FrameLossResults{{FrameSize: 64}}, f.err
}

func (f *fakeDataplane) RunBackToBackTest(trials uint32) (*dataplane.BackToBackResultCLI, error) {
	f.ran, f.trials = "rfc2544_back_to_back", trials
	return &dataplane.BackToBackResultCLI{Trials: trials}, f.err
}

func (f *fakeDataplane) RunSystemRecoveryTest(trials uint32) (*dataplane.RecoveryResultCLI, error) {
	f.ran, f.trials = "rfc2544_system_recovery", trials
	return &dataplane.RecoveryResultCLI{Trials: trials}, f.err
}

func (f *fakeDataplane) RunResetTest() (*dataplane.ResetResultCLI, error) {
	f.ran = "rfc2544_reset"
	return &dataplane.ResetResultCLI{LongestGapMs: 12}, f.err
}

// What the operator set reaches the test, what was not set gets its default, and the
// measurement comes back under the test's own name.
func TestExecuteRunsTheTestItWasAskedFor(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		test   string
		params map[string]any
		levels []float64
		trials uint32
		data   any
	}{
		"throughput": {test: "rfc2544_throughput", data: &dataplane.ThroughputResultCLI{MaxRateMbps: 940}},
		"latency": {
			test: "rfc2544_latency", params: map[string]any{"load_levels": []float64{10, 50}},
			levels: []float64{10, 50}, data: dataplane.LatencyResults{{LoadPct: 100}},
		},
		"latency, no levels": {
			test: "rfc2544_latency", levels: []float64{100}, data: dataplane.LatencyResults{{LoadPct: 100}},
		},
		"latency, levels of the wrong type": {
			test: "rfc2544_latency", params: map[string]any{"load_levels": "invalid"},
			levels: []float64{100}, data: dataplane.LatencyResults{{LoadPct: 100}},
		},
		"frame loss": {test: "rfc2544_frame_loss", data: dataplane.FrameLossResults{{FrameSize: 64}}},
		"back to back, trials as JSON has them": {
			test: "rfc2544_back_to_back", params: map[string]any{"trials": 7.0},
			trials: 7, data: &dataplane.BackToBackResultCLI{Trials: 7},
		},
		"back to back, no trials": {
			test: "rfc2544_back_to_back", trials: 3, data: &dataplane.BackToBackResultCLI{Trials: 3},
		},
		"recovery": {
			test: "rfc2544_system_recovery", params: map[string]any{"trials": 5.0},
			trials: 5, data: &dataplane.RecoveryResultCLI{Trials: 5},
		},
		"reset": {test: "rfc2544_reset", data: &dataplane.ResetResultCLI{LongestGapMs: 12}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeDataplane{}
			result, err := benchmark.NewExecutorWithDataplane(fake).
				Execute(tc.test, &modtypes.TestConfig{FrameSize: 128, Params: tc.params})
			if err != nil {
				t.Fatal(err)
			}
			if fake.ran != tc.test || !reflect.DeepEqual(fake.loadLevels, tc.levels) || fake.trials != tc.trials {
				t.Errorf("ran %s with levels %v and %d trials, want %s, %v, %d",
					fake.ran, fake.loadLevels, fake.trials, tc.test, tc.levels, tc.trials)
			}
			if fake.frameSize != 128 || !fake.mixSet {
				t.Errorf(
					"frame size %d, mix set %t; want 128 and the last run's mix cleared",
					fake.frameSize,
					fake.mixSet,
				)
			}
			if result.TestType != tc.test || result.ModuleName != benchmark.ModuleName {
				t.Errorf("the result is %s of %s, want %s of %s",
					result.TestType, result.ModuleName, tc.test, benchmark.ModuleName)
			}
			if !reflect.DeepEqual(result.Data, tc.data) {
				t.Errorf("data = %+v, want %+v", result.Data, tc.data)
			}
		})
	}
}

// Without a size the dataplane keeps its own.
func TestExecuteLeavesAnUnsetFrameSizeAlone(t *testing.T) {
	t.Parallel()
	fake := &fakeDataplane{frameSize: 1518}
	if _, err := benchmark.NewExecutorWithDataplane(fake).
		Execute("rfc2544_throughput", &modtypes.TestConfig{}); err != nil {
		t.Fatal(err)
	}
	if fake.frameSize != 1518 {
		t.Errorf("frame size = %d, want it left at 1518", fake.frameSize)
	}
}

// A test that could not run is no pass, and its reason comes along.
func TestExecuteReportsWhatWentWrong(t *testing.T) {
	t.Parallel()
	broken := errors.New("the link is down")
	for name, fake := range map[string]*fakeDataplane{
		"configure": {configureErr: broken},
		"run":       {err: broken},
	} {
		for _, test := range []string{
			"rfc2544_throughput", "rfc2544_latency", "rfc2544_frame_loss",
			"rfc2544_back_to_back", "rfc2544_system_recovery", "rfc2544_reset",
		} {
			result, err := benchmark.NewExecutorWithDataplane(fake).Execute(test, &modtypes.TestConfig{})
			if !errors.Is(err, broken) {
				t.Errorf("%s, %s: error = %v, want the cause", name, test, err)
			}
			if result == nil {
				t.Errorf("%s, %s: no result", name, test)
				continue
			}
			if result.Verdict == modtypes.VerdictPass || result.Reason == "" || result.TestType != test {
				t.Errorf(
					"%s, %s: verdict %v, reason %q of %s",
					name,
					test,
					result.Verdict,
					result.Reason,
					result.TestType,
				)
			}
		}
	}
}

func TestExecutorCloseEndsTheDataplane(t *testing.T) {
	t.Parallel()
	fake := &fakeDataplane{}
	benchmark.NewExecutorWithDataplane(fake).Close()
	if fake.closed != 1 {
		t.Errorf("closed %d times, want once", fake.closed)
	}
}
