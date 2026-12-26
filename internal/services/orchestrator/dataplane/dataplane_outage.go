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

import "fmt"

// RunBackToBackTest finds the longest burst that comes back whole, trials times.
func (c *Context) RunBackToBackTest(trials uint32) (*BackToBackResultCLI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var r C.burst_result_t
	ret := C.rfc2544_back_to_back_test(c.ctx, C.uint32_t(c.frameSize), C.uint32_t(trials), &r)
	if err := c.testError("back-to-back test", ret); err != nil {
		return nil, err
	}
	return &BackToBackResultCLI{
		FrameSize:          uint32(r.frame_size),
		MeanBurstFrames:    float64(r.mean_burst),
		MinBurstFrames:     uint64(r.min_burst),
		MaxBurstFrames:     uint64(r.max_burst),
		LongestTriedFrames: uint64(r.longest_tried),
		Trials:             uint32(r.trials),
		TrialsWithout:      uint32(r.trials_without),
		FramesSent:         uint64(r.frames_sent),
		FramesReceived:     uint64(r.frames_recv),
		HostDrops:          uint64(r.host_drops),
		GeneratorLimited:   bool(r.generator_limited),
		LowerBound:         bool(r.lower_bound),
		NearLineRate:       bool(r.near_line_rate),
		LineSharePct:       float64(r.line_share_pct),
		BurstsResent:       uint32(r.bursts_resent),
		EarlyLossFrame:     uint64(r.early_loss),
		Method:             methodBackToBack,
	}, nil
}

// RunSystemRecoveryTest times a device's recovery from overload, trials times.
func (c *Context) RunSystemRecoveryTest(trials uint32) (*RecoveryResultCLI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var r C.recovery_result_t
	ret := C.rfc2544_system_recovery_test(c.ctx, C.uint32_t(c.frameSize), C.uint32_t(trials), &r)
	if err := c.testError("system recovery test", ret); err != nil {
		return nil, err
	}
	if bool(r.unanswered) {
		return nil, fmt.Errorf("system recovery test %w", ErrNoFramesReturned)
	}
	return &RecoveryResultCLI{
		FrameSize:        uint32(r.frame_size),
		ThroughputPct:    float64(r.throughput_pct),
		OverloadRatePct:  float64(r.overload_rate_pct),
		ReducedRatePct:   float64(r.reduced_rate_pct),
		OverloadSec:      uint32(r.overload_sec),
		WatchSec:         uint32(r.watch_sec),
		RecoveryTimeMs:   float64(r.recovery_time_ms),
		RecoveryMinMs:    float64(r.recovery_min_ms),
		RecoveryMaxMs:    float64(r.recovery_max_ms),
		ResolutionMs:     float64(r.resolution_ms),
		Trials:           uint32(r.trials),
		Unrecovered:      uint32(r.unrecovered),
		FramesSent:       uint64(r.frames_sent),
		FramesReceived:   uint64(r.frames_returned),
		HostDrops:        uint64(r.host_drops),
		GeneratorLimited: bool(r.generator_limited),
		Paused:           bool(r.paused),
		Method:           methodRecovery,
	}, nil
}

// RunResetTest times the outage while the operator resets the device.
func (c *Context) RunResetTest() (*ResetResultCLI, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var r C.reset_result_t
	ret := C.rfc2544_reset_test(c.ctx, C.uint32_t(c.frameSize), &r)
	if err := c.testError("reset test", ret); err != nil {
		return nil, err
	}
	if bool(r.unanswered) {
		return nil, fmt.Errorf("reset test %w", ErrNoFramesReturned)
	}
	return &ResetResultCLI{
		FrameSize:        uint32(r.frame_size),
		ThroughputPct:    float64(r.throughput_pct),
		ResetSeen:        bool(r.reset_seen),
		Resumed:          bool(r.resumed),
		LongestGapMs:     float64(r.longest_gap_ms),
		ResolutionMs:     float64(r.resolution_ms),
		FramesSent:       uint64(r.frames_sent),
		FramesReceived:   uint64(r.frames_returned),
		FramesLost:       uint64(r.frames_lost),
		HostDrops:        uint64(r.host_drops),
		GeneratorLimited: bool(r.generator_limited),
		Method:           methodReset,
	}, nil
}
