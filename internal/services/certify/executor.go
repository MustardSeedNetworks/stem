// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"cmp"
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	// Path check defaults - aligned with WebUI.
	defaultPathCheckTargetRate = 100.0 // Match WebUI: 100 Mbps.
	defaultPathCheckMinRTTMs   = 0.0   // Match WebUI: no lower limit.
	defaultPathCheckMaxRTTMs   = 100.0 // Match WebUI: 100 ms.
	defaultPathCheckRWND       = 65535 // 64KB receive window.
	defaultPathCheckMSS        = 1460  // Standard MSS.
	defaultPathCheckDuration   = 30    // 30 seconds.

	// RFC 2889 defaults - aligned with WebUI.
	defaultRFC2889WarmupSec = 2
	defaultRFC2889AddressCt = 8192
	defaultRFC2889PortCt    = 2
	defaultRFC2889Duration  = 60

	// TSN defaults - aligned with WebUI.
	defaultTSNWarmupSec    = 5       // Match WebUI: 5 seconds.
	defaultTSNDuration     = 60      // 60 seconds.
	defaultTSNFrameSize    = 128     // Smallest standard frame the extended payload fits (stem#1250).
	defaultTSNMaxLatencyNs = 1000000 // Match WebUI: 1ms.
	defaultTSNMaxMeanDevNs = 100000  // Match WebUI: 100µs.
	defaultTSNMaxLossPct   = 0.0     // Every frame must come back.
)

// Executor wraps the Certify module with test execution capability.
type Executor struct {
	*Module

	dp Dataplane
}

// NewExecutor creates a new Certify executor with a dataplane context.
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

// NewExecutorWithDataplane creates an executor backed by any Dataplane.
func NewExecutorWithDataplane(dp Dataplane) *Executor {
	return &Executor{
		Module: New(),
		dp:     dp,
	}
}

// SupportsExecution returns true as Certify can accept execution requests.
func (e *Executor) SupportsExecution() bool {
	return true
}

// Close releases any resources.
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

// Execute runs an RFC 2889, path check, or TSN latency test.
func (e *Executor) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	if !e.CanRun(testType) {
		return nil, fmt.Errorf("certify module cannot run test type: %s", testType)
	}

	if cfg == nil {
		return nil, modtypes.ErrInvalidConfig
	}

	if e.dp == nil {
		return nil, fmt.Errorf("%w: executor has no dataplane", modtypes.ErrInvalidConfig)
	}

	dpCfg := dataplane.PeerConfig(cfg.Interface, cfg.Peer, cfg.PeerPort)
	if err := e.dp.Configure(&dpCfg); err != nil {
		return modtypes.NewErrorResult(testType, ModuleName, err),
			fmt.Errorf("configure certify dataplane: %w", err)
	}

	var data modtypes.Judged
	var runErr error

	switch testType {
	case TestRFC2889Forwarding:
		data, runErr = e.dp.RunRFC2889ForwardingTest(buildRFC2889Config(cfg))
	case TestRFC2889Caching:
		data, runErr = e.dp.RunRFC2889CachingTest(buildRFC2889Config(cfg))
	case TestRFC2889Learning:
		data, runErr = e.dp.RunRFC2889LearningTest(buildRFC2889Config(cfg))
	case TestRFC2889Broadcast:
		data, runErr = e.dp.RunRFC2889BroadcastTest(buildRFC2889Config(cfg))
	case TestRFC2889Congestion:
		data, runErr = e.dp.RunRFC2889CongestionTest(buildRFC2889Config(cfg))

	case TestPathCheckThroughput:
		data, runErr = e.dp.RunPathCheckThroughputTest(buildPathCheckConfig(cfg))
	case TestPathCheckRTT:
		data, runErr = e.dp.RunPathCheckRTTTest(buildPathCheckConfig(cfg))

	case TestTSNLatency:
		data, runErr = e.dp.RunTSNLatencyTest(buildTSNConfig(cfg))
	default:
		return nil, modtypes.ErrTestNotImplemented
	}

	if runErr != nil {
		return modtypes.NewErrorResult(testType, ModuleName, runErr),
			fmt.Errorf("certify %s failed: %w", testType, runErr)
	}
	return modtypes.NewResult(testType, ModuleName, criteria(testType, cfg), data), nil
}

// criteria are the limits testType is judged against.
func criteria(testType string, cfg *modtypes.TestConfig) modtypes.Criteria {
	switch testType {
	case TestRFC2889Forwarding, TestRFC2889Caching, TestRFC2889Broadcast:
		return modtypes.Criteria{"maxLossPct": buildRFC2889Config(cfg).AcceptableLossPct}
	case TestRFC2889Learning:
		return modtypes.Criteria{"maxLossPct": dataplane.RFC2889LearningMaxLossPct}
	case TestPathCheckRTT:
		path := buildPathCheckConfig(cfg)
		return modtypes.Criteria{"minRttMs": path.MinRTTMs, "maxRttMs": path.MaxRTTMs}
	case TestPathCheckThroughput:
		path := buildPathCheckConfig(cfg)
		return modtypes.Criteria{
			"targetRateMbps":  path.TargetRateMbps,
			"minOfTargetPct":  dataplane.PathCheckMinThroughputPct,
			"minDeliveryPct":  dataplane.PathCheckMinDeliveryPct,
			"minRttMs":        path.MinRTTMs,
			"maxRttMs":        path.MaxRTTMs,
			"rwndBytes":       float64(path.RWNDSize),
			"parallelStreams": float64(path.ParallelStreams),
		}
	case TestTSNLatency:
		tsn := buildTSNConfig(cfg)
		return modtypes.Criteria{
			"maxLatencyNs":       float64(tsn.MaxLatencyNs),
			"maxMeanDeviationNs": float64(tsn.MaxMeanDeviationNs),
			"maxLossPct":         tsn.MaxLossPct,
		}
	default:
		return nil
	}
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

func buildPathCheckConfig(cfg *modtypes.TestConfig) *dataplane.PathCheckConfig {
	return &dataplane.PathCheckConfig{
		TargetRateMbps: modtypes.GetFloat64Param(cfg.Params, "target_rate_mbps", defaultPathCheckTargetRate),
		MinRTTMs:       modtypes.GetFloat64Param(cfg.Params, "min_rtt_ms", defaultPathCheckMinRTTMs),
		MaxRTTMs:       modtypes.GetFloat64Param(cfg.Params, "max_rtt_ms", defaultPathCheckMaxRTTMs),
		// 0 is "unset" for these four.
		RWNDSize: cmp.Or(modtypes.GetUint32Param(cfg.Params, "rwnd_size", 0), defaultPathCheckRWND),
		DurationSec: cmp.Or(modtypes.SafeIntToUint32(cfg.Duration),
			modtypes.GetUint32Param(cfg.Params, "duration_sec", 0), defaultPathCheckDuration),
		ParallelStreams: cmp.Or(modtypes.GetUint32Param(cfg.Params, "parallel_streams", 0), 1),
		MSS:             cmp.Or(modtypes.GetUint32Param(cfg.Params, "mss", 0), defaultPathCheckMSS),
	}
}

func buildTSNConfig(cfg *modtypes.TestConfig) *dataplane.TSNConfig {
	config := &dataplane.TSNConfig{
		DurationSec:        modtypes.SafeIntToUint32(cfg.Duration),
		WarmupSec:          modtypes.GetUint32Param(cfg.Params, "warmup_sec", defaultTSNWarmupSec),
		FrameSize:          cfg.FrameSize,
		MaxLatencyNs:       modtypes.GetUint32Param(cfg.Params, "max_latency_ns", defaultTSNMaxLatencyNs),
		MaxMeanDeviationNs: modtypes.GetUint32Param(cfg.Params, "max_mean_deviation_ns", defaultTSNMaxMeanDevNs),
		MaxLossPct:         modtypes.GetFloat64Param(cfg.Params, "max_loss_pct", defaultTSNMaxLossPct),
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
	if e.dp == nil {
		return packetpath.PacketPath{}, false
	}
	return e.dp.PacketPath()
}
