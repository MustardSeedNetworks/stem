// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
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
	defaultRFC2889Duration  = 60

	// RFC 6349 section 5 asks for more than 30 seconds, to fill the queues.
	defaultTCPDuration = 31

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

	dp        Dataplane
	tcp       TCPRunner
	watchPort func() func() error

	mu        sync.Mutex
	cancel    context.CancelFunc // of the TCP or two-way test in progress
	cancelled bool
}

// TCPRunner runs an RFC 6349 test over a session's connections.
type TCPRunner func(context.Context, tcptest.Streams, tcptest.Config) (*tcptest.Result, error)

// NewExecutor creates a new Certify executor with a dataplane context.
func NewExecutor(iface string) (*Executor, error) {
	ctx, err := dataplane.NewContext(iface)
	if err != nil {
		return nil, fmt.Errorf("failed to create dataplane context: %w", err)
	}

	return &Executor{
		Module:    New(),
		dp:        ctx,
		tcp:       tcptest.Run,
		watchPort: func() func() error { return dataplane.WatchPort(iface) },
	}, nil
}

// NewExecutorWithDataplane creates an executor backed by any Dataplane.
func NewExecutorWithDataplane(dp Dataplane) *Executor {
	return &Executor{
		Module:    New(),
		dp:        dp,
		tcp:       tcptest.Run,
		watchPort: func() func() error { return func() error { return nil } },
	}
}

// UseTCPRunner replaces the TCP test itself, for tests of what surrounds it.
func (e *Executor) UseTCPRunner(run TCPRunner) { e.tcp = run }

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

// Cancel stops the test in progress, and keeps any further one from starting.
func (e *Executor) Cancel() {
	e.mu.Lock()
	e.cancelled = true
	if e.cancel != nil {
		e.cancel()
	}
	e.mu.Unlock()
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

	if testType == TestTCPThroughput {
		return e.executeTCP(cfg)
	}

	port := cfg.PeerPort
	if testType == TestTwoWay { // The reflector takes these frames on a port of their own.
		port = refsession.TwoWayPort
	}
	dpCfg := dataplane.PeerConfig(cfg.Interface, cfg.Peer, port)
	dpCfg.LineRate, dpCfg.VLAN, dpCfg.DSCP = cfg.LinkBps, cfg.VLAN, cfg.DSCP
	if err := e.dp.Configure(&dpCfg); err != nil {
		return modtypes.NewErrorResult(testType, ModuleName, err),
			fmt.Errorf("configure certify dataplane: %w", err)
	}

	var data modtypes.Judged
	var runErr error

	switch testType {
	case TestRFC2889Forwarding:
		data, runErr = e.dp.RunRFC2889ForwardingTest(buildRFC2889Config(cfg))
	case TestRFC2889Broadcast:
		key, paired := cfg.Params[ParamPairedSession].(refsession.FrameKey)
		if !paired {
			return modtypes.NewErrorResult(testType, ModuleName, ErrNotPaired), ErrNotPaired
		}
		data, runErr = e.dp.RunRFC2889BroadcastTest(buildRFC2889Config(cfg), key)

	case TestPathCheckThroughput:
		data, runErr = e.dp.RunPathCheckThroughputTest(buildPathCheckConfig(cfg))
	case TestPathCheckRTT:
		data, runErr = e.dp.RunPathCheckRTTTest(buildPathCheckConfig(cfg))

	case TestTSNLatency:
		data, runErr = e.dp.RunTSNLatencyTest(buildTSNConfig(cfg))
	case TestTwoWay:
		data, runErr = e.runTwoWay(cfg)
	default:
		return nil, modtypes.ErrTestNotImplemented
	}

	if runErr != nil {
		return modtypes.NewErrorResult(testType, ModuleName, runErr),
			fmt.Errorf("certify %s failed: %w", testType, runErr)
	}
	return modtypes.NewResult(testType, ModuleName, criteria(testType, cfg), data).
			WithMarks(cfg, e.dp.MarksSeen()),
		nil
}

// executeTCP runs the one test that uses the operating system's TCP and not the
// dataplane.
func (e *Executor) executeTCP(cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	streams, paired := cfg.Params[ParamPairedStreams].(tcptest.Streams)
	if !paired {
		return modtypes.NewErrorResult(TestTCPThroughput, ModuleName, ErrNotPaired), ErrNotPaired
	}
	ctx, cancel := e.untilCancelled()
	defer cancel()
	portError := e.watchPort()
	data, err := e.tcp(ctx, streams, BuildTCPConfig(cfg))
	if err = errors.Join(err, portError()); err != nil {
		return nil, fmt.Errorf("certify %s failed: %w", TestTCPThroughput, err)
	}
	return modtypes.NewResult(TestTCPThroughput, ModuleName, tcpCriteria(data.Limits), data), nil
}

// untilCancelled is a context that ends with [Executor.Cancel].
func (e *Executor) untilCancelled() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cancel = cancel
	if e.cancelled { // Before it started, while its session was opening.
		cancel()
	}
	return ctx, cancel
}

// BuildTCPConfig is what cfg asks of the TCP test.
func BuildTCPConfig(cfg *modtypes.TestConfig) tcptest.Config {
	seconds := cmp.Or(modtypes.SafeIntToUint32(cfg.Duration), defaultTCPDuration)
	return tcptest.Config{
		BottleneckMbps: modtypes.GetFloat64Param(cfg.Params, "bottleneck_mbps", 0),
		Streams:        int(max(1, modtypes.GetUint32Param(cfg.Params, "streams", 1))),
		Seconds:        seconds,
		Window:         modtypes.GetUint32Param(cfg.Params, "window_bytes", 0),
		Limits: tcptest.Limits{
			MaxTransferTimeRatio: modtypes.GetFloat64Param(cfg.Params, "max_transfer_time_ratio", 0),
			MinEfficiencyPct:     modtypes.GetFloat64Param(cfg.Params, "min_efficiency_pct", 0),
			MaxBufferDelayPct:    modtypes.GetFloat64Param(cfg.Params, "max_buffer_delay_pct", 0),
		},
	}
}

// criteria are the limits testType is judged against.
func criteria(testType string, cfg *modtypes.TestConfig) modtypes.Criteria {
	switch testType {
	case TestRFC2889Forwarding, TestRFC2889Broadcast:
		return modtypes.Criteria{"maxLossPct": buildRFC2889Config(cfg).AcceptableLossPct}
	case TestTwoWay:
		asked := BuildTwoWayTest(cfg).Asked
		return modtypes.Criteria{
			"upMbps": asked[twoway.Up].Mbps, "upMaxLossPct": asked[twoway.Up].LossPct,
			"downMbps": asked[twoway.Down].Mbps, "downMaxLossPct": asked[twoway.Down].LossPct,
		}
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

const (
	// broadcastTrials halve the load to within 1 % and send once at line rate.
	broadcastTrials = 9
	// broadcastRepeats is SPOILED_REPEATS_PER_SEARCH in the engine.
	broadcastRepeats = 10

	broadcastSettle  = 5 * time.Second
	broadcastLatency = 30 * time.Second
)

// BroadcastTestTime is the longest a broadcast test of one frame size can take: its
// trials, every one that can run again, and the latency frames. The session with the
// reflector ends with it.
func BroadcastTestTime(cfg *modtypes.TestConfig) time.Duration {
	duration, warmup := BroadcastTrial(cfg)
	return (broadcastTrials+broadcastRepeats)*(duration+warmup+broadcastSettle) + broadcastLatency
}

// BroadcastTrial is how long each trial of a broadcast test measures, and its warm-up.
func BroadcastTrial(cfg *modtypes.TestConfig) (time.Duration, time.Duration) {
	c := buildRFC2889Config(cfg)
	return time.Duration(c.DurationSec) * time.Second, time.Duration(c.WarmupSec) * time.Second
}

// LongestBroadcastTrial is the most whole seconds that a trial and its warm-up can take
// together in a session of the given length.
func LongestBroadcastTrial(session time.Duration) time.Duration {
	return ((session-broadcastLatency)/(broadcastTrials+broadcastRepeats) - broadcastSettle).Truncate(time.Second)
}

// tcpCriteria are the limits the operator gave: RFC 6349 has none of its own.
func tcpCriteria(l tcptest.Limits) modtypes.Criteria {
	given := modtypes.Criteria{}
	for name, limit := range map[string]float64{
		"maxTransferTimeRatio": l.MaxTransferTimeRatio,
		"minEfficiencyPct":     l.MinEfficiencyPct,
		"maxBufferDelayPct":    l.MaxBufferDelayPct,
	} {
		if limit > 0 {
			given[name] = limit
		}
	}
	return given
}

func buildRFC2889Config(cfg *modtypes.TestConfig) *dataplane.RFC2889Config {
	config := &dataplane.RFC2889Config{
		FrameSize:         cfg.FrameSize,
		DurationSec:       modtypes.SafeIntToUint32(cfg.Duration),
		WarmupSec:         modtypes.GetUint32Param(cfg.Params, "warmup_sec", defaultRFC2889WarmupSec),
		AcceptableLossPct: modtypes.GetFloat64Param(cfg.Params, "acceptable_loss_pct", 0.0),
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
	mss := segmentSize(cfg)
	return &dataplane.PathCheckConfig{
		TargetRateMbps: modtypes.GetFloat64Param(cfg.Params, "target_rate_mbps", DefaultTargetRate(cfg)),
		MinRTTMs:       modtypes.GetFloat64Param(cfg.Params, "min_rtt_ms", defaultPathCheckMinRTTMs),
		MaxRTTMs:       modtypes.GetFloat64Param(cfg.Params, "max_rtt_ms", defaultPathCheckMaxRTTMs),
		// 0 is "unset" for these four.
		RWNDSize: cmp.Or(modtypes.GetUint32Param(cfg.Params, "rwnd_size", 0), defaultPathCheckRWND),
		DurationSec: cmp.Or(modtypes.SafeIntToUint32(cfg.Duration),
			modtypes.GetUint32Param(cfg.Params, "duration_sec", 0), defaultPathCheckDuration),
		ParallelStreams: cmp.Or(modtypes.GetUint32Param(cfg.Params, "parallel_streams", 0), 1),
		MSS:             mss,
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
