// SPDX-License-Identifier: BUSL-1.1

package trafficgen

import (
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	defaultRatePct     = 100.0 // Match WebUI: 100% line rate.
	defaultWarmupSec   = 2     // Match WebUI: 2 seconds.
	defaultDurationSec = 60    // Match WebUI: 60 seconds.
	defaultStreamID    = 1     // Match WebUI: stream 1.
)

// Executor wraps the TrafficGen module with test execution capability.
type Executor struct {
	*Module

	ctx *dataplane.Context
}

// NewExecutor creates a new TrafficGen executor with a dataplane context.
func NewExecutor(iface string) (*Executor, error) {
	ctx, err := dataplane.NewContext(iface)
	if err != nil {
		return nil, fmt.Errorf("failed to create dataplane context: %w", err)
	}

	return &Executor{
		Module: New(),
		ctx:    ctx,
	}, nil
}

// SupportsExecution returns true as TrafficGen supports test execution.
func (e *Executor) SupportsExecution() bool {
	return true
}

// Close releases the dataplane context resources.
func (e *Executor) Close() {
	if e.ctx != nil {
		e.ctx.Close()
	}
}

// Cancel requests cancellation of the active dataplane test.
func (e *Executor) Cancel() {
	if e.ctx != nil {
		e.ctx.Cancel()
	}
}

// Execute runs a custom traffic generation test.
func (e *Executor) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	if !e.CanRun(testType) {
		return nil, fmt.Errorf("trafficgen module cannot run test type: %s", testType)
	}

	if cfg == nil {
		return nil, modtypes.ErrInvalidConfig
	}

	result := &modtypes.Result{
		TestType:   testType,
		ModuleName: ModuleName,
		Success:    false,
		Error:      "",
		Data:       nil,
	}

	if e.ctx == nil {
		result.Error = "dataplane context is not configured"
		return result, fmt.Errorf("trafficgen %s failed: %s", testType, result.Error)
	}
	dpCfg := dataplane.PeerConfig(cfg.Interface, cfg.Peer, cfg.PeerPort)
	if err := e.ctx.Configure(&dpCfg); err != nil {
		result.Error = err.Error()
		return result, fmt.Errorf("configure trafficgen dataplane: %w", err)
	}

	data, runErr := e.ctx.RunCustomStreamTest(buildTrafficGenConfig(cfg))
	if runErr != nil {
		result.Error = runErr.Error()
		return result, fmt.Errorf("trafficgen %s failed: %w", testType, runErr)
	}

	result.Success = true
	result.Data = data
	return result, nil
}

// buildTrafficGenConfig maps a module test config onto the dataplane's traffic
// generation config, applying the WebUI defaults for any parameter the caller
// left unset. A zero Duration falls back to the "duration_sec" parameter.
func buildTrafficGenConfig(cfg *modtypes.TestConfig) *dataplane.TrafficGenConfig {
	config := &dataplane.TrafficGenConfig{
		FrameSize:   cfg.FrameSize,
		RatePct:     modtypes.GetFloat64Param(cfg.Params, "rate_pct", defaultRatePct),
		DurationSec: modtypes.SafeIntToUint32(cfg.Duration),
		WarmupSec:   modtypes.GetUint32Param(cfg.Params, "warmup_sec", defaultWarmupSec),
		StreamID:    modtypes.GetUint32Param(cfg.Params, "stream_id", defaultStreamID),
	}

	if config.DurationSec == 0 {
		config.DurationSec = modtypes.GetUint32Param(cfg.Params, "duration_sec", defaultDurationSec)
	}

	return config
}

// PacketPath reports the packet path the test master's last run reached.
func (e *Executor) PacketPath() (packetpath.PacketPath, bool) {
	if e.ctx == nil {
		return packetpath.PacketPath{}, false
	}
	return e.ctx.PacketPath()
}
