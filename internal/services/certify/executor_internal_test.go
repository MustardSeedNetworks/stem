// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"errors"
	"math"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// TestModtypesGetBoolParam tests the modtypes.GetBoolParam helper function.
func TestModtypesGetBoolParam(t *testing.T) {
	tests := []struct {
		name     string
		params   map[string]any
		key      string
		defVal   bool
		expected bool
	}{
		{
			name:     "nil params returns default true",
			params:   nil,
			key:      "test",
			defVal:   true,
			expected: true,
		},
		{
			name:     "nil params returns default false",
			params:   nil,
			key:      "test",
			defVal:   false,
			expected: false,
		},
		{
			name:     "missing key returns default",
			params:   map[string]any{"other": true},
			key:      "test",
			defVal:   false,
			expected: false,
		},
		{
			name:     "bool true value",
			params:   map[string]any{"test": true},
			key:      "test",
			defVal:   false,
			expected: true,
		},
		{
			name:     "bool false value",
			params:   map[string]any{"test": false},
			key:      "test",
			defVal:   true,
			expected: false,
		},
		{
			name:     "string value returns default",
			params:   map[string]any{"test": "true"},
			key:      "test",
			defVal:   false,
			expected: false,
		},
		{
			name:     "int value returns default",
			params:   map[string]any{"test": 1},
			key:      "test",
			defVal:   false,
			expected: false,
		},
		{
			name:     "float value returns default",
			params:   map[string]any{"test": 1.0},
			key:      "test",
			defVal:   true,
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := modtypes.GetBoolParam(tt.params, tt.key, tt.defVal)
			if result != tt.expected {
				t.Errorf("modtypes.GetBoolParam() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// TestModtypesSafeIntToUint32 tests the modtypes.SafeIntToUint32 helper function.
func TestModtypesSafeIntToUint32(t *testing.T) {
	tests := []struct {
		name     string
		value    int
		expected uint32
	}{
		{
			name:     "zero value",
			value:    0,
			expected: 0,
		},
		{
			name:     "positive value",
			value:    60,
			expected: 60,
		},
		{
			name:     "negative value returns 0",
			value:    -1,
			expected: 0,
		},
		{
			name:     "max int32",
			value:    math.MaxInt32,
			expected: math.MaxInt32,
		},
		{
			name:     "large positive value",
			value:    1000000,
			expected: 1000000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := modtypes.SafeIntToUint32(tt.value)
			if result != tt.expected {
				t.Errorf("modtypes.SafeIntToUint32(%d) = %d, want %d",
					tt.value, result, tt.expected)
			}
		})
	}
}

// TestBuildRFC2889Config tests the buildRFC2889Config function.
func TestBuildRFC2889ConfigDefaults(t *testing.T) {
	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 64,
		Duration:  0,
		Params:    nil,
	}

	config := buildRFC2889Config(cfg)
	if config == nil {
		t.Fatal("buildRFC2889Config returned nil")
	}
	if config.FrameSize != 64 {
		t.Errorf("FrameSize = %d, want 64", config.FrameSize)
	}
	if config.WarmupSec != defaultRFC2889WarmupSec {
		t.Errorf("WarmupSec = %d, want %d", config.WarmupSec, defaultRFC2889WarmupSec)
	}
	if config.DurationSec != defaultRFC2889Duration {
		t.Errorf("DurationSec = %d, want %d", config.DurationSec, defaultRFC2889Duration)
	}
}

func TestBuildRFC2889ConfigCustomDuration(t *testing.T) {
	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 128,
		Duration:  120,
		Params:    map[string]any{},
	}

	config := buildRFC2889Config(cfg)
	if config == nil {
		t.Fatal("buildRFC2889Config returned nil")
	}
	if config.DurationSec != 120 {
		t.Errorf("DurationSec = %d, want 120", config.DurationSec)
	}
}

func TestBuildRFC2889ConfigCustomParams(t *testing.T) {
	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 256,
		Duration:  0,
		Params: map[string]any{
			"warmup_sec":          uint32(10),
			"acceptable_loss_pct": 0.5,
			"duration_sec":        uint32(90),
		},
	}

	config := buildRFC2889Config(cfg)
	if config == nil {
		t.Fatal("buildRFC2889Config returned nil")
	}
	if config.WarmupSec != 10 {
		t.Errorf("WarmupSec = %d, want 10", config.WarmupSec)
	}
	if config.AcceptableLossPct != 0.5 {
		t.Errorf("AcceptableLossPct = %f, want 0.5", config.AcceptableLossPct)
	}
	if config.DurationSec != 90 {
		t.Errorf("DurationSec = %d, want 90", config.DurationSec)
	}
}

// TestBuildPathCheckConfig tests the buildPathCheckConfig function.
func TestBuildPathCheckConfigDefaults(t *testing.T) {
	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 1500,
		Duration:  0,
		Params:    nil,
	}

	config := buildPathCheckConfig(cfg)
	if config == nil {
		t.Fatal("buildPathCheckConfig returned nil")
	}
	if config.TargetRateMbps != defaultPathCheckTargetRate {
		t.Errorf("TargetRateMbps = %f, want %f", config.TargetRateMbps, defaultPathCheckTargetRate)
	}
	if config.MinRTTMs != defaultPathCheckMinRTTMs {
		t.Errorf("MinRTTMs = %f, want %f", config.MinRTTMs, defaultPathCheckMinRTTMs)
	}
	if config.MaxRTTMs != defaultPathCheckMaxRTTMs {
		t.Errorf("MaxRTTMs = %f, want %f", config.MaxRTTMs, defaultPathCheckMaxRTTMs)
	}
	if config.RWNDSize != defaultPathCheckRWND {
		t.Errorf("RWNDSize = %d, want %d", config.RWNDSize, defaultPathCheckRWND)
	}
	if config.MSS != defaultPathCheckMSS {
		t.Errorf("MSS = %d, want %d", config.MSS, defaultPathCheckMSS)
	}
	if config.DurationSec != defaultPathCheckDuration {
		t.Errorf("DurationSec = %d, want %d", config.DurationSec, defaultPathCheckDuration)
	}
}

func TestBuildPathCheckConfigCustomDuration(t *testing.T) {
	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 1500,
		Duration:  60,
		Params:    map[string]any{},
	}

	config := buildPathCheckConfig(cfg)
	if config == nil {
		t.Fatal("buildPathCheckConfig returned nil")
	}
	if config.DurationSec != 60 {
		t.Errorf("DurationSec = %d, want 60", config.DurationSec)
	}
}

func TestBuildPathCheckConfigCustomParams(t *testing.T) {
	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 1500,
		Duration:  0,
		Params: map[string]any{
			"target_rate_mbps": 1000.0,
			"min_rtt_ms":       0.5,
			"max_rtt_ms":       200.0,
			"rwnd_size":        uint32(131072),
			"parallel_streams": uint32(4),
			"mss":              uint32(8960),
			"duration_sec":     uint32(45),
		},
	}

	config := buildPathCheckConfig(cfg)
	if config == nil {
		t.Fatal("buildPathCheckConfig returned nil")
	}
	if config.TargetRateMbps != 1000.0 {
		t.Errorf("TargetRateMbps = %f, want 1000.0", config.TargetRateMbps)
	}
	if config.MinRTTMs != 0.5 {
		t.Errorf("MinRTTMs = %f, want 0.5", config.MinRTTMs)
	}
	if config.MaxRTTMs != 200.0 {
		t.Errorf("MaxRTTMs = %f, want 200.0", config.MaxRTTMs)
	}
	if config.RWNDSize != 131072 {
		t.Errorf("RWNDSize = %d, want 131072", config.RWNDSize)
	}
	if config.ParallelStreams != 4 {
		t.Errorf("ParallelStreams = %d, want 4", config.ParallelStreams)
	}
	if config.MSS != 8960 {
		t.Errorf("MSS = %d, want 8960", config.MSS)
	}
	if config.DurationSec != 45 {
		t.Errorf("DurationSec = %d, want 45", config.DurationSec)
	}
}

func TestBuildTSNConfig(t *testing.T) {
	tests := []struct {
		name     string
		cfg      *modtypes.TestConfig
		validate func(t *testing.T, config *dataplane.TSNConfig)
	}{
		{
			name: "nil params uses defaults",
			cfg: &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 0,
				Duration:  0,
				Params:    nil,
			},
			validate: assertTSNDefaults,
		},
		{
			name: "custom duration and frame size from fields",
			cfg: &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 128,
				Duration:  120,
				Params:    map[string]any{},
			},
			validate: func(t *testing.T, config *dataplane.TSNConfig) {
				assertTSNDurationAndFrameSize(t, config, 120, 128)
			},
		},
		{
			name: "custom params",
			cfg: &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 0,
				Duration:  0,
				Params: map[string]any{
					"warmup_sec":            uint32(10),
					"max_latency_ns":        uint32(500000),
					"max_mean_deviation_ns": uint32(50000),
					"frame_size":            uint32(256),
					"duration_sec":          uint32(90),
				},
			},
			validate: assertTSNCustomParams,
		},
		{
			name: "frame_size fallback when FrameSize is 0",
			cfg: &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 0,
				Duration:  60,
				Params: map[string]any{
					"frame_size": uint32(512),
				},
			},
			validate: func(t *testing.T, config *dataplane.TSNConfig) {
				assertTSNFrameSize(t, config, 512)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := buildTSNConfig(tt.cfg)
			if config == nil {
				t.Fatal("buildTSNConfig returned nil")
			}
			tt.validate(t, config)
		})
	}
}

func assertTSNDefaults(t *testing.T, config *dataplane.TSNConfig) {
	t.Helper()

	if config.WarmupSec != defaultTSNWarmupSec {
		t.Errorf("WarmupSec = %d, want %d", config.WarmupSec, defaultTSNWarmupSec)
	}
	if config.MaxLatencyNs != defaultTSNMaxLatencyNs {
		t.Errorf("MaxLatencyNs = %d, want %d", config.MaxLatencyNs, defaultTSNMaxLatencyNs)
	}
	if config.MaxMeanDeviationNs != defaultTSNMaxMeanDevNs {
		t.Errorf("MaxMeanDeviationNs = %d, want %d", config.MaxMeanDeviationNs, defaultTSNMaxMeanDevNs)
	}
	if config.DurationSec != defaultTSNDuration {
		t.Errorf("DurationSec = %d, want %d", config.DurationSec, defaultTSNDuration)
	}
	if config.FrameSize != defaultTSNFrameSize {
		t.Errorf("FrameSize = %d, want %d", config.FrameSize, defaultTSNFrameSize)
	}
}

func assertTSNDurationAndFrameSize(t *testing.T, config *dataplane.TSNConfig, duration, frameSize uint32) {
	t.Helper()

	if config.DurationSec != duration {
		t.Errorf("DurationSec = %d, want %d", config.DurationSec, duration)
	}
	if config.FrameSize != frameSize {
		t.Errorf("FrameSize = %d, want %d", config.FrameSize, frameSize)
	}
}

func assertTSNCustomParams(t *testing.T, config *dataplane.TSNConfig) {
	t.Helper()

	if config.WarmupSec != 10 {
		t.Errorf("WarmupSec = %d, want 10", config.WarmupSec)
	}
	if config.MaxLatencyNs != 500000 {
		t.Errorf("MaxLatencyNs = %d, want 500000", config.MaxLatencyNs)
	}
	if config.MaxMeanDeviationNs != 50000 {
		t.Errorf("MaxMeanDeviationNs = %d, want 50000", config.MaxMeanDeviationNs)
	}
	if config.FrameSize != 256 {
		t.Errorf("FrameSize = %d, want 256", config.FrameSize)
	}
	if config.DurationSec != 90 {
		t.Errorf("DurationSec = %d, want 90", config.DurationSec)
	}
}

func assertTSNFrameSize(t *testing.T, config *dataplane.TSNConfig, frameSize uint32) {
	t.Helper()

	if config.FrameSize != frameSize {
		t.Errorf("FrameSize = %d, want %d", config.FrameSize, frameSize)
	}
}

// TestExecutorSupportsExecution tests the SupportsExecution method.
func TestExecutorSupportsExecution(t *testing.T) {
	exec := NewExecutorWithDataplane(nil)
	if !exec.SupportsExecution() {
		t.Error("SupportsExecution() returned false, expected true")
	}
}

// TestExecutorClose tests the Close method.
func TestExecutorClose(_ *testing.T) {
	// Test with nil context.
	exec := NewExecutorWithDataplane(nil)
	exec.Close() // Should not panic.

	// Call again to ensure idempotent.
	exec.Close()

	// Test with valid test context.
	testCtx := dataplane.NewTestContext()
	execWithCtx := NewExecutorWithDataplane(testCtx)
	execWithCtx.Close() // Should not panic and should call ctx.Close().
}

// TestExecuteCanRunValidation tests that Execute validates test type via CanRun.
func TestExecuteCanRunValidation(t *testing.T) {
	exec := NewExecutorWithDataplane(nil)

	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 64,
		Duration:  10,
		Params:    nil,
	}

	invalidTests := []string{
		"invalid_test",
		"rfc2544_throughput",
		"y1564",
		"",
		"rfc2889", // Missing suffix.
	}

	for _, testType := range invalidTests {
		t.Run(testType, func(t *testing.T) {
			_, err := exec.Execute(testType, cfg)
			if err == nil {
				t.Errorf("Execute(%q) should return error for invalid test type", testType)
			}
		})
	}
}

// TestExecuteNilConfig tests that Execute returns ErrInvalidConfig for nil config.
func TestExecuteNilConfig(t *testing.T) {
	exec := NewExecutorWithDataplane(nil)

	validTests := []string{
		"rfc2889_forwarding",
		"pathcheck_throughput",
		"tsn_latency",
	}

	for _, testType := range validTests {
		t.Run(testType, func(t *testing.T) {
			_, err := exec.Execute(testType, nil)
			if !errors.Is(err, modtypes.ErrInvalidConfig) {
				t.Errorf("Expected ErrInvalidConfig, got: %v", err)
			}
		})
	}
}

// TestNewExecutorWithDataplane tests the NewExecutorWithDataplane function.
func TestNewExecutorWithDataplane(t *testing.T) {
	exec := NewExecutorWithDataplane(nil)
	if exec == nil {
		t.Fatal("NewExecutorWithDataplane returned nil")
	}

	if exec.Name() != ModuleName {
		t.Errorf("Expected module name %q, got %q", ModuleName, exec.Name())
	}

	if exec.Module == nil {
		t.Error("Executor Module field is nil")
	}
}

// TestNewExecutor tests the NewExecutor function.
// This test verifies error handling since NewContext returns error on non-Linux.
func TestNewExecutor(t *testing.T) {
	// On non-Linux/non-CGO builds, NewExecutor should return an error.
	exec, err := NewExecutor("lo")
	// In stub mode, we expect an error.
	if err != nil {
		// This is expected on non-Linux.
		if exec != nil {
			t.Error("NewExecutor returned non-nil executor with error")
		}
		return
	}

	// If we get here (Linux with CGO), verify the executor is valid.
	if exec == nil {
		t.Fatal("NewExecutor returned nil without error")
	}
	defer exec.Close()

	if exec.Name() != ModuleName {
		t.Errorf("Expected module name %q, got %q", ModuleName, exec.Name())
	}
}

// TestExecutorModuleEmbedding tests that the Executor properly embeds Module.
func TestExecutorModuleEmbedding(t *testing.T) {
	exec := NewExecutorWithDataplane(nil)

	// All Module methods should work.
	if exec.Name() != ModuleName {
		t.Errorf("Name() = %q, want %q", exec.Name(), ModuleName)
	}
	if exec.DisplayName() != DisplayName {
		t.Errorf("DisplayName() = %q, want %q", exec.DisplayName(), DisplayName)
	}
	if exec.Color() != ColorHex {
		t.Errorf("Color() = %q, want %q", exec.Color(), ColorHex)
	}
	if exec.Standard() != StandardRef {
		t.Errorf("Standard() = %q, want %q", exec.Standard(), StandardRef)
	}

	types := exec.TestTypes()
	if len(types) != 6 {
		t.Errorf("TestTypes() returned %d types, want 6", len(types))
	}

	if !exec.CanRun("rfc2889_forwarding") {
		t.Error("CanRun(rfc2889_forwarding) = false, want true")
	}
	if exec.CanRun("invalid") {
		t.Error("CanRun(invalid) = true, want false")
	}
}

// TestExecuteAllTestTypes tests Execute for all valid test types with a test context.
func TestExecuteAllTestTypes(t *testing.T) {
	testCtx := dataplane.NewTestContext()
	exec := NewExecutorWithDataplane(testCtx)

	allTests := []string{
		"rfc2889_forwarding",
		"pathcheck_throughput",
		"pathcheck_rtt",
		"tsn_latency",
	}

	for _, testType := range allTests {
		t.Run(testType, func(t *testing.T) {
			cfg := &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 64,
				Duration:  10,
				Params:    map[string]any{},
			}

			result, err := exec.Execute(testType, cfg)

			// In stub mode, all tests return ErrNotSupported.
			// But the result struct should still be populated correctly.
			if result == nil {
				t.Fatal("Execute returned nil result")
			}

			if result.TestType != testType {
				t.Errorf("TestType = %q, want %q", result.TestType, testType)
			}

			if result.ModuleName != ModuleName {
				t.Errorf("ModuleName = %q, want %q", result.ModuleName, ModuleName)
			}

			// In stub mode, success should be false.
			if result.Verdict == modtypes.VerdictPass {
				t.Error("the stub dataplane passed")
			}

			// Error should be set in stub mode.
			if err == nil {
				t.Error("Expected error from stub mode")
			}

			if result.Reason == "" {
				t.Error("Result.Error should be set")
			}
		})
	}
}

// TestExecuteRFC2889WithParams tests RFC 2889 execution with various parameters.
func TestExecuteRFC2889WithParams(t *testing.T) {
	testCtx := dataplane.NewTestContext()
	exec := NewExecutorWithDataplane(testCtx)

	testCases := []struct {
		name   string
		params map[string]any
	}{
		{
			name:   "default params",
			params: nil,
		},
		{
			name: "custom warmup",
			params: map[string]any{
				"warmup_sec": uint32(10),
			},
		},
		{
			name:   "custom address count",
			params: map[string]any{},
		},
		{
			name: "acceptable loss pct",
			params: map[string]any{
				"acceptable_loss_pct": 0.5,
			},
		},
		{
			name: "acceptable loss fallback",
			params: map[string]any{
				"acceptable_loss_pct": 0.0,
				"acceptable_loss":     0.25,
			},
		},
		{
			name: "float64 params (JSON style)",
			params: map[string]any{
				"warmup_sec": 5.0,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 64,
				Duration:  60,
				Params:    tc.params,
			}

			result, _ := exec.Execute("rfc2889_forwarding", cfg)
			if result == nil {
				t.Fatal("Execute returned nil result")
			}

			if result.TestType != "rfc2889_forwarding" {
				t.Errorf("TestType = %q, want rfc2889_forwarding", result.TestType)
			}
		})
	}
}

// TestExecutePathCheckWithParams tests path check execution with various parameters.
func TestExecutePathCheckWithParams(t *testing.T) {
	testCtx := dataplane.NewTestContext()
	exec := NewExecutorWithDataplane(testCtx)

	testCases := []struct {
		name   string
		params map[string]any
	}{
		{
			name:   "default params",
			params: nil,
		},
		{
			name: "custom target rate",
			params: map[string]any{
				"target_rate_mbps": 1000.0,
			},
		},
		{
			name: "custom RTT",
			params: map[string]any{
				"min_rtt_ms": 0.5,
				"max_rtt_ms": 50.0,
			},
		},
		{
			name: "custom RWND",
			params: map[string]any{
				"rwnd_size": uint32(131072),
			},
		},
		{
			name: "parallel streams",
			params: map[string]any{
				"parallel_streams": uint32(4),
			},
		},
		{
			name: "duration fallback",
			params: map[string]any{
				"duration_sec": uint32(45),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 1500,
				Duration:  0, // Use params or default.
				Params:    tc.params,
			}

			result, _ := exec.Execute("pathcheck_throughput", cfg)
			if result == nil {
				t.Fatal("Execute returned nil result")
			}

			if result.TestType != "pathcheck_throughput" {
				t.Errorf("TestType = %q, want pathcheck_throughput", result.TestType)
			}
		})
	}
}

// TestExecuteTSNWithParams tests TSN execution with various parameters.
func TestExecuteTSNWithParams(t *testing.T) {
	testCtx := dataplane.NewTestContext()
	exec := NewExecutorWithDataplane(testCtx)

	testCases := []struct {
		name   string
		params map[string]any
	}{
		{
			name:   "default params",
			params: nil,
		},
		{
			name: "custom latency/jitter",
			params: map[string]any{
				"max_latency_ns":        uint32(500000),
				"max_mean_deviation_ns": uint32(50000),
			},
		},
		{
			name: "frame size fallback",
			params: map[string]any{
				"frame_size": uint32(256),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &modtypes.TestConfig{
				Interface: "lo",
				FrameSize: 0, // Use params or default.
				Duration:  0,
				Params:    tc.params,
			}

			result, _ := exec.Execute("tsn_latency", cfg)
			if result == nil {
				t.Fatal("Execute returned nil result")
			}

			if result.TestType != "tsn_latency" {
				t.Errorf("TestType = %q, want tsn_latency", result.TestType)
			}
		})
	}
}

// TestExecuteDefaultSwitchCase tests that unimplemented test types return error.
func TestExecuteDefaultSwitchCase(t *testing.T) {
	testCtx := dataplane.NewTestContext()
	exec := NewExecutorWithDataplane(testCtx)

	cfg := &modtypes.TestConfig{
		Interface: "lo",
		FrameSize: 64,
		Duration:  10,
		Params:    nil,
	}

	// Test types that pass CanRun but aren't in the switch should not exist,
	// but we test the default case by checking that invalid types fail earlier.
	_, err := exec.Execute("unknown_test", cfg)
	if err == nil {
		t.Error("Expected error for unknown test type")
	}
}

// A reflector ends the session when the time asked for is over, so a trial that the engine
// runs again must be in it.
func TestABroadcastSessionLastsThroughEveryRepeat(t *testing.T) {
	header, err := os.ReadFile("../../../include/rfc2544_internal.h")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`#define SPOILED_REPEATS_PER_SEARCH (\d+)`).FindSubmatch(header)
	if found == nil {
		t.Fatal("the engine's limit of repeats is not in the header")
	}
	repeats, err := strconv.Atoi(string(found[1]))
	if err != nil {
		t.Fatal(err)
	}
	const search, atLineRate, trialSec, latencySec = 7, 1, 60 + defaultRFC2889WarmupSec, 1
	needs := time.Duration((search+atLineRate+repeats)*trialSec+latencySec) * time.Second
	if got := BroadcastTestTime(&modtypes.TestConfig{Duration: 60}); got <= needs {
		t.Errorf("the session lasts %v, and the test can send for %v", got, needs)
	}
}
