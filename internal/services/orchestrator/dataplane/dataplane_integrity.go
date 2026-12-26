//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lbpf

#include "rfc2544.h"
#include "stem_integrity.h"
*/
import "C"

import "fmt"

// RunIntegrityTrial sends frames with a known pattern and compares each bit of what the
// reflector sends back.
func (c *Context) RunIntegrityTrial(cfg *IntegrityConfig) (*IntegrityResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	const test = "data integrity trial"
	var r C.integrity_result_t
	ret := C.run_integrity_trial(c.ctx, C.uint32_t(cfg.FrameSize), C.double(cfg.RatePct),
		C.uint32_t(cfg.DurationSec), C.uint32_t(cfg.WarmupSec), &r)
	// Before the counts are judged: without its program or its link, every frame is missing.
	if err := c.testError(test, ret); err != nil {
		return nil, err
	}
	switch {
	case r.sent == 0:
		return nil, fmt.Errorf("%s: %w", test, ErrNoTrialsRun)
	case r.arrived == 0:
		return nil, fmt.Errorf("%s: %w", test, ErrNoFramesReturned)
	}
	return &IntegrityResult{
		FramesSent:       uint64(r.sent),
		FramesArrived:    uint64(r.arrived),
		Duplicates:       uint64(r.duplicates),
		FramesChanged:    uint64(r.changed),
		FramesUnreadable: uint64(r.unreadable),
		BitsCompared:     uint64(r.bits_compared),
		BitsWrong:        uint64(r.bits_wrong),
		FramesMissing:    uint64(r.missing),
		FramesLost:       uint64(r.lost),
		LossOrigin:       newLossOrigin(r.loss),
		DroppedHere:      countIfKnown(r.dropped_here),
		ChecksumErrors:   countIfKnown(r.checksum_errors),
		ElapsedSec:       float64(r.elapsed_sec),
	}, nil
}

func newLossOrigin(loss C.loss_verdict_t) LossOrigin {
	switch loss {
	case C.LOSS_NONE:
		return LossNone
	case C.LOSS_ON_THE_WAY:
		return LossOnTheWay
	case C.LOSS_PERHAPS_HERE:
		return LossPerhapsHere
	default:
		return LossUnknown
	}
}

func countIfKnown(count C.port_count_t) *uint64 {
	if !count.known {
		return nil
	}
	return new(uint64(count.frames))
}
