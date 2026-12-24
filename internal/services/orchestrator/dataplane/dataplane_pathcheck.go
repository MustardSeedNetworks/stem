//go:build cgo && linux

package dataplane

import "github.com/MustardSeedNetworks/stem/internal/services/modtypes"

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lbpf

#include <stdlib.h>
#include <stdint.h>
#include <stdbool.h>
#include "rfc2544.h"
*/
import "C"

// RunPathCheckRTTTest checks the path's baseline RTT.
func (c *Context) RunPathCheckRTTTest(cfg *PathCheckConfig) (*PathRTTResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cPathCheckConfig(cfg)

	var cPath C.pathcheck_rtt_t
	ret := C.pathcheck_rtt_test(c.ctx, &cCfg, &cPath)
	if err := c.testError("path RTT check", ret); err != nil {
		return nil, err
	}

	path := newPathRTTResult(cPath)
	return &path, nil
}

// RunPathCheckThroughputTest checks the path at the target rate.
func (c *Context) RunPathCheckThroughputTest(cfg *PathCheckConfig) (*PathThroughputResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cPathCheckConfig(cfg)

	var cResult C.pathcheck_result_t
	ret := C.pathcheck_throughput_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("path throughput check", ret); err != nil {
		return nil, err
	}

	trial := load{
		sent: uint64(cResult.frames_tx), short: bool(cResult.generator_limited), explained: bool(cResult.host_explains),
	}
	limits := PathMarks{
		Rate:     trial.mark(bool(cResult.rate_passed)),
		Delivery: trial.mark(bool(cResult.delivery_passed)),
	}
	if trial.short { // The path cannot return a rate that was not sent.
		limits.Rate = modtypes.Unjudged(modtypes.SentTooLittle)
	}
	if cResult.window_limit_mbps > 0 { // Worked out from the baseline RTT, whatever was sent.
		limits.Window = load{sent: uint64(cResult.path.frames_tx)}.mark(bool(cResult.window_passed))
	}
	return &PathThroughputResult{
		Path:              newPathRTTResult(cResult.path),
		TargetRateMbps:    float64(cResult.target_rate_mbps),
		OfferedRateMbps:   float64(cResult.offered_rate_mbps),
		DeliveredRateMbps: float64(cResult.delivered_rate_mbps),
		WindowLimitMbps:   float64(cResult.window_limit_mbps),
		FramesTx:          uint64(cResult.frames_tx),
		FramesRx:          uint64(cResult.frames_rx),
		DeliveryPct:       float64(cResult.delivery_pct),
		LoadedRTTAvgMs:    float64(cResult.loaded_rtt_avg_ms),
		RTTRisePct:        float64(cResult.rtt_rise_pct),
		TestDurationMs:    uint32(cResult.test_duration_ms),
		GeneratorLimited:  bool(cResult.generator_limited),
		HostExplains:      bool(cResult.host_explains),
		Limits:            limits,
		Method:            methodPathCheck,
	}, nil
}

func newPathRTTResult(path C.pathcheck_rtt_t) PathRTTResult {
	light := load{sent: uint64(path.frames_tx)}
	samples, untimed := uint64(path.rtt_samples), uint64(path.untimed)
	return PathRTTResult{
		PacketBytes: uint32(path.packet_bytes),
		RTTMinMs:    float64(path.rtt_min_ms),
		RTTAvgMs:    float64(path.rtt_avg_ms),
		RTTMaxMs:    float64(path.rtt_max_ms),
		BDPBytes:    uint64(path.bdp_bytes),
		FramesTx:    uint64(path.frames_tx),
		RTTSamples:  samples,
		Untimed:     untimed,
		Limits: PathRTTMarks{
			MinRTT: light.timed(bool(path.min_rtt_passed), samples, untimed),
			MaxRTT: light.timed(bool(path.max_rtt_passed), samples, untimed),
		},
		Method: methodPathCheck,
	}
}

// cPathCheckConfig is cfg as the dataplane takes it. Every field is set: the
// certify module has applied the defaults, and a zero target or minimum RTT is
// a setting of its own.
func cPathCheckConfig(cfg *PathCheckConfig) C.pathcheck_config_t {
	var cCfg C.pathcheck_config_t
	C.pathcheck_default_config(&cCfg)
	if cfg == nil {
		return cCfg
	}
	cCfg.target_rate_mbps = C.double(cfg.TargetRateMbps)
	cCfg.min_rtt_ms = C.double(cfg.MinRTTMs)
	cCfg.max_rtt_ms = C.double(cfg.MaxRTTMs)
	cCfg.rwnd_size = C.uint32_t(cfg.RWNDSize)
	cCfg.test_duration_sec = C.uint32_t(cfg.DurationSec)
	cCfg.parallel_streams = C.uint32_t(cfg.ParallelStreams)
	cCfg.mss = C.uint32_t(cfg.MSS)
	return cCfg
}
