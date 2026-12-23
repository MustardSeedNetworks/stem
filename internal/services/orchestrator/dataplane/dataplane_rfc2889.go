//go:build cgo && linux

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lxdp -lbpf

#include <stdlib.h>
#include <stdint.h>
#include <stdbool.h>
#include "rfc2544.h"
*/
import "C"

// RunRFC2889ForwardingTest measures the throughput and forwarding rates between
// the test master's port and the reflector's.
func (c *Context) RunRFC2889ForwardingTest(cfg *RFC2889Config) (*RFC2889ForwardingResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cRFC2889Config(cfg)

	var cResult C.rfc2889_fwd_result_t
	ret := C.rfc2889_forwarding_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("RFC 2889 forwarding test", ret); err != nil {
		return nil, err
	}

	return &RFC2889ForwardingResult{
		FrameSize:               uint32(cResult.frame_size),
		ThroughputFps:           float64(cResult.throughput_fps),
		ThroughputPct:           float64(cResult.throughput_pct),
		ThroughputMbps:          float64(cResult.throughput_mbps),
		OfferedRatePct:          float64(cResult.offered_rate_pct),
		GeneratorLimited:        bool(cResult.generator_limited),
		MaxForwardingFps:        float64(cResult.max_forwarding_fps),
		MaxForwardingOfferedFps: float64(cResult.max_forwarding_offered_fps),
		FullLoadForwardingFps:   float64(cResult.frmol_fps),
		FullLoadOfferedFps:      float64(cResult.frmol_offered_fps),
		FramesTx:                uint64(cResult.frames_tx),
		FramesRx:                uint64(cResult.frames_rx),
		Method:                  methodRFC2889,
	}, nil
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
