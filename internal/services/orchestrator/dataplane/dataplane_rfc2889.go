//go:build cgo && linux

package dataplane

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

// RunRFC2889ForwardingTest measures the throughput and forwarding rates between
// the test master's port and the reflector's.
func (c *Context) RunRFC2889ForwardingTest(cfg *RFC2889Config) (*RFC2889ForwardingResult, error) {
	measured, err := c.runRFC2889("RFC 2889 forwarding test", cRFC2889Config(cfg))
	if err != nil {
		return nil, err
	}
	result := rfc2889Forwarding(measured)
	result.Method = methodRFC2889
	return &result, nil
}

// RunRFC2889BroadcastTest measures the same rates for broadcast frames of the
// paired session, which key marks, and the latency of single ones.
func (c *Context) RunRFC2889BroadcastTest(cfg *RFC2889Config, key [16]byte) (*RFC2889BroadcastResult, error) {
	cCfg := cRFC2889Config(cfg)
	cCfg.broadcast = C.bool(true)
	for i, b := range key {
		cCfg.session_key[i] = C.uint8_t(b)
	}
	measured, err := c.runRFC2889("RFC 2889 broadcast test", cCfg)
	if err != nil {
		return nil, err
	}
	result := &RFC2889BroadcastResult{
		RFC2889ForwardingResult: rfc2889Forwarding(measured),
		LatencyFrames:           uint32(measured.latency_frames),
		LatencyMinUs:            float64(measured.latency_min_us),
		LatencyAvgUs:            float64(measured.latency_avg_us),
		LatencyMaxUs:            float64(measured.latency_max_us),
	}
	result.Method = methodRFC2889Broadcast
	return result, nil
}

func (c *Context) runRFC2889(name string, cfg C.rfc2889_config_t) (C.rfc2889_fwd_result_t, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var measured C.rfc2889_fwd_result_t
	ret := C.rfc2889_forwarding_test(c.ctx, &cfg, &measured)
	return measured, c.testError(name, ret)
}

func rfc2889Forwarding(r C.rfc2889_fwd_result_t) RFC2889ForwardingResult {
	return RFC2889ForwardingResult{
		FrameSize:               uint32(r.frame_size),
		ThroughputFps:           float64(r.throughput_fps),
		ThroughputPct:           float64(r.throughput_pct),
		ThroughputMbps:          float64(r.throughput_mbps),
		OfferedRatePct:          float64(r.offered_rate_pct),
		GeneratorLimited:        bool(r.generator_limited),
		MaxForwardingFps:        float64(r.max_forwarding_fps),
		MaxForwardingOfferedFps: float64(r.max_forwarding_offered_fps),
		FullLoadForwardingFps:   float64(r.frmol_fps),
		FullLoadOfferedFps:      float64(r.frmol_offered_fps),
		FramesTx:                uint64(r.frames_tx),
		FramesRx:                uint64(r.frames_rx),
	}
}

// cRFC2889Config is the dataplane's own configuration with cfg applied over it.
func cRFC2889Config(cfg *RFC2889Config) C.rfc2889_config_t {
	var cCfg C.rfc2889_config_t
	C.rfc2889_default_config(&cCfg)
	if cfg == nil {
		return cCfg
	}
	if cfg.FrameSize > 0 {
		cCfg.frame_size = C.uint32_t(cfg.FrameSize)
	}
	if cfg.DurationSec > 0 {
		cCfg.trial_duration_sec = C.uint32_t(cfg.DurationSec)
	}
	cCfg.warmup_sec = C.uint32_t(cfg.WarmupSec)
	cCfg.acceptable_loss_pct = C.double(cfg.AcceptableLossPct)
	return cCfg
}
