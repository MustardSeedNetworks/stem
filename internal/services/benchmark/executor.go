// SPDX-License-Identifier: BUSL-1.1

package benchmark

import (
	"cmp"
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// Default test parameters.
const (
	defaultResolution     = 0.1
	defaultAcceptableLoss = 0.0
	// The throughput binary search is bounded by these two. The C side sets
	// them in rfc2544_default_config, but Configure overwrites every field
	// unconditionally, so leaving them zero here stops the search before its
	// first trial -- no frames, no iterations. See #1217.
	defaultInitialRatePct = 100.0
	defaultMaxIterations  = 20
	defaultTrials         = 3
)

// defaultLoadLevels returns the latency load levels, as percentages of the
// measured throughput. RFC 2544 §26.2 measures latency at the throughput rate.
func defaultLoadLevels() []float64 {
	return []float64{100}
}

// Executor wraps the Benchmark module with test execution capability.
type Executor struct {
	*Module

	dp Dataplane
}

// NewExecutor creates a new Benchmark executor with a dataplane context.
func NewExecutor(iface string) (*Executor, error) {
	ctx, err := dataplane.NewContext(iface)
	if err != nil {
		return nil, fmt.Errorf("failed to create dataplane context: %w", err)
	}

	return &Executor{
		Module: New(),
		dp:     ctx,
	}, nil
}

// NewExecutorWithDataplane creates an executor backed by any
// Dataplane.
func NewExecutorWithDataplane(dp Dataplane) *Executor {
	return &Executor{
		Module: New(),
		dp:     dp,
	}
}

// SupportsExecution returns true as Benchmark supports test execution.
func (e *Executor) SupportsExecution() bool {
	return true
}

// Close releases the dataplane context resources.
func (e *Executor) Close() {
	if e.dp != nil {
		e.dp.Close()
	}
}

// Cancel requests cancellation of the active dataplane test.
func (e *Executor) Cancel() {
	if e.dp != nil {
		e.dp.Cancel()
	}
}

// Execute runs an RFC 2544 test and returns the result.
func (e *Executor) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	if !e.CanRun(testType) {
		return nil, fmt.Errorf("benchmark module cannot run test type: %s", testType)
	}

	if cfg == nil {
		return nil, modtypes.ErrInvalidConfig
	}
	if cfg.FrameMix != nil && !modtypes.SupportsFrameMix(testType) {
		return nil, fmt.Errorf("%w: %s cannot run IMIX", modtypes.ErrInvalidFrameMix, testType)
	}

	if err := e.configureContext(cfg); err != nil {
		return modtypes.NewErrorResult(testType, ModuleName, err),
			fmt.Errorf("failed to configure context: %w", err)
	}

	// Set frame size if provided.
	if cfg.FrameSize > 0 {
		e.dp.SetFrameSize(cfg.FrameSize)
	}
	// One executor runs every size of a step, so a fixed-size run must clear
	// the mix an IMIX run left behind.
	e.dp.SetFrameMix(cfg.FrameMix)

	var data modtypes.Judged
	var runErr error

	switch testType {
	case "rfc2544_throughput":
		data, runErr = e.dp.RunThroughputTest()
	case "rfc2544_latency":
		loadLevels := e.getLoadLevels(cfg)
		data, runErr = e.dp.RunLatencyTest(loadLevels)
	case "rfc2544_frame_loss":
		data, runErr = e.dp.RunFrameLossTest()
	case "rfc2544_back_to_back":
		data, runErr = e.dp.RunBackToBackTest(trials(cfg))
	case "rfc2544_system_recovery":
		data, runErr = e.dp.RunSystemRecoveryTest(trials(cfg))
	case "rfc2544_reset":
		data, runErr = e.dp.RunResetTest()
	default:
		return nil, modtypes.ErrTestNotImplemented
	}

	if runErr != nil {
		return modtypes.NewErrorResult(testType, ModuleName, runErr),
			fmt.Errorf("benchmark test %s failed: %w", testType, runErr)
	}
	return modtypes.NewResult(testType, ModuleName, criteria(testType, cfg), data).
			WithMarks(cfg, e.dp.MarksSeen()),
		nil
}

// criteria are the limits testType is judged against.
func criteria(testType string, cfg *modtypes.TestConfig) modtypes.Criteria {
	switch testType {
	case "rfc2544_throughput":
		return modtypes.Criteria{"maxLossPct": buildDataplaneConfig(cfg).AcceptableLoss}
	default:
		return nil
	}
}

// configureContext sets up the dataplane context from test config.
func (e *Executor) configureContext(cfg *modtypes.TestConfig) error {
	if e.dp == nil {
		return fmt.Errorf("%w: executor has no dataplane", modtypes.ErrInvalidConfig)
	}

	err := e.dp.Configure(buildDataplaneConfig(cfg))
	if err != nil {
		return fmt.Errorf("configure dataplane: %w", err)
	}
	return nil
}

// buildDataplaneConfig translates a test config into the dataplane config that
// crosses into C. It is separate from configureContext because the stub
// Configure discards its argument and the cgo one cannot run off Linux, so
// this is the only place a test can see what an operator's parameters become.
func buildDataplaneConfig(cfg *modtypes.TestConfig) *dataplane.Config {
	dpCfg := &dataplane.Config{
		Interface:  cfg.Interface,
		Peer:       cfg.Peer,
		PeerPort:   cfg.PeerPort,
		VLAN:       cfg.VLAN,
		DSCP:       cfg.DSCP,
		LineRate:   cfg.LinkBps,
		AutoDetect: true,
		TestType:   0,
		// Left zero deliberately: the C side reads frame_size 0 as "all
		// standard sizes", and the executor passes the operator's size
		// through SetFrameSize instead, which is what the run actually uses.
		FrameSize:      0,
		IncludeJumbo:   false,
		TrialDuration:  0,
		WarmupPeriod:   0,
		InitialRatePct: defaultInitialRatePct,
		ResolutionPct:  modtypes.GetFloat64Param(cfg.Params, "resolution", defaultResolution),
		MaxIterations:  defaultMaxIterations,
		AcceptableLoss: modtypes.GetFloat64Param(cfg.Params, "max_loss", defaultAcceptableLoss),
		MeasureLatency: false,
		UsePacing:      false,
		LossStepPct:    modtypes.GetFloat64Param(cfg.Params, "step_pct", 0),
	}

	if cfg.Duration > 0 {
		dpCfg.TrialDuration = time.Duration(cfg.Duration) * time.Second
	}

	warmup := modtypes.GetIntParam(cfg.Params, "warmup", 0)
	if warmup > 0 {
		dpCfg.WarmupPeriod = time.Duration(warmup) * time.Second
	}

	return dpCfg
}

// getLoadLevels extracts load levels from config or returns defaults.
func (e *Executor) getLoadLevels(cfg *modtypes.TestConfig) []float64 {
	if cfg.Params != nil {
		if levels, ok := cfg.Params["load_levels"].([]float64); ok {
			return levels
		}
	}
	return defaultLoadLevels()
}

// trials is how often a test that averages repeats itself; 0 is unset.
func trials(cfg *modtypes.TestConfig) uint32 {
	return cmp.Or(modtypes.GetUint32Param(cfg.Params, "trials", 0), defaultTrials)
}

// PacketPath reports the packet path the test master's last run reached.
func (e *Executor) PacketPath() (packetpath.PacketPath, bool) {
	if e.dp == nil {
		return packetpath.PacketPath{}, false
	}
	return e.dp.PacketPath()
}
