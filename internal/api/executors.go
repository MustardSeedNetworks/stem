// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	reflectorConfig "github.com/MustardSeedNetworks/stem/internal/reflector/config"
	reflectorDP "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/reflector"
)

// Default configuration constants for module tests.
const (
	defaultFrameSize = 1518 // Default Ethernet frame size (bytes).
	// The smallest Ethernet frame, and the smallest standard one that a test's own
	// payload with its times fits in.
	smallestFrameSize, smallestTimedFrameSize = 64, 128
	defaultDuration                           = 60 // Default test duration (seconds).
)

// testExecutor and executorFactory are the API-layer aliases for the canonical
// types in modtypes. The executor factories now live in the module registry
// (services.Factory) instead of a parallel map here, so a module's metadata and
// execution are a single source of truth (registered together in
// services.buildDefaultRegistry). Tests override Server.executorResolver with a
// factory returning a fake modtypes.Executor to drive executeTest without the
// real cgo dataplane.
type (
	testExecutor    = modtypes.Executor
	executorFactory = modtypes.ExecutorFactory
)

func (s *Server) testExecutorResolver() func(string) (executorFactory, bool) {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	return s.executorResolver
}

// executeReflector starts the reflector mode. It takes ownership of release,
// the run's hold on the run lock: a reflector that started keeps it until it
// is stopped, and one that did not start drops it here.
func (s *Server) executeReflector(run ReflectorConfig, release func()) error {
	if err := s.startReflector(run, release); err != nil {
		release()
		return err
	}
	return nil
}

func (s *Server) startReflector(run ReflectorConfig, release func()) error {
	iface := run.Interface
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()

	if s.twoWay.held() == "restart" {
		return errFarEndGoesOn()
	}
	if err := s.refusedSettings(); err != nil {
		return err
	}
	if err := s.validateReflectorProfile(run.Profile); err != nil {
		return err
	}
	if err := s.requireApprovedInterface(iface); err != nil {
		return err
	}
	// Check if already running.
	s.statsMu.Lock()
	if s.reflectorExec != nil && s.reflectorExec.IsRunning() {
		s.statsMu.Unlock()
		return errors.New("reflector already running")
	}

	// Recreate the executor when the selected interface changes.
	if s.reflectorExec != nil && s.reflectorExec.Dataplane().Interface() != iface {
		oldExec := s.reflectorExec
		s.reflectorExec = nil
		s.statsMu.Unlock()
		oldExec.Close()
		s.statsMu.Lock()
	}

	// Create new executor if needed.
	if s.reflectorExec == nil {
		exec, err := reflector.NewExecutor(iface, s.vlanTags)
		if err != nil {
			s.statsMu.Unlock()
			return fmt.Errorf("create reflector executor: %w", err)
		}
		s.reflectorExec = exec
	}
	exec := s.reflectorExec
	s.statsMu.Unlock()

	update := reflectorStartConfig(run)
	if err := exec.Dataplane().UpdateConfig(update); err != nil {
		return fmt.Errorf("apply reflector config: %w", err)
	}
	s.statsMu.Lock()
	s.reflectorRun = run
	s.statsMu.Unlock()

	result, err := exec.Execute(testTypeReflect, nil)
	if err != nil {
		return err
	}

	s.statsMu.Lock()
	// A reflector that stopped by itself never went through a stop path, so
	// its hold is still here. The new hold is already taken, so dropping the
	// old one cannot let the lock go.
	s.takeReflectorReleaseLocked()()
	s.reflectorRelease = release
	s.testStatus = statusRunning
	s.currentTest = testTypeReflect
	s.currentModule = ""
	s.testResult = &TestResultResponse{
		Status:   statusRunning,
		TestType: testTypeReflect,
		Module:   moduleReflector,
		Error:    "",
		Message:  "",
		Data:     result.Data,
	}
	s.stampRunRecordLocked(s.testResult)
	s.statsMu.Unlock()
	logging.Info("Reflector started")

	return nil
}

func reflectorStartConfig(run ReflectorConfig) *reflectorDP.ConfigUpdate {
	settings := reflectorConfig.SettingsForProfile(run.Profile)
	update := &reflectorDP.ConfigUpdate{
		Port:            &settings.Port,
		Mode:            &settings.Mode,
		SignatureFilter: &settings.SignatureFilter,
	}
	if run.Profile != reflectorConfig.ProfileCustom {
		filterOUI := false
		update.FilterOUI = &filterOUI
		return update
	}
	if port, ok := safeIntToUint16(run.PortFilter); ok && port > 0 {
		update.Port = &port
	}
	if len(run.SignatureFilter) == 1 {
		filter := run.SignatureFilter[0]
		update.SignatureFilter = &filter
	}
	filterOUI := run.OUIFilter != "" // Said either way: the reflector keeps its last run's.
	update.FilterOUI = &filterOUI
	if filterOUI {
		update.OUI = &run.OUIFilter
	}
	return update
}

// convertToModuleConfig converts server TestConfig to modtypes.TestConfig with params map.
func convertToModuleConfig(iface, testType string, cfg *TestConfig) *modtypes.TestConfig {
	modCfg := &modtypes.TestConfig{
		Interface: iface,
		FrameSize: defaultFrameSize,
		Duration:  defaultDuration,
		Params:    make(map[string]any),
	}

	if cfg == nil {
		return modCfg
	}
	setMarks(modCfg, cfg.marks(testType))

	// Route config based on test type prefix.
	switch {
	case IsRFC2544Test(testType) && cfg.RFC2544 != nil:
		populateRFC2544Params(modCfg, cfg.RFC2544)
	case isRFC2889Test(testType) && cfg.RFC2889 != nil:
		populateRFC2889Params(modCfg, cfg.RFC2889)
	case testType == certify.TestTCPThroughput && cfg.RFC6349 != nil:
		populateTCPParams(modCfg, cfg.RFC6349)
	case testType == certify.TestTwoWay && cfg.TwoWay != nil:
		populateTwoWayParams(modCfg, cfg.TwoWay)
	case isPathCheckTest(testType) && cfg.PathCheck != nil:
		populatePathCheckParams(modCfg, cfg.PathCheck)
	case IsServiceActivationTest(testType) && cfg.Y1564 != nil:
		populateY1564Params(modCfg, cfg.Y1564)
	case isProbeTest(testType) && cfg.Probe != nil:
		populateProbeParams(modCfg, cfg.Probe)
	case isTSNTest(testType) && cfg.TSN != nil:
		populateTSNParams(modCfg, cfg.TSN)
	case isTrafficGenTest(testType) && cfg.TrafficGen != nil:
		populateTrafficGenParams(modCfg, cfg.TrafficGen)
	}

	return modCfg
}

func setMarks(modCfg *modtypes.TestConfig, marks MarkSettings) {
	modCfg.VLAN = modtypes.VLAN{ID: marks.VLANID, Priority: marks.VLANPriority, Source: marks.VLANSource}
	if marks.DSCP != nil {
		modCfg.DSCP = modtypes.DSCP{Chosen: true, Value: *marks.DSCP}
	}
}

// Test type classification helpers. Each test type reads exactly one block of
// TestConfig, chosen by these; the CLI uses the exported two to send only the
// block its RFC 2544 and Y.1564 flags fill (stem#1412).

// IsRFC2544Test reports whether testType reads TestConfig.RFC2544.
func IsRFC2544Test(testType string) bool {
	return strings.HasPrefix(testType, "rfc2544")
}

func isRFC2889Test(testType string) bool {
	return strings.HasPrefix(testType, "rfc2889")
}

func isPathCheckTest(testType string) bool {
	return strings.HasPrefix(testType, "pathcheck_")
}

// IsServiceActivationTest reports whether testType reads TestConfig.Y1564:
// Y.1564 and MEF 48/49 service activation share one service definition
// (stem#1556).
func IsServiceActivationTest(testType string) bool {
	return strings.HasPrefix(testType, "y1564") || strings.HasPrefix(testType, "mef")
}

func isProbeTest(testType string) bool {
	return testType == measure.TestUDPProbe
}

func isTSNTest(testType string) bool {
	return strings.HasPrefix(testType, "tsn")
}

func isTrafficGenTest(testType string) bool {
	return testType == "custom_stream" || testType == "trafficgen"
}

// setGiven leaves a setting out that the plan left out, so that the module's default
// applies. No setting that comes through here can be 0 (setting_limits.json).
func setGiven[T comparable](params map[string]any, key string, value T) {
	var leftOut T
	if value != leftOut {
		params[key] = value
	}
}

// populateRFC2544Params populates the params map with RFC 2544 config.
func populateRFC2544Params(modCfg *modtypes.TestConfig, c *RFC2544TestConfig) {
	modCfg.Duration = c.Duration
	setGiven(modCfg.Params, "duration", c.Duration)
	setGiven(modCfg.Params, "resolution", c.Resolution)
	modCfg.Params["max_loss"] = c.MaxLoss
	modCfg.Params["warmup"] = c.Warmup
	setGiven(modCfg.Params, "trials", c.Trials)
	setGiven(modCfg.Params, "step_pct", c.StepSize)
}

// populateRFC2889Params populates the params map with RFC 2889 config.
func populateRFC2889Params(modCfg *modtypes.TestConfig, c *RFC2889TestConfig) {
	modCfg.FrameSize = c.FrameSize
	modCfg.Duration = int(c.Duration)
	modCfg.Params["frame_size"] = c.FrameSize
	setGiven(modCfg.Params, "duration_sec", c.Duration)
	modCfg.Params["warmup_sec"] = c.Warmup
	modCfg.Params["acceptable_loss_pct"] = c.AcceptableLoss
}

// populateTCPParams populates the params map with the RFC 6349 config.
func populateTCPParams(modCfg *modtypes.TestConfig, c *RFC6349TestConfig) {
	modCfg.Duration = int(c.Duration)
	modCfg.Params["bottleneck_mbps"] = c.BottleneckMbps
	setGiven(modCfg.Params, "streams", c.Streams)
	modCfg.Params["window_bytes"] = c.WindowBytes
	modCfg.Params["max_transfer_time_ratio"] = c.MaxTransferTimeRatio
	modCfg.Params["min_efficiency_pct"] = c.MinEfficiencyPct
	modCfg.Params["max_buffer_delay_pct"] = c.MaxBufferDelayPct
}

// populateTwoWayParams populates the params map with the two-way config.
func populateTwoWayParams(modCfg *modtypes.TestConfig, c *TwoWayTestConfig) {
	modCfg.FrameSize, modCfg.Duration = c.FrameSize, int(c.Duration)
	setGiven(modCfg.Params, "up_mbps", c.UpMbps)
	setGiven(modCfg.Params, "down_mbps", c.DownMbps)
	modCfg.Params["up_max_loss_pct"], modCfg.Params["down_max_loss_pct"] = c.MaxLossUpPct, c.MaxLossDownPct
}

// populatePathCheckParams populates the params map with path check config.
func populatePathCheckParams(modCfg *modtypes.TestConfig, c *PathCheckTestConfig) {
	modCfg.Duration = int(c.Duration)
	if c.TargetRateMbps != nil {
		modCfg.Params["target_rate_mbps"] = *c.TargetRateMbps
	}
	modCfg.Params["min_rtt_ms"] = c.MinRTTMs
	setGiven(modCfg.Params, "max_rtt_ms", c.MaxRTTMs)
	setGiven(modCfg.Params, "rwnd_size", c.RWNDSize)
	setGiven(modCfg.Params, "duration_sec", c.Duration)
	setGiven(modCfg.Params, "parallel_streams", c.ParallelStreams)
	setGiven(modCfg.Params, "mss", c.MSS)
}

// populateY1564Params populates the params map with Y.1564 config.
func populateY1564Params(modCfg *modtypes.TestConfig, c *Y1564TestConfig) {
	modCfg.Duration = int(c.PerfTestDuration)
	setGiven(modCfg.Params, "cir", c.CIR)
	modCfg.Params["eir"] = c.EIR
	modCfg.Params["policing"] = c.Policing
	setGiven(modCfg.Params, "config_duration_sec", c.ConfigStepDuration)
	setGiven(modCfg.Params, "perf_duration_sec", c.PerfTestDuration)
	modCfg.Params["flr_threshold_pct"] = c.FLRThreshold
	setGiven(modCfg.Params, "fd_threshold_ms", c.FDThreshold)
	setGiven(modCfg.Params, "fdv_threshold_ms", c.FDVThreshold)
}

// populateProbeParams populates the params map with the probe config.
func populateProbeParams(modCfg *modtypes.TestConfig, c *ProbeTestConfig) {
	modCfg.FrameSize = c.FrameSize
	setGiven(modCfg.Params, "count", c.Count)
	setGiven(modCfg.Params, "interval_ms", c.IntervalMs)
}

// populateTSNParams populates the params map with TSN config.
func populateTSNParams(modCfg *modtypes.TestConfig, c *TSNTestConfig) {
	modCfg.Duration = int(c.Duration)
	modCfg.FrameSize = c.FrameSize
	setGiven(modCfg.Params, "duration_sec", c.Duration)
	modCfg.Params["warmup_sec"] = c.Warmup
	modCfg.Params["frame_size"] = c.FrameSize
	setGiven(modCfg.Params, "max_latency_ns", c.MaxLatencyNs)
	setGiven(modCfg.Params, "max_mean_deviation_ns", c.MaxMeanDeviationNs)
	modCfg.Params["max_loss_pct"] = c.MaxLossPct
}

// populateTrafficGenParams populates the params map with TrafficGen config.
func populateTrafficGenParams(modCfg *modtypes.TestConfig, c *TrafficGenTestConfig) {
	modCfg.Duration = int(c.Duration)
	modCfg.FrameSize = c.FrameSize
	modCfg.Params["frame_size"] = c.FrameSize
	setGiven(modCfg.Params, "rate_pct", c.RatePct)
	setGiven(modCfg.Params, "duration_sec", c.Duration)
	modCfg.Params["warmup_sec"] = c.Warmup
	modCfg.Params["stream_id"] = c.StreamID
}

// takeReflectorReleaseLocked detaches the running reflector's run-lock hold so
// the caller can release it once the reflector has actually stopped. It
// returns a no-op when no reflector holds the lock.
//
// Callers must hold s.statsMu.
func (s *Server) takeReflectorReleaseLocked() func() {
	release := s.reflectorRelease
	s.reflectorRelease = nil
	if release == nil {
		return func() {}
	}
	return release
}
