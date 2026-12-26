// SPDX-License-Identifier: BUSL-1.1

package benchmark_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/benchmark"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// TestGetLoadLevels tests the getLoadLevels helper function.
func TestGetLoadLevels(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	tests := []struct {
		name     string
		cfg      *modtypes.TestConfig
		expected []float64
	}{
		{
			name:     "nil params returns defaults",
			cfg:      &modtypes.TestConfig{Interface: "", FrameSize: 0, Duration: 0, Params: nil},
			expected: benchmark.DefaultLoadLevelsForTest(),
		},
		{
			name:     "empty params returns defaults",
			cfg:      &modtypes.TestConfig{Interface: "", FrameSize: 0, Duration: 0, Params: map[string]any{}},
			expected: benchmark.DefaultLoadLevelsForTest(),
		},
		{
			name: "custom load levels",
			cfg: &modtypes.TestConfig{
				Interface: "",
				FrameSize: 0,
				Duration:  0,
				Params: map[string]any{
					"load_levels": []float64{10, 50, 100},
				},
			},
			expected: []float64{10, 50, 100},
		},
		{
			name: "wrong type returns defaults",
			cfg: &modtypes.TestConfig{
				Interface: "",
				FrameSize: 0,
				Duration:  0,
				Params: map[string]any{
					"load_levels": "invalid",
				},
			},
			expected: benchmark.DefaultLoadLevelsForTest(),
		},
		{
			name: "int slice returns defaults (wrong type)",
			cfg: &modtypes.TestConfig{
				Interface: "",
				FrameSize: 0,
				Duration:  0,
				Params: map[string]any{
					"load_levels": []int{10, 50, 100},
				},
			},
			expected: benchmark.DefaultLoadLevelsForTest(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := benchmark.LoadLevelsForTest(exec, tt.cfg)
			if len(result) != len(tt.expected) {
				t.Errorf("getLoadLevels() returned %d elements, want %d", len(result), len(tt.expected))
				return
			}
			for i, v := range result {
				if v != tt.expected[i] {
					t.Errorf("getLoadLevels()[%d] = %v, want %v", i, v, tt.expected[i])
				}
			}
		})
	}
}

// TestExecuteInvalidTestTypeInternal tests invalid test type handling.
func TestExecuteInvalidTestTypeInternal(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 64,
		Duration:  10,
		Params:    nil,
	}

	invalidTests := []string{
		"invalid",
		"y1564",
		"rfc2889_forwarding",
		"",
		"throughput",
	}

	for _, testType := range invalidTests {
		t.Run(testType, func(t *testing.T) {
			_, err := exec.Execute(testType, cfg)
			if err == nil {
				t.Errorf("Execute(%q) should return error", testType)
			}
		})
	}
}

// TestExecuteNilConfigInternal tests nil config handling.
func TestExecuteNilConfigInternal(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	validTests := []string{
		"rfc2544_throughput",
		"rfc2544_latency",
		"rfc2544_frame_loss",
		"rfc2544_back_to_back",
		"rfc2544_system_recovery",
		"rfc2544_reset",
	}

	for _, testType := range validTests {
		t.Run(testType, func(t *testing.T) {
			_, err := exec.Execute(testType, nil)
			if err == nil {
				t.Errorf("Execute(%q, nil) should return error", testType)
			}
			if !errors.Is(err, modtypes.ErrInvalidConfig) {
				t.Errorf("Expected ErrInvalidConfig, got: %v", err)
			}
		})
	}
}

// TestConfigureContextNilContext tests configureContext with nil context.
func TestConfigureContextNilContext(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 64,
		Duration:  60,
		Params: map[string]any{
			"resolution": 0.1,
			"max_loss":   0.0,
			"warmup":     10,
		},
	}

	// "Error or panic" is not a contract. An executor with no dataplane
	// context is misconfigured on every platform and must say so the same way,
	// so this asserts the exact error and never recovers -- an unexpected panic
	// is a failure, not an accepted outcome.
	err := benchmark.ConfigureContextForTest(exec, cfg)
	if !errors.Is(err, modtypes.ErrInvalidConfig) {
		t.Fatalf("configureContext with nil ctx: got %v, want ErrInvalidConfig", err)
	}
}

// TestDefaultConstants verifies the default constant values.
func TestDefaultConstants(t *testing.T) {
	// Verify default constants are reasonable values.
	defaultResolution := benchmark.DefaultResolutionForTest()
	if defaultResolution <= 0 || defaultResolution >= 100 {
		t.Errorf("DefaultResolutionForTest() = %v, should be between 0 and 100", defaultResolution)
	}

	defaultAcceptableLoss := benchmark.DefaultAcceptableLossForTest()
	if defaultAcceptableLoss < 0 || defaultAcceptableLoss >= 100 {
		t.Errorf("DefaultAcceptableLossForTest() = %v, should be between 0 and 100", defaultAcceptableLoss)
	}

	defaultTrials := benchmark.DefaultTrialsForTest()
	if defaultTrials == 0 {
		t.Error("DefaultTrialsForTest() should not be 0")
	}

	// RFC 2544 §26.2 measures latency at the throughput rate (#1680).
	if got := benchmark.DefaultLoadLevelsForTest(); !slices.Equal(got, []float64{100}) {
		t.Errorf("defaultLoadLevels = %v, want [100] (%% of throughput)", got)
	}
}

// TestExecutorWithNilContext tests executor behavior with nil context.
func TestExecutorWithNilContext(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	// Module methods should work.
	if exec.Name() != benchmark.ModuleName {
		t.Errorf("Name() = %q, want %q", exec.Name(), benchmark.ModuleName)
	}
	if exec.DisplayName() != benchmark.DisplayName {
		t.Errorf("benchmark.DisplayName() = %q, want %q", exec.DisplayName(), benchmark.DisplayName)
	}
	if !exec.SupportsExecution() {
		t.Error("SupportsExecution() should return true")
	}
	if !exec.CanRun("rfc2544_throughput") {
		t.Error("CanRun('rfc2544_throughput') should return true")
	}

	// Close should not panic with nil context.
	exec.Close()
}

// verifyErrorResult checks result fields when an error is expected.
func verifyErrorResult(t *testing.T, result *modtypes.Result, testType string) {
	t.Helper()
	if result == nil {
		return
	}
	if result.TestType != testType {
		t.Errorf("Result.TestType = %q, want %q", result.TestType, testType)
	}
	if result.ModuleName != benchmark.ModuleName {
		t.Errorf("Result.benchmark.ModuleName = %q, want %q", result.ModuleName, benchmark.ModuleName)
	}
	if result.Verdict == modtypes.VerdictPass {
		t.Error("the result passed though configureContext fails")
	}
	if result.Reason == "" {
		t.Error("Result.Error should be populated when configureContext fails")
	}
}

// TestExecuteConfigureContextError tests Execute when configureContext fails.
func TestExecuteConfigureContextError(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 64,
		Duration:  60,
		Params:    nil,
	}

	// Execute should fail because configureContext will fail with nil ctx.
	validTests := []string{
		"rfc2544_throughput",
		"rfc2544_latency",
		"rfc2544_frame_loss",
		"rfc2544_back_to_back",
		"rfc2544_system_recovery",
		"rfc2544_reset",
	}

	for _, testType := range validTests {
		t.Run(testType, func(t *testing.T) {
			result, err := exec.Execute(testType, cfg)
			if !errors.Is(err, modtypes.ErrInvalidConfig) {
				t.Fatalf("Execute with nil ctx: got %v, want ErrInvalidConfig", err)
			}
			verifyErrorResult(t, result, testType)
		})
	}
}

// TestConfigureContextWithDuration tests configureContext with various durations.
func TestConfigureContextWithDuration(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	tests := []struct {
		name     string
		duration int
	}{
		{"zero duration", 0},
		{"positive duration", 60},
		{"large duration", 3600},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 64,
				Duration:  tt.duration,
				Params:    nil,
			}

			err := benchmark.ConfigureContextForTest(exec, cfg)
			if !errors.Is(err, modtypes.ErrInvalidConfig) {
				t.Fatalf("duration %d: got %v, want ErrInvalidConfig", tt.duration, err)
			}
		})
	}
}

// TestConfigureContextWithWarmup tests configureContext with various warmup values.
func TestConfigureContextWithWarmupHelper(t *testing.T) {
	exec := benchmark.NewExecutorWithDataplane(nil)

	tests := []struct {
		name   string
		warmup int
	}{
		{"zero warmup", 0},
		{"positive warmup", 30},
		{"negative warmup", -10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 64,
				Duration:  60,
				Params: map[string]any{
					"warmup": tt.warmup,
				},
			}

			err := benchmark.ConfigureContextForTest(exec, cfg)
			if !errors.Is(err, modtypes.ErrInvalidConfig) {
				t.Fatalf("warmup %d: got %v, want ErrInvalidConfig", tt.warmup, err)
			}
		})
	}
}

// TestNewExecutorWithTestContext tests NewExecutorWithDataplane with test context.
func TestNewExecutorWithTestContext(t *testing.T) {
	ctx := dataplane.NewTestContext()
	exec := benchmark.NewExecutorWithDataplane(ctx)

	if exec == nil {
		t.Fatal("NewExecutorWithDataplane returned nil")
	}
	if exec.Name() != benchmark.ModuleName {
		t.Errorf("Name() = %q, want %q", exec.Name(), benchmark.ModuleName)
	}

	defer exec.Close()
}

// TestExecutorSupportsExecutionWithTestContext tests SupportsExecution.
func TestExecutorSupportsExecutionWithTestContext(t *testing.T) {
	ctx := dataplane.NewTestContext()
	exec := benchmark.NewExecutorWithDataplane(ctx)
	defer exec.Close()

	if !exec.SupportsExecution() {
		t.Error("SupportsExecution() returned false")
	}
}
