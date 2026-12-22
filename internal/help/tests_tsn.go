/*
 * Stem - Test Documentation
 *
 * TSN test help content and category registry.
 */

package help

// ============================================================================
// TSN Tests - Time-Sensitive Networking Tests.
// ============================================================================

func tsnLatency() TestHelp {
	return buildTestHelp(
		testHelpMeta{
			ID:       "tsn_latency",
			Name:     "TSN Round-Trip Latency Test",
			Standard: "Your limits",
			Category: StandardTSN,
		},
		tsnLatencyDescriptions(),
		testHelpUsage{
			WhenToUse: `• Industrial control networks
• Automotive Ethernet links
• Any link with a delay budget`,
			WhenNotToUse: `• Checking an 802.1Qbv gate schedule or PTP synchronization, which this
  test does not measure`,
		},
		testHelpDetails{
			Parameters:         tsnLatencyParameters(),
			Metrics:            tsnLatencyMetrics(),
			SuccessCriteria:    "Maximum latency, mean deviation and frame loss are all within their limits",
			FailureExplanation: "A frame took longer than the limit, the delay varied more than the limit, or too many frames were lost",
			Examples: []Example{
				{
					Desc:    "Round-trip latency test",
					Command: "stem test -i eth0 --peer 192.0.2.10 -t tsn_latency",
					Output:  "Verdict: pass",
				},
			},
			Tips: []string{
				"The latency is a round trip: set the limit to the delay both ways, plus the reflector",
			},
			CommonIssues: nil,
			RFCSection:   "",
			SeeAlso:      []string{TestTypeLatency},
		},
	)
}

func tsnLatencyDescriptions() testHelpDescriptions {
	return testHelpDescriptions{
		Summary: "Measures round-trip latency, its mean deviation and frame loss against your limits.",
		TechDesc: `Sends frames at 50% of line rate to the reflector and times each one's round
trip. The test passes when the maximum latency, its mean deviation and the
frame loss are all within their limits.

It does not measure 802.1Qbv gate times or 802.1AS clock synchronization. That needs
a NIC with a PTP hardware clock and hardware receive timestamps for every frame at
the receiving end of the scheduled link, synchronized to the switch by gPTP, and the
switch's gate schedule.`,
		LaymanDesc: `Some networks, such as those in factories and cars, must deliver every message
within a fixed time.

This test sends messages to the far end and back, times each trip, and tells you:
• Was even the slowest trip fast enough?
• Did the trips take about the same time?
• Did every message come back?`,
	}
}

func tsnLatencyParameters() []Parameter {
	return []Parameter{
		{
			Name:       "Max Latency",
			Setting:    "tsn.maxLatencyNs",
			Type:       "integer (nanoseconds)",
			Default:    "1000000",
			Required:   false,
			TechDesc:   "Highest round-trip latency that passes",
			LaymanDesc: "The longest a trip there and back may take",
			Example:    "500000",
		},
		{
			Name:       "Max Mean Deviation",
			Setting:    "tsn.maxMeanDeviationNs",
			Type:       "integer (nanoseconds)",
			Default:    "100000",
			Required:   false,
			TechDesc:   "Highest average distance of a frame's latency from the mean latency",
			LaymanDesc: "How much the trip time may vary",
			Example:    "50000",
		},
		{
			Name:       "Max Loss",
			Setting:    "tsn.maxLossPct",
			Type:       "number (percent)",
			Default:    "0",
			Required:   false,
			TechDesc:   "Highest share of frames that may be lost; 0 allows none",
			LaymanDesc: "How many messages may go missing",
			Example:    "0.001",
		},
	}
}

func tsnLatencyMetrics() []Metric {
	return []Metric{
		{
			Name:       "Maximum Latency",
			Unit:       "nanoseconds",
			GoodRange:  "Within the limit",
			BadMeaning: "At least one frame took too long",
		},
		{
			Name:       "Mean Deviation",
			Unit:       "nanoseconds",
			GoodRange:  "Within the limit",
			BadMeaning: "The delay varies too much",
		},
		{
			Name:       "Frame Loss",
			Unit:       "percent",
			GoodRange:  "Within the limit",
			BadMeaning: "Frames did not come back",
		},
	}
}

// GetAllCategories returns all test categories.
func GetAllCategories() map[string]Category {
	return map[string]Category{
		CatRFC2544: {
			ID:       CatRFC2544,
			Name:     StandardRFC2544,
			FullName: "Benchmarking Methodology for Network Interconnect Devices",
			Summary:  "The standard tests for measuring raw network equipment performance.",
			Description: `RFC 2544 defines benchmarking methodology for network devices.
These tests measure fundamental performance characteristics: throughput, latency,
frame loss, and burst handling. Use these tests for equipment validation and comparison.`,
			Tests: []string{
				TestTypeThroughput, TestTypeLatency, TestTypeFrameLoss,
				"rfc2544_back_to_back", "rfc2544_system_recovery", "rfc2544_reset",
			},
			WhenToUse: "Equipment benchmarking, performance validation, comparing vendors",
			Standard:  StandardRFC2544,
			SeeAlso:   []string{CatY1564, CatRFC2889},
		},
		CatY1564: {
			ID:       CatY1564,
			Name:     StandardY1564,
			FullName: "Ethernet Service Activation Test Methodology",
			Summary:  "The carrier standard for turning up ethernet services.",
			Description: `ITU-T Y.1564 defines the methodology for activating and validating
carrier ethernet services. These tests verify that a service meets its SLA parameters
at progressive load levels and over extended duration.`,
			Tests:     []string{"y1564_config", "y1564_perf", "y1564"},
			WhenToUse: "Carrier service activation, SLA validation, service acceptance",
			Standard:  StandardITUY1564,
			SeeAlso:   []string{CatMEF, CatRFC2544},
		},
		CatRFC2889: {
			ID:       CatRFC2889,
			Name:     StandardRFC2889,
			FullName: "Benchmarking Methodology for LAN Switching Devices",
			Summary:  "Tests specifically for switch/bridge performance characteristics.",
			Description: `RFC 2889 extends RFC 2544 for testing LAN switches. These tests
measure switch-specific characteristics like forwarding rate across multiple ports,
MAC address table capacity, learning rate, and congestion handling.`,
			Tests: []string{
				"rfc2889_forwarding", "rfc2889_caching", "rfc2889_learning",
				"rfc2889_broadcast", "rfc2889_congestion",
			},
			WhenToUse: "Switch validation, data center planning, MAC table capacity verification",
			Standard:  StandardRFC2889,
			SeeAlso:   []string{CatRFC2544},
		},
		CatRFC6349: {
			ID:       CatRFC6349,
			Name:     StandardRFC6349,
			FullName: "Framework for TCP Throughput Testing",
			Summary:  "Tests that measure real TCP application performance.",
			Description: `RFC 6349 provides methodology for testing TCP throughput, which
represents actual application performance. These tests measure achievable TCP throughput
and help identify network factors affecting TCP performance.`,
			Tests:     []string{"rfc6349_throughput", "rfc6349_path"},
			WhenToUse: "Application performance testing, WAN optimization, TCP troubleshooting",
			Standard:  StandardRFC6349,
			SeeAlso:   []string{CatRFC2544},
		},
		CatY1731: {
			ID:       CatY1731,
			Name:     "Y.1731",
			FullName: "OAM Functions and Mechanisms for Ethernet Networks",
			Summary:  "Operations, Administration, and Maintenance for carrier ethernet.",
			Description: `ITU-T Y.1731 defines OAM functions for monitoring and maintaining
ethernet services. These tools provide in-service monitoring capabilities including
delay measurement, loss measurement, and connectivity verification.`,
			Tests:     []string{"y1731_delay", "y1731_loss", "y1731_slm", "y1731_loopback"},
			WhenToUse: "Production monitoring, SLA verification, fault isolation",
			Standard:  StandardITUY1731,
			SeeAlso:   []string{CatY1564, CatMEF},
		},
		CatMEF: {
			ID:       CatMEF,
			Name:     StandardMEF,
			FullName: "Metro Ethernet Forum Service Tests",
			Summary:  "Industry standard tests for carrier ethernet services.",
			Description: `MEF (Metro Ethernet Forum) defines service specifications and
testing methodologies for carrier ethernet. These tests validate services against
MEF specifications including bandwidth profiles and Class of Service.`,
			Tests:     []string{"mef_config", "mef_perf", "mef"},
			WhenToUse: "MEF service validation, multi-CoS testing, carrier acceptance",
			Standard:  "MEF 14/48",
			SeeAlso:   []string{CatY1564, CatY1731},
		},
		CatTSN: {
			ID:       CatTSN,
			Name:     StandardTSN,
			FullName: "Time-Sensitive Networking",
			Summary:  "Round-trip latency, mean deviation and loss against the limits of a time-sensitive network.",
			Description: `Time-Sensitive Networking (IEEE 802.1) bounds how long a frame may take. This
test sends frames through the network to a reflector and back, and compares their
round-trip latency, its mean deviation and frame loss with your limits. It does not measure 802.1Qbv gate
times or 802.1AS clock synchronization.`,
			Tests:     []string{"tsn_latency"},
			WhenToUse: "Checking the delay of industrial automation and automotive Ethernet links",
			Standard:  "Your limits",
			SeeAlso:   []string{CatRFC2544},
		},
	}
}
