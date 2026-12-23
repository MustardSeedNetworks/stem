// SPDX-License-Identifier: BUSL-1.1

package runreport

// seconds is the unit of every time that is set.
const seconds = "seconds"

// phasesOf is how each test type is shown, or nil for one this version of Stem
// does not have.
func phasesOf(testType string) []phase {
	trial := []setting{
		{block: "rfc2544", name: "duration", label: "trialTime", unit: seconds, fallback: true},
		{block: "rfc2544", name: "warmup", unit: seconds, fallback: true},
	}
	resolution := setting{block: "rfc2544", name: "resolution", unit: "percent", fallback: true}
	trials := setting{block: "rfc2544", name: "trials", unit: "none", fallback: true}
	switch testType {
	case "rfc2544_throughput":
		return []phase{{testType: testType, settings: append(trial, resolution), show: showThroughput}}
	case "rfc2544_latency":
		return []phase{{testType: testType, settings: append(trial, resolution), show: showLatency}}
	case "rfc2544_frame_loss":
		return []phase{{testType: testType, settings: append(trial,
			setting{block: "rfc2544", name: "stepSize", unit: "percent", fallback: true}), show: showFrameLoss}}
	case "rfc2544_back_to_back":
		return []phase{{testType: testType, settings: []setting{trials}, show: showBackToBack}}
	case "rfc2544_system_recovery":
		return []phase{{testType: testType, settings: []setting{trials}, show: showRecovery}}
	case "rfc2544_reset":
		return []phase{{testType: testType, show: showReset}}
	case "rfc2889_forwarding":
		return []phase{{testType: testType, settings: switchSettings(), show: showForwarding}}
	case broadcastTest:
		return []phase{{testType: testType, settings: switchSettings(), show: showBroadcast}}
	case "pathcheck_throughput":
		return []phase{{testType: testType, settings: append(pathSettings(),
			setting{block: "pathCheck", name: "duration", unit: seconds, fallback: true}), show: showPathThroughput}}
	case "pathcheck_rtt":
		return []phase{{testType: testType, settings: pathSettings(), show: showPathRTT}}
	case "udp_probe":
		return []phase{{testType: testType, settings: []setting{
			{block: "probe", name: "frameSize", unit: "bytes", fallback: true},
			{block: "probe", name: "count", unit: "none", fallback: true},
			{block: "probe", name: "intervalMs", unit: "ms", fallback: true},
		}, show: showProbe}}
	case "tsn_latency":
		return []phase{{testType: testType, settings: []setting{
			{block: "tsn", name: "frameSize", unit: "bytes", fallback: true},
			{block: "tsn", name: "duration", unit: seconds, fallback: true},
			{block: "tsn", name: "warmup", unit: seconds},
		}, show: showTSN}}
	case "custom_stream":
		return []phase{{testType: testType, settings: []setting{
			{block: "trafficGen", name: "frameSize", unit: "bytes", fallback: true},
			{block: "trafficGen", name: "ratePct", unit: "percent"},
			{block: "trafficGen", name: "duration", unit: seconds, fallback: true},
			{block: "trafficGen", name: "warmup", unit: seconds},
		}, show: showCustomStream}}
	default:
		return servicePhases(testType)
	}
}

// servicePhases is phasesOf for the tests that activate a service.
func servicePhases(testType string) []phase {
	cir := setting{block: "y1564", name: "cir", unit: "mbps", fallback: true}
	stepTime := setting{block: "y1564", name: "configStepDuration", unit: seconds, fallback: true}
	perfTime := setting{block: "y1564", name: "perfTestDuration", label: "duration", unit: seconds, fallback: true}

	y1564Config := phase{testType: "y1564_config", settings: []setting{cir, stepTime}, show: showY1564Config}
	y1564Perf := phase{testType: "y1564_perf", settings: []setting{cir, perfTime}, show: showY1564Perf}
	mefConfig := phase{testType: "mef_config", settings: []setting{cir, stepTime}, show: showMEFConfig}
	mefPerf := phase{testType: "mef_perf", settings: []setting{cir, perfTime}, show: showMEFPerf}

	switch testType {
	case "y1564_config":
		return []phase{y1564Config}
	case "y1564_perf":
		return []phase{y1564Perf}
	case "y1564":
		return halves(y1564Config, y1564Perf)
	case "mef_config":
		return []phase{mefConfig}
	case "mef_perf":
		return []phase{mefPerf}
	case "mef":
		return halves(mefConfig, mefPerf)
	default:
		return nil
	}
}

// broadcastTest is the one test that needs a paired reflector.
const broadcastTest = "rfc2889_broadcast"

// The halves of a stored result that holds two tests, by their names there.
const (
	partConfig      = "config"
	partPerformance = "performance"
)

// halves is a test whose stored result holds a configuration and a performance
// test.
func halves(config, performance phase) []phase {
	config.part, performance.part = partConfig, partPerformance
	return []phase{config, performance}
}

func switchSettings() []setting {
	return []setting{
		{block: "rfc2889", name: "frameSize", unit: "bytes", fallback: true},
		{block: "rfc2889", name: "duration", label: "trialTime", unit: seconds, fallback: true},
		{block: "rfc2889", name: "warmup", unit: seconds},
	}
}

func pathSettings() []setting {
	return []setting{
		{block: "pathCheck", name: "targetRateMbps", unit: "mbps", fallback: true},
		{block: "pathCheck", name: "rwndSize", unit: "bytes", fallback: true},
		{block: "pathCheck", name: "parallelStreams", unit: "none", fallback: true},
		{block: "pathCheck", name: "mss", unit: "bytes", fallback: true},
	}
}
