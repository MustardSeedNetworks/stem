/*
 * Stem - Test Documentation
 *
 * UDP path check help content.
 */

package help

// ============================================================================
// Path checks - UDP frames the size of a TCP segment.
// ============================================================================

const pathCheckNote = `

	The formulas come from RFC 6349, but this is not the RFC 6349 test: no TCP
	connection is opened, so it does not measure what a TCP transfer achieves.`

func pathCheckThroughput() TestHelp {
	return buildTestHelp(
		testHelpMeta{
			ID:       "pathcheck_throughput",
			Name:     "Path Throughput Check, UDP",
			Standard: "Your limits",
			Category: StandardPathUDP,
		},
		testHelpDescriptions{
			Summary: "Checks that the path carries a target rate, with UDP frames the size of a TCP segment.",
			TechDesc: `Measures the baseline round-trip time with a light load, then offers the target
	rate and measures how much comes back. It passes when all of these hold:
	• At least 90% of the target rate came back
	• At least 95% of the frames came back
	• The baseline RTT is within its limits
	• The receive window allows at least 90% of the target (streams x window x 8 / RTT)` + pathCheckNote,
			LaymanDesc: `Sends data at the speed you expect from the connection and checks that it arrives.

	It also works out whether your computers' receive window is big enough for the
	distance: on a long path, a small window limits speed however fast the line is.`,
		},
		testHelpUsage{
			WhenToUse: `• Checking that a path carries its contracted rate
	• Finding out whether a TCP window is too small for the path`,
			WhenNotToUse: `• Measuring what a TCP transfer achieves
	• Layer 2 equipment testing (use RFC 2544)
	• Service activation (use Y.1564)`,
		},
		testHelpDetails{
			Parameters:         pathCheckParameters(),
			Metrics:            pathCheckMetrics(),
			SuccessCriteria:    "Rate, delivery, baseline RTT and window are all within their limits",
			FailureExplanation: "The path lost too much, was too slow or too long, or the window is too small for it",
			Examples: []Example{
				{
					Desc:    "Check a path at 100 Mbps",
					Command: "stem test -i eth0 --peer 192.0.2.10 -t pathcheck_throughput",
					Output:  verdictPass,
				},
			},
			Tips:         []string{"The rate is payload: a 100 Mbps Ethernet link carries at most 94.9 Mbps of it"},
			CommonIssues: nil,
			RFCSection:   "",
			SeeAlso:      []string{"pathcheck_rtt", TestTypeThroughput},
		},
	)
}

func pathCheckParameters() []Parameter {
	return []Parameter{
		{
			Name: "Target Rate", Setting: "pathCheck.targetRateMbps", Type: "number (Mbps)", Default: "100",
			TechDesc:   "Payload rate to offer and to reach; 0 is what the line carries",
			LaymanDesc: "The speed you expect from the connection", Example: "50",
		},
		{
			Name: "Min RTT", Setting: "pathCheck.minRTTMs", Type: "number (milliseconds)", Default: "0",
			TechDesc:   "Lowest baseline RTT that passes; 0 for no lower limit",
			LaymanDesc: "A shorter trip than this means it is not the path you meant to test", Example: "5",
		},
		{
			Name: "Max RTT", Setting: "pathCheck.maxRTTMs", Type: "number (milliseconds)", Default: "100",
			TechDesc:   "Highest baseline RTT that passes",
			LaymanDesc: "The longest a trip there and back may take", Example: "30",
		},
		{
			Name: "Receive Window", Setting: "pathCheck.rwndSize", Type: "integer (bytes)", Default: "65535",
			TechDesc:   "TCP receive window of one connection; judged against the target rate and the RTT",
			LaymanDesc: "How much data a computer lets the sender have on the way", Example: "262144",
		},
		{
			Name: "Streams", Setting: "pathCheck.parallelStreams", Type: "integer (1-64)", Default: "1",
			TechDesc:   "Connections sharing the path, each with its own window",
			LaymanDesc: "How many transfers run side by side", Example: "4",
		},
		{
			Name: "Segment Size", Setting: "pathCheck.mss", Type: "integer (bytes)", Default: "1460",
			TechDesc:   "Payload of each frame, 536 to 8960 bytes",
			LaymanDesc: "How much data each packet carries", Example: "1220",
		},
		{
			Name: LabelDuration, Setting: "pathCheck.duration", Type: "integer (seconds)", Default: "30",
			TechDesc: "Time at the target rate", LaymanDesc: "How long to run the test", Example: ExampleDuration,
		},
	}
}

func pathCheckMetrics() []Metric {
	return []Metric{
		{
			Name: "Delivered Rate", Unit: UnitMbps, GoodRange: "At least 90% of the target",
			BadMeaning: "The path does not carry the rate",
		},
		{
			Name: "Window Limit", Unit: UnitMbps, GoodRange: "At least 90% of the target",
			BadMeaning: "A TCP sender with this window could not reach the target on this path",
		},
		{
			Name: "Frames Delivered", Unit: "percentage", GoodRange: "At least 95%",
			BadMeaning: "Lost frames would be retransmitted by TCP",
		},
		{
			Name: "RTT Rise", Unit: "percentage of the baseline RTT", GoodRange: "Informational",
			BadMeaning: "Queues on the path fill at the target rate",
		},
	}
}

func pathCheckRTT() TestHelp {
	return buildTestHelp(
		testHelpMeta{
			ID:       "pathcheck_rtt",
			Name:     "Path RTT Check, UDP",
			Standard: "Your limits",
			Category: StandardPathUDP,
		},
		testHelpDescriptions{
			Summary: "Checks the path's baseline round-trip time, with UDP frames the size of a TCP segment.",
			TechDesc: `Offers a tenth of the target rate for five seconds and times every frame. The
	minimum is the baseline RTT, which must be within its limits. The result also
	gives the window that fills the path at the target rate (its bandwidth-delay
	product) and the packet size that crossed it unfragmented.` + pathCheckNote,
			LaymanDesc: `Measures how long a trip there and back takes when the path is quiet.

	From that it works out how much data has to be on the way at once to use the
	connection fully.`,
		},
		testHelpUsage{
			WhenToUse:    `• Before choosing TCP window sizes for a long path`,
			WhenNotToUse: `• Finding the slowest link or the path MTU, which this test does not do`,
		},
		testHelpDetails{
			Parameters: nil,
			Metrics: []Metric{
				{
					Name: "Baseline RTT", Unit: "milliseconds", GoodRange: "Within its limits",
					BadMeaning: "The path is longer, or shorter, than expected",
				},
				{
					Name: "BDP", Unit: "bytes", GoodRange: "Informational",
					BadMeaning: "A smaller receive window than this limits a TCP sender",
				},
			},
			SuccessCriteria:    "The baseline RTT is within its limits",
			FailureExplanation: "The baseline RTT is outside its limits",
			Examples: []Example{
				{
					Desc:    "Check a path's RTT",
					Command: "stem test -i eth0 --peer 192.0.2.10 -t pathcheck_rtt",
					Output:  verdictPass,
				},
			},
			Tips:         nil,
			CommonIssues: nil,
			RFCSection:   "",
			SeeAlso:      []string{"pathcheck_throughput", TestTypeLatency},
		},
	)
}

func pathCheckCategory() Category {
	return Category{
		ID:       CatPathCheck,
		Name:     StandardPathUDP,
		FullName: "Path Checks with UDP Frames",
		Summary:  "Checks of a path's rate, delay and loss against your limits.",
		Description: `The path checks send UDP frames the size of a TCP segment and compare the rate that
comes back, the round-trip time and the receive window with your limits. They use
formulas from RFC 6349 but open no TCP connection, so they do not measure what a
TCP transfer achieves. The two-way test loads both directions at once, each at its own
rate, and needs a paired reflector.`,
		Tests:     []string{"pathcheck_throughput", "pathcheck_rtt", "two_way_throughput"},
		WhenToUse: "Checking that a WAN path carries its rate, and that TCP windows suit it",
		Standard:  "Your limits",
		SeeAlso:   []string{CatRFC2544},
	}
}
