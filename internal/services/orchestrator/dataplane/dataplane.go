//go:build cgo && linux

// Package dataplane provides CGO bindings to the C test master dataplane.
//
// This package wraps the high-performance C library for test execution,
// handling packet generation, timing, and result collection.
package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lxdp -lbpf

#include <stdlib.h>
#include <stdint.h>
#include <stdbool.h>
#include <string.h>
#include "rfc2544_internal.h"

typedef struct {
    rfc2544_ctx_t *ctx;
    int status;
} stem_rfc2544_init_result_t;
static stem_rfc2544_init_result_t stem_rfc2544_initialize(const char *interface) {
    stem_rfc2544_init_result_t result = {0};
    result.status = rfc2544_init(&result.ctx, interface);
    return result;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	interfaceNameMax = 63
)

// ErrNotSupported is defined for interface parity across build targets.
// in the CGO build since the dataplane is available.
var ErrNotSupported = errors.New("CGO dataplane not available on this platform")

// Context wraps the C rfc2544_ctx_t.
type Context struct {
	ctx       *C.rfc2544_ctx_t
	mu        sync.Mutex
	ctxMu     sync.RWMutex
	stats     Stats
	config    Config
	frameSize uint32
	frameMix  []modtypes.FrameMixEntry
	// initialUserNS is read once: a process never changes user namespace.
	initialUserNS bool
}

// NewContext creates a new RFC2544 test context.
func NewContext(iface string) (*Context, error) {
	cIface := C.CString(iface)
	defer C.free(unsafe.Pointer(cIface))

	result := C.stem_rfc2544_initialize(cIface)
	if result.status < 0 {
		return nil, fmt.Errorf("init failed: %d", result.status)
	}

	return &Context{ctx: result.ctx, initialUserNS: packetpath.InitialUserNamespace()}, nil
}

// Configure applies test configuration.
func (c *Context) Configure(cfg *Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ccfg := C.rfc2544_config_alloc_default()
	if ccfg == nil {
		return errors.New("allocate RFC 2544 configuration")
	}
	defer C.rfc2544_config_free(ccfg)

	// Copy interface name
	cIface := C.CString(cfg.Interface)
	defer C.free(unsafe.Pointer(cIface))
	C.strncpy(&ccfg._interface[0], cIface, interfaceNameMax)

	ccfg.line_rate = C.uint64_t(cfg.LineRate)
	ccfg.auto_detect_nic = C.bool(cfg.AutoDetect)
	ccfg.test_type = C.test_type_t(cfg.TestType)
	ccfg.frame_size = C.uint32_t(cfg.FrameSize)
	ccfg.include_jumbo = C.bool(cfg.IncludeJumbo)
	ccfg.trial_duration_sec = C.uint32_t(cfg.TrialDuration.Seconds())
	ccfg.warmup_sec = C.uint32_t(cfg.WarmupPeriod.Seconds())
	ccfg.initial_rate_pct = C.double(cfg.InitialRatePct)
	ccfg.resolution_pct = C.double(cfg.ResolutionPct)
	ccfg.max_iterations = C.uint32_t(cfg.MaxIterations)
	ccfg.acceptable_loss = C.double(cfg.AcceptableLoss)
	ccfg.measure_latency = C.bool(cfg.MeasureLatency)
	ccfg.use_pacing = C.bool(cfg.UsePacing)
	if cfg.Y1564StepDuration > 0 {
		ccfg.y1564.step_duration_sec = C.uint32_t(cfg.Y1564StepDuration.Seconds())
	}

	if cfg.LossStepPct > 0 {
		ccfg.loss_step_pct = C.double(cfg.LossStepPct)
	}

	if ret := C.rfc2544_configure(c.ctx, ccfg); ret < 0 {
		return fmt.Errorf("configure failed: %d", ret)
	}
	peer, err := resolvePeer(cfg.Interface, cfg.Peer, cfg.PeerPort)
	if err != nil {
		return err
	}
	if ret := C.rfc2544_set_peer(c.ctx, (*C.uint8_t)(&peer.remoteMAC[0]),
		(*C.uint8_t)(&peer.localIP[0]), (*C.uint8_t)(&peer.remoteIP[0]),
		C.uint16_t(peer.sourcePort), C.uint16_t(peer.remotePort)); ret < 0 {
		return fmt.Errorf("configure peer failed: %d", ret)
	}

	return nil
}

// Run starts the configured test.
func (c *Context) Run() error {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return errors.New("dataplane context is closed")
	}
	ret := C.rfc2544_run(c.ctx)
	if ret < 0 {
		return fmt.Errorf("run failed: %d", ret)
	}
	return nil
}

// Cancel stops a running test.
func (c *Context) Cancel() {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx != nil {
		C.rfc2544_cancel(c.ctx)
	}
}

// LineRateBps is the line rate a test on iface paces against, in bits per
// second.
func LineRateBps(iface string) uint64 {
	cIface := C.CString(iface)
	defer C.free(unsafe.Pointer(cIface))
	return uint64(C.rfc2544_get_line_rate(cIface))
}

// testError is why a dataplane test has no result, or nil when it has one. A
// cancelled test has none even when the dataplane returned success: its loops
// end early and leave the phases they never reached looking like passes.
func (c *Context) testError(test string, ret C.int) error {
	switch {
	case c.ctx != nil && bool(C.rfc2544_is_cancelled(c.ctx)):
		return fmt.Errorf("%s: %w", test, ErrCancelled)
	case ret < 0:
		return fmt.Errorf("%s failed: %d", test, ret)
	default:
		return nil
	}
}

// State returns the current test state.
func (c *Context) State() TestState {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return StateIdle
	}
	return TestState(C.rfc2544_get_state(c.ctx))
}

// PacketPath reports the packet path the test master's last run reached, and
// false before any run has prepared one.
func (c *Context) PacketPath() (packetpath.PacketPath, bool) {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return packetpath.PacketPath{}, false
	}
	var cPath C.stem_packet_path_t
	C.rfc2544_get_packet_path(c.ctx, &cPath)
	facts := packetpath.FactsFromC(unsafe.Pointer(&cPath))
	if facts.Path == packetpath.PathNone {
		return packetpath.PacketPath{}, false
	}
	return packetpath.FromFacts(facts, c.initialUserNS), true
}

// Close cleans up resources.
func (c *Context) Close() {
	c.ctxMu.Lock()
	defer c.ctxMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx != nil {
		C.rfc2544_cleanup(c.ctx)
		c.ctx = nil
	}
}

// RunCustomStreamTest executes a custom traffic stream.
func (c *Context) RunCustomStreamTest(cfg *TrafficGenConfig) (*TrafficGenResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	frameSize, ratePct, durationSec, warmupSec, streamID := customStreamParameters(cfg)

	signature := C.CString(C.TRAFFICGEN_SIGNATURE)
	defer C.free(unsafe.Pointer(signature))

	var cResult C.trial_result_t
	ret := C.run_trial_custom(c.ctx, C.uint32_t(frameSize), C.double(ratePct), C.uint32_t(durationSec),
		C.uint32_t(warmupSec), signature, C.uint32_t(streamID), &cResult)
	if err := c.testError("custom stream test", ret); err != nil {
		return nil, err
	}

	result := &TrafficGenResult{
		PacketsSent:  uint64(cResult.packets_sent),
		PacketsRecv:  uint64(cResult.packets_recv),
		BytesSent:    uint64(cResult.bytes_sent),
		LossPct:      float64(cResult.loss_pct),
		ElapsedSec:   float64(cResult.elapsed_sec),
		AchievedPPS:  float64(cResult.achieved_pps),
		AchievedMbps: float64(cResult.achieved_mbps),
		Latency:      newLatencyStats(cResult.latency),
	}
	if err := customStreamVerdict(*result); err != nil {
		return nil, err
	}
	return result, nil
}

// RunSystemRecoveryTest runs RFC 2544 Section 26.5 System Recovery test.
func (c *Context) RunSystemRecoveryTest(throughputPct float64, overloadSec uint32) (*RecoveryResultCLI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var result C.recovery_result_t

	ret := C.rfc2544_system_recovery_test(c.ctx, C.uint32_t(c.frameSize),
		C.double(throughputPct), C.uint32_t(overloadSec), &result)
	if err := c.testError("system recovery test", ret); err != nil {
		return nil, err
	}

	return &RecoveryResultCLI{
		FrameSize:       uint32(result.frame_size),
		OverloadRatePct: float64(result.overload_rate_pct),
		RecoveryRatePct: float64(result.recovery_rate_pct),
		OverloadSec:     uint32(result.overload_sec),
		RecoveryTimeMs:  float64(result.recovery_time_ms),
		FramesLost:      uint64(result.frames_lost),
		Trials:          uint32(result.trials),
	}, nil
}

// RunResetTest runs RFC 2544 Section 26.6 Reset test.
func (c *Context) RunResetTest() (*ResetResultCLI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var result C.reset_result_t

	ret := C.rfc2544_reset_test(c.ctx, C.uint32_t(c.frameSize), &result)
	if err := c.testError("reset test", ret); err != nil {
		return nil, err
	}

	return &ResetResultCLI{
		FrameSize:   uint32(result.frame_size),
		ResetTimeMs: float64(result.reset_time_ms),
		FramesLost:  uint64(result.frames_lost),
		Trials:      uint32(result.trials),
		ManualReset: bool(result.manual_reset),
	}, nil
}

// newLatencyStats copies one C latency block across the boundary. Three call
// sites spelled this out identically before.
func newLatencyStats(l C.latency_stats_t) LatencyStats {
	return LatencyStats{
		Count:              uint64(l.count),
		Untimed:            uint64(l.untimed),
		MinNs:              float64(l.min_ns),
		MaxNs:              float64(l.max_ns),
		AvgNs:              float64(l.avg_ns),
		JitterNs:           float64(l.jitter_ns),
		P50Ns:              float64(l.p50_ns),
		P95Ns:              float64(l.p95_ns),
		P99Ns:              float64(l.p99_ns),
		P999Ns:             float64(l.p999_ns),
		PercentileErrorPct: float64(l.percentile_error_pct),
	}
}

// cFrameMix copies a mix into the fixed array the dataplane reads, after
// checking it fits: the C side would refuse it, but only as a bare -EINVAL.
func cFrameMix(mix []modtypes.FrameMixEntry, minSize uint32) (C.imix_config_t, error) {
	var cMix C.imix_config_t
	if err := modtypes.ValidateFrameMix(mix, minSize); err != nil {
		return cMix, err
	}
	cMix.entry_count = C.uint32_t(len(mix))
	for i, entry := range mix {
		cMix.entries[i].frame_size = C.uint32_t(entry.Size)
		cMix.entries[i].weight = C.uint32_t(entry.Weight)
	}
	return cMix, nil
}

// Internal wrappers for the existing methods.
func (c *Context) runThroughputTestInternal(frameSize uint32) ([]ThroughputResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	maxResults := 8
	results := make([]C.throughput_result_t, maxResults)
	var count C.uint32_t

	var ret C.int
	if c.frameMix != nil {
		cMix, err := cFrameMix(c.frameMix, modtypes.MinFrameMixSize)
		if err != nil {
			return nil, err
		}
		ret = C.rfc2544_imix_throughput_test(c.ctx, &cMix, &results[0])
		count = 1
	} else {
		ret = C.rfc2544_throughput_test(c.ctx, C.uint32_t(frameSize), &results[0], &count)
	}
	if err := c.testError("throughput test", ret); err != nil {
		return nil, err
	}

	// MaxRate* are what the generator measurably put on the wire and
	// OfferedRatePct is the rate the binary search settled on; they are
	// separate fields because reporting the second as the first made a run
	// that carried ~110 pps claim 99.90 % of 10 Gbps (#1233).
	goResults := make([]ThroughputResult, count)
	for i := range int(count) {
		goResults[i] = ThroughputResult{
			FrameSize:        uint32(results[i].frame_size),
			AvgFrameSize:     float64(results[i].avg_frame_size),
			MaxRatePct:       float64(results[i].max_rate_pct),
			MaxRateMbps:      float64(results[i].max_rate_mbps),
			MaxRatePps:       float64(results[i].max_rate_pps),
			OfferedRatePct:   float64(results[i].offered_rate_pct),
			GeneratorLimited: bool(results[i].generator_limited),
			FramesTested:     uint64(results[i].frames_tested),
			FramesReceived:   uint64(results[i].frames_received),
			Iterations:       uint32(results[i].iterations),
		}
	}

	return goResults, nil
}

func (c *Context) runLatencyTestInternal(frameSize uint32, loadPct float64) (*LatencyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var result C.latency_result_t
	var ret C.int
	if c.frameMix != nil {
		cMix, err := cFrameMix(c.frameMix, modtypes.MinFrameMixSize)
		if err != nil {
			return nil, err
		}
		ret = C.rfc2544_imix_latency_test(c.ctx, &cMix, C.double(loadPct), &result)
	} else {
		ret = C.rfc2544_latency_test(c.ctx, C.uint32_t(frameSize), C.double(loadPct), &result)
	}
	if err := c.testError("latency test", ret); err != nil {
		return nil, err
	}

	return &LatencyResult{
		FrameSize:      uint32(result.frame_size),
		OfferedRatePct: float64(result.offered_rate_pct),
		Latency:        newLatencyStats(result.latency),
	}, nil
}

// maxFrameLossPoints holds the longest frame loss sweep: 100 % down to 10 % in
// the finest step the API accepts, 0.1 %, is 901 load levels.
const maxFrameLossPoints = 1000

func (c *Context) runFrameLossTestInternal(frameSize uint32) ([]FrameLossPoint, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	results := make([]C.frame_loss_point_t, maxFrameLossPoints)
	var count C.uint32_t

	ret := C.rfc2544_frame_loss_test(c.ctx, C.uint32_t(frameSize), &results[0], maxFrameLossPoints, &count)
	if err := c.testError("frame loss test", ret); err != nil {
		return nil, err
	}

	goResults := make([]FrameLossPoint, count)
	for i := range int(count) {
		goResults[i] = FrameLossPoint{
			OfferedRatePct: float64(results[i].offered_rate_pct),
			ActualRateMbps: float64(results[i].actual_rate_mbps),
			FramesSent:     uint64(results[i].frames_sent),
			FramesRecv:     uint64(results[i].frames_recv),
			LossPct:        float64(results[i].loss_pct),
		}
	}

	return goResults, nil
}

func (c *Context) runBackToBackTestInternal(frameSize uint32) (*BurstResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var result C.burst_result_t
	ret := C.rfc2544_back_to_back_test(c.ctx, C.uint32_t(frameSize), &result)
	if err := c.testError("back-to-back test", ret); err != nil {
		return nil, err
	}

	return &BurstResult{
		FrameSize:     uint32(result.frame_size),
		MaxBurst:      uint64(result.max_burst),
		BurstDuration: float64(result.burst_duration),
		Trials:        uint32(result.trials),
		FramesRecv:    uint64(result.frames_recv),
	}, nil
}
