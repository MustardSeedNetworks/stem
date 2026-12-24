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

// RunTSNLatencyTest measures round-trip latency, its mean deviation and frame loss against their limits.
func (c *Context) RunTSNLatencyTest(cfg *TSNConfig) (*TSNLatencyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cTSNConfig(cfg)

	var cResult C.tsn_latency_result_t
	ret := C.tsn_latency_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("TSN latency test", ret); err != nil {
		return nil, err
	}

	trial := load{
		sent: uint64(cResult.frames_tx), short: bool(cResult.generator_limited), explained: bool(cResult.host_explains),
	}
	samples, untimed := uint64(cResult.samples), uint64(cResult.untimed)
	return &TSNLatencyResult{
		Samples:            samples,
		Untimed:            untimed,
		PercentileErrorPct: float64(cResult.percentile_error_pct),
		LatencyMinNs:       float64(cResult.latency_min_ns),
		LatencyAvgNs:       float64(cResult.latency_avg_ns),
		LatencyMaxNs:       float64(cResult.latency_max_ns),
		Latency99Ns:        float64(cResult.latency_99_ns),
		Latency999Ns:       float64(cResult.latency_999_ns),
		MeanDeviationNs:    float64(cResult.mean_dev_ns),
		TargetLoadPct:      float64(cResult.target_load_pct),
		OfferedLoadPct:     float64(cResult.offered_load_pct),
		GeneratorLimited:   bool(cResult.generator_limited),
		HostExplains:       bool(cResult.host_explains),
		FramesTx:           uint64(cResult.frames_tx),
		FramesRx:           uint64(cResult.frames_rx),
		LossPct:            float64(cResult.loss_pct),
		Limits: TSNMarks{
			MaxLatency:    trial.timed(bool(cResult.latency_passed), samples, untimed),
			MeanDeviation: trial.timed(bool(cResult.mean_dev_passed), samples, untimed),
			Loss:          trial.mark(bool(cResult.loss_passed)),
		},
	}, nil
}

// cTSNConfig is the dataplane's own configuration with cfg applied over it.
func cTSNConfig(cfg *TSNConfig) C.tsn_config_t {
	var cCfg C.tsn_config_t
	C.tsn_default_config(&cCfg)
	fillTSNConfig(&cCfg, cfg)
	return cCfg
}

func fillTSNConfig(cCfg *C.tsn_config_t, cfg *TSNConfig) {
	if cfg == nil {
		return
	}
	if cfg.DurationSec > 0 {
		cCfg.duration_sec = C.uint32_t(cfg.DurationSec)
	}
	if cfg.WarmupSec > 0 {
		cCfg.warmup_sec = C.uint32_t(cfg.WarmupSec)
	}
	if cfg.FrameSize > 0 {
		cCfg.frame_size = C.uint32_t(cfg.FrameSize)
	}
	// A zero limit is the strictest one, not a request for the default (#2494).
	cCfg.max_latency_ns = C.uint32_t(cfg.MaxLatencyNs)
	cCfg.max_mean_dev_ns = C.uint32_t(cfg.MaxMeanDeviationNs)
	cCfg.max_loss_pct = C.double(cfg.MaxLossPct)
}
