// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	// RFC 6349 defaults - aligned with WebUI.
	defaultRFC6349TargetRate = 100.0 // Match WebUI: 100 Mbps.
	defaultRFC6349MinRTTMs   = 1.0   // Match WebUI: 1.0 ms.
	defaultRFC6349MaxRTTMs   = 100.0 // Match WebUI: 100 ms.
	defaultRFC6349RWND       = 65535 // 64KB receive window.
	defaultRFC6349MSS        = 1460  // Standard MSS.
	defaultRFC6349Duration   = 30    // 30 seconds.

	// RFC 2889 defaults - aligned with WebUI.
	defaultRFC2889WarmupSec = 2
	defaultRFC2889AddressCt = 8192
	defaultRFC2889PortCt    = 2
	defaultRFC2889Duration  = 60

	// TSN defaults - aligned with WebUI.
	defaultTSNWarmupSec       = 5       // Match WebUI: 5 seconds.
	defaultTSNClassCount      = 8       // 8 traffic classes.
	defaultTSNDuration        = 60      // 60 seconds.
	defaultTSNFrameSize       = 128     // Smallest standard frame the extended payload fits (stem#1250).
	defaultTSNMaxLatencyNs    = 1000000 // Match WebUI: 1ms.
	defaultTSNMaxJitterNs     = 100000  // Match WebUI: 100µs.
	defaultTSNMaxSyncOffsetNs = 1000    // Match WebUI: 1µs.
	defaultTSNCycleTimeNs     = 1000000 // Match WebUI: 1ms.
	defaultTSNTrafficClass    = 7       // Match WebUI: highest priority.
)

// Executor wraps the Certify module with test execution capability.
type Executor struct {
	*Module

	ctx *dataplane.Context
}

// NewExecutor creates a new Certify executor with a dataplane context.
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

// NewExecutorWithContext creates an executor with an existing dataplane context.
func NewExecutorWithContext(ctx *dataplane.Context) *Executor {
	return &Executor{
		Module: New(),
		ctx:    ctx,
	}
}

// SupportsExecution returns true as Certify can accept execution requests.
func (e *Executor) SupportsExecution() bool {
	return true
}

// Close releases any resources.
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

// Execute runs an RFC 2889, RFC 6349, or TSN test.
func (e *Executor) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	if !e.CanRun(testType) {
		return nil, fmt.Errorf("certify module cannot run test type: %s", testType)
	}

	if cfg == nil {
		return nil, modtypes.ErrInvalidConfig
	}

	// Every branch of the switch below dereferences e.ctx. On the stub build a
	// nil receiver is harmless; on cgo+linux it panics. Same contract as the
	// sibling executors: no dataplane context is a misconfigured executor.
	if e.ctx == nil {
		return nil, fmt.Errorf("%w: executor has no dataplane context", modtypes.ErrInvalidConfig)
	}

	result := &modtypes.Result{
		TestType:   testType,
		ModuleName: ModuleName,
		Success:    false,
		Error:      "",
		Data:       nil,
	}
	dpCfg := dataplane.PeerConfig(cfg.Interface, cfg.Peer, cfg.PeerPort)
	if err := e.ctx.Configure(&dpCfg); err != nil {
		result.Error = err.Error()
		return result, fmt.Errorf("configure certify dataplane: %w", err)
	}

	var data any
	var runErr error

	switch testType {
	case TestRFC2889Forwarding:
		data, runErr = e.ctx.RunRFC2889ForwardingTest(buildRFC2889Config(cfg))
	case TestRFC2889Caching:
		data, runErr = e.ctx.RunRFC2889CachingTest(buildRFC2889Config(cfg))
	case TestRFC2889Learning:
		data, runErr = e.ctx.RunRFC2889LearningTest(buildRFC2889Config(cfg))
	case TestRFC2889Broadcast:
		data, runErr = e.ctx.RunRFC2889BroadcastTest(buildRFC2889Config(cfg))
	case TestRFC2889Congestion:
		data, runErr = e.ctx.RunRFC2889CongestionTest(buildRFC2889Config(cfg))

	case TestRFC6349Throughput:
		data, runErr = e.ctx.RunRFC6349ThroughputTest(buildRFC6349Config(cfg))
	case TestRFC6349Path:
		data, runErr = e.ctx.RunRFC6349PathTest(buildRFC6349Config(cfg))

	case TestTSNTiming:
		data, runErr = e.ctx.RunTSNGateTimingTest(buildTSNConfig(cfg))
	case TestTSNIsolation:
		data, runErr = e.ctx.RunTSNIsolationTest(buildTSNConfig(cfg))
	case TestTSNLatency:
		data, runErr = e.ctx.RunTSNLatencyTest(buildTSNConfig(cfg))
	case TestTSN:
		data, runErr = e.ctx.RunTSNFullTest(buildTSNConfig(cfg))
	default:
		return nil, modtypes.ErrTestNotImplemented
	}

	if runErr != nil {
		result.Error = runErr.Error()
		return result, fmt.Errorf("certify %s failed: %w", testType, runErr)
	}

	result.Success = true
	result.Data = data
	return result, nil
}

func buildRFC2889Config(cfg *modtypes.TestConfig) *dataplane.RFC2889Config {
	config := &dataplane.RFC2889Config{
		FrameSize:         cfg.FrameSize,
		DurationSec:       modtypes.SafeIntToUint32(cfg.Duration),
		WarmupSec:         modtypes.GetUint32Param(cfg.Params, "warmup_sec", defaultRFC2889WarmupSec),
		AddressCount:      modtypes.GetUint32Param(cfg.Params, "address_count", defaultRFC2889AddressCt),
		AcceptableLossPct: modtypes.GetFloat64Param(cfg.Params, "acceptable_loss_pct", 0.0),
		PortCount:         modtypes.GetUint32Param(cfg.Params, "port_count", defaultRFC2889PortCt),
		Pattern:           modtypes.GetUint32Param(cfg.Params, "pattern", 0),
	}

	if config.DurationSec == 0 {
		config.DurationSec = modtypes.GetUint32Param(cfg.Params, "duration_sec", defaultRFC2889Duration)
	}

	if config.AcceptableLossPct == 0 {
		config.AcceptableLossPct = modtypes.GetFloat64Param(cfg.Params, "acceptable_loss", 0.0)
	}

	return config
}

func buildRFC6349Config(cfg *modtypes.TestConfig) *dataplane.RFC6349Config {
	config := &dataplane.RFC6349Config{
		TargetRateMbps:  modtypes.GetFloat64Param(cfg.Params, "target_rate_mbps", defaultRFC6349TargetRate),
		MinRTTMs:        modtypes.GetFloat64Param(cfg.Params, "min_rtt_ms", defaultRFC6349MinRTTMs),
		MaxRTTMs:        modtypes.GetFloat64Param(cfg.Params, "max_rtt_ms", defaultRFC6349MaxRTTMs),
		RWNDSize:        modtypes.GetUint32Param(cfg.Params, "rwnd_size", defaultRFC6349RWND),
		DurationSec:     modtypes.SafeIntToUint32(cfg.Duration),
		ParallelStreams: modtypes.GetUint32Param(cfg.Params, "parallel_streams", 1),
		MSS:             modtypes.GetUint32Param(cfg.Params, "mss", defaultRFC6349MSS),
		Mode:            modtypes.GetUint32Param(cfg.Params, "mode", 0),
	}

	if config.DurationSec == 0 {
		config.DurationSec = modtypes.GetUint32Param(cfg.Params, "duration_sec", defaultRFC6349Duration)
	}

	return config
}

func buildTSNConfig(cfg *modtypes.TestConfig) *dataplane.TSNConfig {
	config := &dataplane.TSNConfig{
		DurationSec:       modtypes.SafeIntToUint32(cfg.Duration),
		WarmupSec:         modtypes.GetUint32Param(cfg.Params, "warmup_sec", defaultTSNWarmupSec),
		FrameSize:         cfg.FrameSize,
		MaxLatencyNs:      modtypes.GetUint32Param(cfg.Params, "max_latency_ns", defaultTSNMaxLatencyNs),
		MaxJitterNs:       modtypes.GetUint32Param(cfg.Params, "max_jitter_ns", defaultTSNMaxJitterNs),
		RequirePTPSync:    modtypes.GetBoolParam(cfg.Params, "require_ptp_sync", true), // Match WebUI.
		MaxSyncOffsetNs:   modtypes.GetUint32Param(cfg.Params, "max_sync_offset_ns", defaultTSNMaxSyncOffsetNs),
		PTPEnabled:        modtypes.GetBoolParam(cfg.Params, "ptp_enabled", true), // Match WebUI.
		PreemptionEnabled: modtypes.GetBoolParam(cfg.Params, "preemption_enabled", false),
		NumTrafficClasses: modtypes.GetUint32Param(cfg.Params, "num_traffic_classes", defaultTSNClassCount),
		BaseTimeNs:        modtypes.GetUint64Param(cfg.Params, "base_time_ns", 0),
		CycleTimeNs:       modtypes.GetUint32Param(cfg.Params, "cycle_time_ns", defaultTSNCycleTimeNs),
		TrafficClass:      modtypes.GetUint32Param(cfg.Params, "traffic_class", defaultTSNTrafficClass),
	}

	if config.DurationSec == 0 {
		config.DurationSec = modtypes.GetUint32Param(cfg.Params, "duration_sec", defaultTSNDuration)
	}

	if config.FrameSize == 0 {
		config.FrameSize = modtypes.GetUint32Param(cfg.Params, "frame_size", defaultTSNFrameSize)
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
