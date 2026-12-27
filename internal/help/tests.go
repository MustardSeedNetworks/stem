/*
 * Stem - Test Documentation
 *
 * Comprehensive documentation for the test types, by category.
 */

package help

// verdictPass is the line an example shows for a test that passed.
const verdictPass = "Verdict: pass"

// GetAllTests returns help content for all tests.
func GetAllTests() map[string]TestHelp {
	return map[string]TestHelp{
		// RFC 2544 Tests
		TestTypeThroughput:        rfc2544Throughput(),
		TestTypeLatency:           rfc2544Latency(),
		TestTypeFrameLoss:         rfc2544FrameLoss(),
		"rfc2544_back_to_back":    rfc2544BackToBack(),
		"rfc2544_system_recovery": rfc2544SystemRecovery(),
		"rfc2544_reset":           rfc2544Reset(),

		// Y.1564 Tests
		"y1564_config": y1564Config(),
		"y1564_perf":   y1564Performance(),
		"y1564":        y1564Full(),

		// RFC 2889 Tests
		"rfc2889_forwarding": rfc2889Forwarding(),
		"rfc2889_broadcast":  rfc2889Broadcast(),

		// Path checks
		"rfc6349_throughput":   tcpThroughput(),
		"two_way_throughput":   twoWayThroughput(),
		"pathcheck_throughput": pathCheckThroughput(),
		"pathcheck_rtt":        pathCheckRTT(),

		"udp_probe": udpProbe(),

		// MEF Tests
		"mef_config": mefConfig(),
		"mef_perf":   mefPerformance(),
		"mef":        mefFull(),

		// TSN Tests
		"tsn_latency": tsnLatency(),
	}
}
