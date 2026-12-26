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

import "fmt"

// cY1564Service converts a service for the dataplane. Both Y.1564 tests send
// the same service, so they share one conversion.
func cY1564Service(service *Y1564Service) (C.y1564_service_t, error) {
	var cService C.y1564_service_t
	cService.service_id = C.uint32_t(service.ServiceID)
	cService.sla.cir_mbps = C.double(service.SLA.CIRMbps)
	cService.sla.eir_mbps = C.double(service.SLA.EIRMbps)
	cService.policing = C.bool(service.Policing)
	cService.sla.fd_threshold_ms = C.double(service.SLA.FDThresholdMs)
	cService.sla.fdv_threshold_ms = C.double(service.SLA.FDVThresholdMs)
	cService.sla.flr_threshold_pct = C.double(service.SLA.FLRThresholdPct)
	cService.frame_size = C.uint32_t(service.FrameSize)
	cService.enabled = C.bool(service.Enabled)
	if service.Emix != nil {
		emix, err := cFrameMix(service.Emix, C.EXTENDED_MIN_FRAME_SIZE)
		if err != nil {
			return cService, err
		}
		cService.emix = emix
	}

	// Copy service name (ensure null-termination)
	nameBytes := []byte(service.ServiceName)
	for i := 0; i < len(nameBytes) && i < 31; i++ {
		cService.service_name[i] = C.char(nameBytes[i])
	}
	cService.service_name[31] = 0 // Ensure null-termination
	return cService, nil
}

// RunY1564ConfigTest executes ITU-T Y.1564 Service Configuration Test.
func (c *Context) RunY1564ConfigTest(service *Y1564Service) (*Y1564ConfigResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cService, err := cY1564Service(service)
	if err != nil {
		return nil, err
	}

	var cResult C.y1564_config_result_t
	ret := C.y1564_config_test(c.ctx, &cService, &cResult)
	if err = c.testError("Y.1564 config test", ret); err != nil {
		return nil, err
	}

	result := &Y1564ConfigResult{
		ServiceID: uint32(cResult.service_id),
		Excess:    newY1564RateCheck(cResult.excess),
		Policing:  newY1564RateCheck(cResult.policing),
	}

	for i := range len(result.Steps) {
		result.Steps[i] = Y1564StepResult{
			Step:               uint32(cResult.steps[i].step),
			OfferedRatePct:     float64(cResult.steps[i].offered_rate_pct),
			TargetRateMbps:     float64(cResult.steps[i].target_rate_mbps),
			OfferedRateMbps:    float64(cResult.steps[i].offered_rate_mbps),
			ReceivedRateMbps:   float64(cResult.steps[i].received_rate_mbps),
			GeneratorLimited:   bool(cResult.steps[i].generator_limited),
			HostExplains:       bool(cResult.steps[i].host_explains),
			FramesTx:           uint64(cResult.steps[i].frames_tx),
			FramesRx:           uint64(cResult.steps[i].frames_rx),
			FLRPct:             float64(cResult.steps[i].flr_pct),
			FDAvgMs:            float64(cResult.steps[i].fd_avg_ms),
			FDMinMs:            float64(cResult.steps[i].fd_min_ms),
			FDMaxMs:            float64(cResult.steps[i].fd_max_ms),
			Method:             methodY1564,
			FDVMs:              float64(cResult.steps[i].fdv_ms),
			FramesTimed:        uint64(cResult.steps[i].frames_timed),
			FramesUntimed:      uint64(cResult.steps[i].frames_untimed),
			PercentileErrorPct: float64(cResult.steps[i].percentile_error_pct),
			HostStallMaxMs:     float64(cResult.steps[i].host_stall_max_ms),
			HostLimited:        bool(cResult.steps[i].host_limited),
			DelayMeasured:      bool(cResult.steps[i].delay_measured),
			FirstAttempt:       newFirstAttempt(cResult.steps[i].first_attempt),
			Limits: serviceMarks(
				load{
					sent: uint64(cResult.steps[i].frames_tx), short: bool(cResult.steps[i].generator_limited),
					explained: bool(cResult.steps[i].host_explains),
				},
				bool(cResult.steps[i].flr_pass), bool(cResult.steps[i].fd_pass), bool(cResult.steps[i].fdv_pass),
				uint64(cResult.steps[i].frames_timed), uint64(cResult.steps[i].frames_untimed),
			),
		}
	}

	return result, nil
}

// RunY1564PerfTest executes the ITU-T Y.1564 Service Performance Test, with all services on
// the line at once. The results come in the services' order.
func (c *Context) RunY1564PerfTest(services []*Y1564Service, durationSec uint32) ([]*Y1564PerfResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cServices [C.Y1564_MAX_SERVICES]C.y1564_service_t
	if len(services) == 0 || len(services) > len(cServices) {
		return nil, fmt.Errorf("a Y.1564 test takes 1 to %d services, not %d", len(cServices), len(services))
	}
	for i, service := range services {
		cService, err := cY1564Service(service)
		if err != nil {
			return nil, fmt.Errorf("service %d: %w", service.ServiceID, err)
		}
		cServices[i] = cService
	}

	var cResults [C.Y1564_MAX_SERVICES]C.y1564_perf_result_t
	ret := C.y1564_perf_test(c.ctx, &cServices[0], C.uint32_t(len(services)), C.uint32_t(durationSec), &cResults[0])
	if err := c.testError("Y.1564 perf test", ret); err != nil {
		return nil, err
	}

	results := make([]*Y1564PerfResult, len(services))
	for i := range results {
		results[i] = newY1564PerfResult(&cResults[i])
	}
	return results, nil
}

func newY1564PerfResult(cResult *C.y1564_perf_result_t) *Y1564PerfResult {
	return &Y1564PerfResult{
		ServiceID:          uint32(cResult.service_id),
		DurationSec:        uint32(cResult.duration_sec),
		TargetRateMbps:     float64(cResult.target_rate_mbps),
		OfferedRateMbps:    float64(cResult.offered_rate_mbps),
		ReceivedRateMbps:   float64(cResult.received_rate_mbps),
		GeneratorLimited:   bool(cResult.generator_limited),
		HostExplains:       bool(cResult.host_explains),
		FramesTx:           uint64(cResult.frames_tx),
		FramesRx:           uint64(cResult.frames_rx),
		FLRPct:             float64(cResult.flr_pct),
		FDAvgMs:            float64(cResult.fd_avg_ms),
		FDMinMs:            float64(cResult.fd_min_ms),
		FDMaxMs:            float64(cResult.fd_max_ms),
		Method:             methodY1564,
		FDVMs:              float64(cResult.fdv_ms),
		FramesTimed:        uint64(cResult.frames_timed),
		FramesUntimed:      uint64(cResult.frames_untimed),
		PercentileErrorPct: float64(cResult.percentile_error_pct),
		HostStallMaxMs:     float64(cResult.host_stall_max_ms),
		HostLimited:        bool(cResult.host_limited),
		DelayMeasured:      bool(cResult.delay_measured),
		Limits: serviceMarks(
			load{
				sent: uint64(cResult.frames_tx), short: bool(cResult.generator_limited),
				explained: bool(cResult.host_explains),
			},
			bool(cResult.flr_pass), bool(cResult.fd_pass), bool(cResult.fdv_pass),
			uint64(cResult.frames_timed), uint64(cResult.frames_untimed),
		),
	}
}

// newFirstAttempt is nil for a stream that was not repeated.
func newFirstAttempt(c C.first_attempt_t) *FirstAttempt {
	if !bool(c.ran) {
		return nil
	}
	return &FirstAttempt{
		OfferedRateMbps:  float64(c.offered_rate_mbps),
		ReceivedRateMbps: float64(c.received_rate_mbps),
		FramesTx:         uint64(c.frames_tx),
		FramesRx:         uint64(c.frames_rx),
		FLRPct:           float64(c.flr_pct),
	}
}

// newY1564RateCheck is nil for a check that did not run.
func newY1564RateCheck(c C.y1564_rate_check_t) *Y1564RateCheck {
	if !bool(c.ran) {
		return nil
	}
	return &Y1564RateCheck{
		TargetRateMbps:     float64(c.target_rate_mbps),
		OfferedRateMbps:    float64(c.offered_rate_mbps),
		ReceivedRateMbps:   float64(c.received_rate_mbps),
		LowestPassingMbps:  float64(c.lowest_passing_mbps),
		HighestPassingMbps: float64(c.highest_passing_mbps),
		FramesTx:           uint64(c.frames_tx),
		FramesRx:           uint64(c.frames_rx),
		FLRPct:             float64(c.flr_pct),
		GeneratorLimited:   bool(c.generator_limited),
		HostExplains:       bool(c.host_explains),
		HostStallMaxMs:     float64(c.host_stall_max_ms),
		FirstAttempt:       newFirstAttempt(c.first_attempt),
		Rate: load{
			sent: uint64(c.frames_tx), short: bool(c.generator_limited), explained: bool(c.host_explains),
		}.mark(bool(c.passed)),
	}
}
