// SPDX-License-Identifier: BUSL-1.1

package runreport

// seconds is the unit of every time that is set.
const seconds = "seconds"

// defaultSetting is the text for a setting that was left to the test.
const defaultSetting = "setting.default"

// phasesOf is how each test type is shown, or nil for one this version of Stem
// does not have.
func phasesOf(testType string) []phase {
	trial := []setting{
		{block: "rfc2544", name: "duration", label: "trialTime", unit: seconds, zero: defaultSetting},
		{block: "rfc2544", name: "warmup", unit: seconds},
	}
	resolution := setting{block: "rfc2544", name: "resolution", unit: unitPercent, zero: defaultSetting}
	trials := setting{block: "rfc2544", name: "trials", unit: "none", zero: defaultSetting}
	targetRate := setting{block: "pathCheck", name: "targetRateMbps", unit: "mbps", zero: "setting.lineRate"}
	segment := setting{block: "pathCheck", name: "mss", unit: "bytes", zero: defaultSetting}
	switch testType {
	case "rfc2544_throughput":
		return []phase{{testType: testType, settings: append(trial, resolution), show: showThroughput}}
	case "rfc2544_latency":
		return []phase{{testType: testType, settings: append(trial, resolution), show: showLatency}}
	case "rfc2544_frame_loss":
		return []phase{{testType: testType, settings: append(trial,
			setting{block: "rfc2544", name: "stepSize", unit: unitPercent, zero: defaultSetting}), show: showFrameLoss}}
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
	case tcpTest:
		return []phase{{testType: testType, settings: tcpSettings(), show: showTCP}}
	case twoWayTest:
		return []phase{{testType: testType, settings: twoWaySettings(), show: showTwoWay}}
	case "pathcheck_throughput":
		return []phase{{testType: testType, settings: []setting{
			targetRate,
			{block: "pathCheck", name: "rwndSize", unit: "bytes", zero: defaultSetting},
			{block: "pathCheck", name: "parallelStreams", unit: "none", zero: defaultSetting},
			segment,
			{block: "pathCheck", name: "duration", unit: seconds, zero: defaultSetting},
		}, show: showPathThroughput}}
	case "pathcheck_rtt":
		return []phase{{testType: testType, settings: []setting{targetRate, segment}, show: showPathRTT}}
	case "udp_probe":
		return []phase{{testType: testType, settings: []setting{
			{block: "probe", name: "frameSize", unit: "bytes", zero: defaultSetting},
			{block: "probe", name: "count", unit: "none", zero: defaultSetting},
			{block: "probe", name: "intervalMs", unit: "ms", zero: defaultSetting},
		}, show: showProbe}}
	case "tsn_latency":
		return []phase{{testType: testType, settings: []setting{
			{block: "tsn", name: "frameSize", unit: "bytes", zero: defaultSetting},
			{block: "tsn", name: "duration", unit: seconds, zero: defaultSetting},
			{block: "tsn", name: "warmup", unit: seconds},
		}, show: showTSN}}
	case "custom_stream":
		return []phase{{testType: testType, settings: []setting{
			{block: "trafficGen", name: "frameSize", unit: "bytes", zero: defaultSetting},
			{block: "trafficGen", name: "ratePct", unit: unitPercent},
			{block: "trafficGen", name: "duration", unit: seconds, zero: defaultSetting},
			{block: "trafficGen", name: "warmup", unit: seconds},
		}, show: showCustomStream}}
	default:
		return servicePhases(testType)
	}
}

// servicePhases is phasesOf for the tests that activate a service.
func servicePhases(testType string) []phase {
	cir := setting{block: "y1564", name: "cir", unit: "mbps", zero: defaultSetting}
	stepTime := setting{block: "y1564", name: "configStepDuration", unit: seconds, zero: defaultSetting}
	perfTime := setting{
		block: "y1564",
		name:  "perfTestDuration",
		label: "duration",
		unit:  seconds,
		zero:  defaultSetting,
	}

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

// The tests that need a paired reflector.
const (
	broadcastTest = "rfc2889_broadcast"
	tcpTest       = "rfc6349_throughput"
	twoWayTest    = "two_way_throughput"
)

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
		{block: "rfc2889", name: "frameSize", unit: "bytes", zero: defaultSetting},
		{block: "rfc2889", name: "duration", label: "trialTime", unit: seconds, zero: defaultSetting},
		{block: "rfc2889", name: "warmup", unit: seconds},
	}
}
