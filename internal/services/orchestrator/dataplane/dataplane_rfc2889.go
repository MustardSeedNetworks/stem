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

// RunRFC2889ForwardingTest executes RFC 2889 forwarding rate test.
func (c *Context) RunRFC2889ForwardingTest(cfg *RFC2889Config) (*RFC2889ForwardingResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cCfg C.rfc2889_config_t
	C.rfc2889_default_config(&cCfg)
	fillRFC2889Config(&cCfg, cfg)

	var cResult C.rfc2889_fwd_result_t
	ret := C.rfc2889_forwarding_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("RFC 2889 forwarding test", ret); err != nil {
		return nil, err
	}

	return &RFC2889ForwardingResult{
		FrameSize:         uint32(cResult.frame_size),
		PortCount:         uint32(cResult.port_count),
		Pattern:           uint32(cResult.pattern),
		MaxRatePct:        float64(cResult.max_rate_pct),
		MaxRateFps:        float64(cResult.max_rate_fps),
		AggregateRateMbps: float64(cResult.aggregate_rate_mbps),
		OfferedRatePct:    float64(cResult.offered_rate_pct),
		GeneratorLimited:  bool(cResult.generator_limited),
		FramesTx:          uint64(cResult.frames_tx),
		FramesRx:          uint64(cResult.frames_rx),
	}, nil
}

// RunRFC2889CachingTest executes RFC 2889 address caching test.
func (c *Context) RunRFC2889CachingTest(cfg *RFC2889Config) (*RFC2889CachingResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cCfg C.rfc2889_config_t
	C.rfc2889_default_config(&cCfg)
	fillRFC2889Config(&cCfg, cfg)

	var cResult C.rfc2889_cache_result_t
	ret := C.rfc2889_caching_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("RFC 2889 caching test", ret); err != nil {
		return nil, err
	}

	return &RFC2889CachingResult{
		FrameSize:       uint32(cResult.frame_size),
		AddressesTested: uint32(cResult.addresses_tested),
		AddressesCached: uint32(cResult.addresses_cached),
		CacheCapacity:   uint32(cResult.cache_capacity),
		LearningTimeMs:  float64(cResult.learning_time_ms),
		OverflowLossPct: float64(cResult.overflow_loss_pct),
	}, nil
}

// RunRFC2889LearningTest executes RFC 2889 address learning test.
func (c *Context) RunRFC2889LearningTest(cfg *RFC2889Config) (*RFC2889LearningResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cCfg C.rfc2889_config_t
	C.rfc2889_default_config(&cCfg)
	fillRFC2889Config(&cCfg, cfg)

	var cResult C.rfc2889_learning_result_t
	ret := C.rfc2889_learning_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("RFC 2889 learning test", ret); err != nil {
		return nil, err
	}

	return &RFC2889LearningResult{
		FrameSize:           uint32(cResult.frame_size),
		LearningRateFps:     float64(cResult.learning_rate_fps),
		AddressesLearned:    uint32(cResult.addresses_learned),
		LearningTimeMs:      float64(cResult.learning_time_ms),
		VerificationFrames:  uint32(cResult.verification_frames),
		VerificationLossPct: float64(cResult.verification_loss_pct),
	}, nil
}

// RunRFC2889BroadcastTest executes RFC 2889 broadcast forwarding test.
func (c *Context) RunRFC2889BroadcastTest(cfg *RFC2889Config) (*RFC2889BroadcastResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cCfg C.rfc2889_config_t
	C.rfc2889_default_config(&cCfg)
	fillRFC2889Config(&cCfg, cfg)

	var cResult C.rfc2889_broadcast_result_t
	ret := C.rfc2889_broadcast_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("RFC 2889 broadcast test", ret); err != nil {
		return nil, err
	}

	return &RFC2889BroadcastResult{
		FrameSize:         uint32(cResult.frame_size),
		IngressPorts:      uint32(cResult.ingress_ports),
		EgressPorts:       uint32(cResult.egress_ports),
		BroadcastRateFps:  float64(cResult.broadcast_rate_fps),
		BroadcastRateMbps: float64(cResult.broadcast_rate_mbps),
		FramesTx:          uint64(cResult.frames_tx),
		FramesRx:          uint64(cResult.frames_rx),
		ReplicationFactor: float64(cResult.replication_factor),
	}, nil
}

// RunRFC2889CongestionTest executes RFC 2889 congestion control test.
func (c *Context) RunRFC2889CongestionTest(cfg *RFC2889Config) (*RFC2889CongestionResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cCfg C.rfc2889_config_t
	C.rfc2889_default_config(&cCfg)
	fillRFC2889Config(&cCfg, cfg)

	var cResult C.rfc2889_congestion_result_t
	ret := C.rfc2889_congestion_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("RFC 2889 congestion test", ret); err != nil {
		return nil, err
	}

	return &RFC2889CongestionResult{
		FrameSize:            uint32(cResult.frame_size),
		OverloadRatePct:      float64(cResult.overload_rate_pct),
		FramesTx:             uint64(cResult.frames_tx),
		FramesRx:             uint64(cResult.frames_rx),
		FramesDropped:        uint64(cResult.frames_dropped),
		HeadOfLineBlocking:   float64(cResult.head_of_line_blocking),
		BackpressureObserved: bool(cResult.backpressure_observed),
		PauseFramesRx:        uint64(cResult.pause_frames_rx),
	}, nil
}

func fillRFC2889Config(cCfg *C.rfc2889_config_t, cfg *RFC2889Config) {
	if cfg == nil {
		return
	}
	if cfg.FrameSize > 0 {
		cCfg.frame_size = C.uint32_t(cfg.FrameSize)
	}
	if cfg.DurationSec > 0 {
		cCfg.trial_duration_sec = C.uint32_t(cfg.DurationSec)
	}
	if cfg.WarmupSec > 0 {
		cCfg.warmup_sec = C.uint32_t(cfg.WarmupSec)
	}
	if cfg.AddressCount > 0 {
		cCfg.address_count = C.uint32_t(cfg.AddressCount)
	}
	if cfg.AcceptableLossPct > 0 {
		cCfg.acceptable_loss_pct = C.double(cfg.AcceptableLossPct)
	}
	if cfg.PortCount > 0 {
		cCfg.port_count = C.uint32_t(cfg.PortCount)
	}
	if cfg.Pattern > 0 {
		cCfg.pattern = C.traffic_pattern_t(cfg.Pattern)
	}
}
