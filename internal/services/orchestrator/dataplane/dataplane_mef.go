//go:build cgo && linux

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lxdp -lbpf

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

	result := &MEFConfigResult{
		ServiceID:     C.GoString(&cResult.service_id[0]),
		NumSteps:      uint32(cResult.num_steps),
		OverallPassed: bool(cResult.overall_passed),
	}

	numSteps := min(int(cResult.num_steps), len(result.Steps))

	for i := range numSteps {
		step := cResult.steps[i]
		result.Steps[i] = MEFStepResult{
			StepPct:          uint32(step.step_pct),
			Method:           informationRates,
			TargetRateMbps:   float64(step.target_rate_mbps),
			OfferedRateMbps:  float64(step.offered_rate_mbps),
			ReceivedRateMbps: float64(step.received_rate_mbps),
			GeneratorLimited: bool(step.generator_limited),
			FramesTx:         uint64(step.frames_tx),
			FramesRx:         uint64(step.frames_rx),
			FDUs:             float64(step.fd_us),
			FDMinUs:          float64(step.fd_min_us),
			FDMaxUs:          float64(step.fd_max_us),
			FDVUs:            float64(step.fdv_us),
			FramesTimed:      uint64(step.frames_timed),
			FramesUntimed:    uint64(step.frames_untimed),
			FLRPct:           float64(step.flr_pct),
			Passed:           bool(step.passed),
		}
	}

	return result, nil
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

	return &MEFPerfResult{
		ServiceID:        C.GoString(&cResult.service_id[0]),
		DurationSec:      uint32(cResult.duration_sec),
		FramesTx:         uint64(cResult.frames_tx),
		FramesRx:         uint64(cResult.frames_rx),
		Method:           informationRates,
		TargetRateMbps:   float64(cResult.target_rate_mbps),
		OfferedRateMbps:  float64(cResult.offered_rate_mbps),
		ReceivedRateMbps: float64(cResult.received_rate_mbps),
		GeneratorLimited: bool(cResult.generator_limited),
		FDMinUs:          float64(cResult.fd_min_us),
		FDAvgUs:          float64(cResult.fd_avg_us),
		FDMaxUs:          float64(cResult.fd_max_us),
		FDVUs:            float64(cResult.fdv_us),
		FramesTimed:      uint64(cResult.frames_timed),
		FramesUntimed:    uint64(cResult.frames_untimed),
		FLRPct:           float64(cResult.flr_pct),
		AvailabilityPct:  float64(cResult.availability_pct),
		FDPassed:         bool(cResult.fd_passed),
		FDVPassed:        bool(cResult.fdv_passed),
		FLRPassed:        bool(cResult.flr_passed),
		AvailPassed:      bool(cResult.avail_passed),
		OverallPassed:    bool(cResult.overall_passed),
	}, nil
}

// RunMEFFullTest executes MEF configuration + performance tests.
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

	configResult := &MEFConfigResult{
		ServiceID:     C.GoString(&cConfig.service_id[0]),
		NumSteps:      uint32(cConfig.num_steps),
		OverallPassed: bool(cConfig.overall_passed),
	}
	for i := range len(configResult.Steps) {
		step := cConfig.steps[i]
		configResult.Steps[i] = MEFStepResult{
			StepPct:          uint32(step.step_pct),
			Method:           informationRates,
			TargetRateMbps:   float64(step.target_rate_mbps),
			OfferedRateMbps:  float64(step.offered_rate_mbps),
			ReceivedRateMbps: float64(step.received_rate_mbps),
			GeneratorLimited: bool(step.generator_limited),
			FramesTx:         uint64(step.frames_tx),
			FramesRx:         uint64(step.frames_rx),
			FDUs:             float64(step.fd_us),
			FDMinUs:          float64(step.fd_min_us),
			FDMaxUs:          float64(step.fd_max_us),
			FDVUs:            float64(step.fdv_us),
			FramesTimed:      uint64(step.frames_timed),
			FramesUntimed:    uint64(step.frames_untimed),
			FLRPct:           float64(step.flr_pct),
			Passed:           bool(step.passed),
		}
	}

	perfResult := &MEFPerfResult{
		ServiceID:        C.GoString(&cPerf.service_id[0]),
		DurationSec:      uint32(cPerf.duration_sec),
		FramesTx:         uint64(cPerf.frames_tx),
		FramesRx:         uint64(cPerf.frames_rx),
		Method:           informationRates,
		TargetRateMbps:   float64(cPerf.target_rate_mbps),
		OfferedRateMbps:  float64(cPerf.offered_rate_mbps),
		ReceivedRateMbps: float64(cPerf.received_rate_mbps),
		GeneratorLimited: bool(cPerf.generator_limited),
		FDMinUs:          float64(cPerf.fd_min_us),
		FDAvgUs:          float64(cPerf.fd_avg_us),
		FDMaxUs:          float64(cPerf.fd_max_us),
		FDVUs:            float64(cPerf.fdv_us),
		FramesTimed:      uint64(cPerf.frames_timed),
		FramesUntimed:    uint64(cPerf.frames_untimed),
		FLRPct:           float64(cPerf.flr_pct),
		AvailabilityPct:  float64(cPerf.availability_pct),
		FDPassed:         bool(cPerf.fd_passed),
		FDVPassed:        bool(cPerf.fdv_passed),
		FLRPassed:        bool(cPerf.flr_passed),
		AvailPassed:      bool(cPerf.avail_passed),
		OverallPassed:    bool(cPerf.overall_passed),
	}

	return configResult, perfResult, nil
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
	if cfg.CoS > 0 {
		cCfg.cos = C.mef_cos_t(cfg.CoS)
	}
	if cfg.CIRMbps > 0 {
		cCfg.bw_profile.cir_kbps = C.uint32_t(cfg.CIRMbps * kilobitsPerMegabit)
	}
	if cfg.EIRMbps > 0 {
		cCfg.bw_profile.eir_kbps = C.uint32_t(cfg.EIRMbps * kilobitsPerMegabit)
	}
	if cfg.CBSBytes > 0 {
		cCfg.bw_profile.cbs_bytes = C.uint32_t(cfg.CBSBytes)
	}
	if cfg.EBSBytes > 0 {
		cCfg.bw_profile.ebs_bytes = C.uint32_t(cfg.EBSBytes)
	}
	// A zero threshold is the strictest one, not a request for the default
	// (#2494): a service asked to lose nothing was judged against 0.1 %.
	cCfg.sla.fd_threshold_us = C.double(cfg.FDThresholdUs)
	cCfg.sla.fdv_threshold_us = C.double(cfg.FDVThresholdUs)
	cCfg.sla.flr_threshold_pct = C.double(cfg.FLRThresholdPct)
	cCfg.sla.availability_pct = C.double(cfg.AvailabilityPct)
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
