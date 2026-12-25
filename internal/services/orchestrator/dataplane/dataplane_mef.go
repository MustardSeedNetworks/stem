//go:build cgo && linux

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lbpf

#include <stdlib.h>
#include <stdint.h>
#include <stdbool.h>
#include <string.h>
#include "rfc2544.h"
*/
import "C"

const (
	mefServiceIDMaxLength = 31
	kilobitsPerMegabit    = 1000
)

// RunMEFConfigTest executes MEF configuration test.
func (c *Context) RunMEFConfigTest(cfg *MEFConfig) (*MEFConfigResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cMEFConfig(cfg)

	var cResult C.mef_config_result_t
	ret := C.mef_config_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("MEF config test", ret); err != nil {
		return nil, err
	}

	return newMEFConfigResult(&cResult), nil
}

// RunMEFPerfTest executes MEF performance test.
func (c *Context) RunMEFPerfTest(cfg *MEFConfig) (*MEFPerfResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cMEFConfig(cfg)

	var cResult C.mef_perf_result_t
	ret := C.mef_perf_test(c.ctx, &cCfg, &cResult)
	if err := c.testError("MEF performance test", ret); err != nil {
		return nil, err
	}

	return newMEFPerfResult(&cResult), nil
}

// RunMEFFullTest runs the MEF configuration test and, when it passes, the
// performance test. The performance result is nil when it did not run.
func (c *Context) RunMEFFullTest(cfg *MEFConfig) (*MEFConfigResult, *MEFPerfResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cCfg := cMEFConfig(cfg)

	var cConfig C.mef_config_result_t
	var cPerf C.mef_perf_result_t
	ret := C.mef_full_test(c.ctx, &cCfg, &cConfig, &cPerf)
	if err := c.testError("MEF full test", ret); err != nil {
		return nil, nil, err
	}

	config := newMEFConfigResult(&cConfig)
	if !bool(cConfig.overall_passed) {
		return config, nil, nil
	}
	return config, newMEFPerfResult(&cPerf), nil
}

// cMEFConfig is the dataplane's own configuration with cfg applied over it.
func cMEFConfig(cfg *MEFConfig) C.mef_config_t {
	var cCfg C.mef_config_t
	C.mef_default_config(&cCfg)
	fillMEFConfig(&cCfg, cfg)
	return cCfg
}

func fillMEFConfig(cCfg *C.mef_config_t, cfg *MEFConfig) {
	if cfg == nil {
		return
	}
	fillMEFServiceID(cCfg, cfg.ServiceID)
	if cfg.CIRMbps > 0 {
		cCfg.cir_kbps = C.uint32_t(cfg.CIRMbps * kilobitsPerMegabit)
	}
	// A zero threshold is the strictest one, not a request for the default
	// (#2494): a service asked to lose nothing was judged against 0.1 %.
	cCfg.sla.mfd_threshold_us = C.double(cfg.MFDThresholdUs)
	cCfg.sla.fdr_threshold_us = C.double(cfg.FDRThresholdUs)
	cCfg.sla.flr_threshold_pct = C.double(cfg.FLRThresholdPct)
	if cfg.ConfigDurationSec > 0 {
		cCfg.config_test_duration_sec = C.uint32_t(cfg.ConfigDurationSec)
	}
	if cfg.PerfDurationSec > 0 {
		cCfg.perf_test_duration_sec = C.uint32_t(cfg.PerfDurationSec)
	}
	if cfg.FrameSize > 0 {
		cCfg.frame_size = C.uint32_t(cfg.FrameSize)
	}
}

func fillMEFServiceID(cCfg *C.mef_config_t, serviceID string) {
	if serviceID == "" {
		return
	}
	idBytes := []byte(serviceID)
	for i := range min(len(idBytes), mefServiceIDMaxLength) {
		cCfg.service_id[i] = C.char(idBytes[i])
	}
	cCfg.service_id[mefServiceIDMaxLength] = 0
}

func newMEFConfigResult(cResult *C.mef_config_result_t) *MEFConfigResult {
	result := &MEFConfigResult{
		ServiceID: C.GoString(&cResult.service_id[0]),
		NumSteps:  uint32(cResult.num_steps),
	}

	numSteps := min(int(cResult.num_steps), len(result.Steps))

	for i := range numSteps {
		step := cResult.steps[i]
		result.Steps[i] = MEFStepResult{
			StepPct:          uint32(step.step_pct),
			Method:           methodMEF,
			TargetRateMbps:   float64(step.target_rate_mbps),
			OfferedRateMbps:  float64(step.offered_rate_mbps),
			ReceivedRateMbps: float64(step.received_rate_mbps),
			GeneratorLimited: bool(step.generator_limited),
			HostExplains:     bool(step.host_explains),
			FramesTx:         uint64(step.frames_tx),
			FramesRx:         uint64(step.frames_rx),
			MFDUs:            float64(step.mfd_us),
			FDMinUs:          float64(step.fd_min_us),
			FDMaxUs:          float64(step.fd_max_us),
			FDRUs:            float64(step.fdr_us),
			FramesTimed:      uint64(step.frames_timed),
			FramesUntimed:    uint64(step.frames_untimed),
			FLRPct:           float64(step.flr_pct),
			HostStallMaxMs:   float64(step.host_stall_max_ms),
			FirstAttempt:     newFirstAttempt(step.first_attempt),
			Limits: serviceMarks(
				load{
					sent: uint64(step.frames_tx), short: bool(step.generator_limited),
					explained: bool(step.host_explains),
				},
				bool(step.flr_passed), bool(step.mfd_passed), bool(step.fdr_passed),
				uint64(step.frames_timed), uint64(step.frames_untimed),
			),
		}
	}

	return result
}

func newMEFPerfResult(cResult *C.mef_perf_result_t) *MEFPerfResult {
	return &MEFPerfResult{
		ServiceID:        C.GoString(&cResult.service_id[0]),
		DurationSec:      uint32(cResult.duration_sec),
		FramesTx:         uint64(cResult.frames_tx),
		FramesRx:         uint64(cResult.frames_rx),
		Method:           methodMEF,
		TargetRateMbps:   float64(cResult.target_rate_mbps),
		OfferedRateMbps:  float64(cResult.offered_rate_mbps),
		ReceivedRateMbps: float64(cResult.received_rate_mbps),
		GeneratorLimited: bool(cResult.generator_limited),
		HostExplains:     bool(cResult.host_explains),
		FDMinUs:          float64(cResult.fd_min_us),
		MFDUs:            float64(cResult.mfd_us),
		FDMaxUs:          float64(cResult.fd_max_us),
		FDRUs:            float64(cResult.fdr_us),
		FramesTimed:      uint64(cResult.frames_timed),
		FramesUntimed:    uint64(cResult.frames_untimed),
		FLRPct:           float64(cResult.flr_pct),
		HostStallMaxMs:   float64(cResult.host_stall_max_ms),
		Limits: serviceMarks(
			load{
				sent: uint64(cResult.frames_tx), short: bool(cResult.generator_limited),
				explained: bool(cResult.host_explains),
			},
			bool(cResult.flr_passed), bool(cResult.mfd_passed), bool(cResult.fdr_passed),
			uint64(cResult.frames_timed), uint64(cResult.frames_untimed),
		),
	}
}
