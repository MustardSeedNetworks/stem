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

// RunProbeTest sends UDP probes at an interval and measures what comes back.
func (c *Context) RunProbeTest(cfg *ProbeConfig) (*ProbeResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cCfg C.probe_config_t
	C.probe_default_config(&cCfg)
	if cfg != nil {
		cCfg.frame_size = C.uint32_t(cfg.FrameSize)
		cCfg.count = C.uint32_t(cfg.Count)
		cCfg.interval_ms = C.uint32_t(cfg.IntervalMs)
	}

	var cResult C.probe_result_t
	ret := C.probe_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("UDP probe", ret); err != nil {
		return nil, err
	}

	sent, received := uint64(cResult.frames_sent), uint64(cResult.frames_received)
	return &ProbeResult{
		FramesSent:     sent,
		FramesReceived: received,
		FramesLost:     sent - min(sent, received),
		LossPct:        float64(cResult.loss_pct),
		RTTSamples:     uint64(cResult.rtt_samples),
		Untimed:        uint64(cResult.untimed),
		RTTMinUs:       float64(cResult.rtt_min_us),
		RTTAvgUs:       float64(cResult.rtt_avg_us),
		RTTMaxUs:       float64(cResult.rtt_max_us),
		RTTRangeUs:     float64(cResult.rtt_max_us - cResult.rtt_min_us),
		Method:         methodProbe,
	}, nil
}
