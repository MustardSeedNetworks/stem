/*
 * Stem - Test Documentation
 *
 * RFC 6349 test help content.
 */

package help

// ============================================================================
// RFC 6349 - Framework for TCP Throughput Testing.
// ============================================================================

func tcpThroughput() TestHelp {
	return TestHelp{
		ID:       "rfc6349_throughput",
		Name:     "TCP Throughput Test",
		Standard: StandardRFC6349,
		Category: StandardRFC6349,

		Summary: "Measures what a real TCP transfer achieves on a path, each way.",

		TechDesc: `Opens TCP connections to the paired reflector with the operating system's own TCP at
both ends, measures the baseline round trip, then sends one way and then the other.
For each direction it reports:
• Goodput, and the most TCP can carry at the slowest link's rate
• Transfer time ratio: the time taken over the ideal time (section 4.1)
• TCP efficiency: the share of the bytes not sent again (4.2)
• Buffer delay: how much the round trip grew under load (4.3)
• How long the receive window or the send buffer held TCP back
• The bandwidth-delay product, the segment size and the path MTU

The path MTU is what the operating system found; Stem does not search for it.`,

		LaymanDesc: `Copies data to the other end and back over a real connection, and compares the time
with the best the line could do.`,

		WhenToUse: `• Finding out what file transfers and applications can really achieve
• Telling loss, queueing and a small TCP window apart`,

		WhenNotToUse: `• Equipment that cannot run Stem: both ends must, and be paired
• Layer 2 equipment testing (use RFC 2544)`,

		Parameters: tcpParameters(),

		Metrics: []Metric{
			{
				Name: "Transfer Time Ratio", Unit: "ratio", GoodRange: "Close to 1",
				BadMeaning: "The path is slower than its slowest link should be",
			},
			{
				Name: "TCP Efficiency", Unit: "%", GoodRange: "Close to 100",
				BadMeaning: "The path loses data, which TCP has to send again",
			},
			{
				Name: "Buffer Delay", Unit: "%", GoodRange: "Low",
				BadMeaning: "Queues on the path fill up, which slows everything else on it",
			},
		},

		SuccessCriteria:    "Both directions are within every limit you set. Without a limit there is no pass or fail",
		FailureExplanation: "The path is slower, loses more or queues more than your limits allow",

		Examples: []Example{
			{
				Desc:    "TCP throughput test",
				Command: "stem test -i eth0 --peer 192.0.2.10 -t rfc6349_throughput",
				Output:  "Verdict: inconclusive (no limits given)",
			},
		},

		Tips: []string{
			"Compare a run with your applications' window and one with 0 to see if the window is the limit",
		},
		CommonIssues: nil,

		RFCSection: "Sections 3 and 4",
		SeeAlso:    []string{"pathcheck_throughput"},
	}
}

func tcpParameters() []Parameter {
	return []Parameter{
		{
			Name:       "Slowest Link",
			Setting:    "rfc6349.bottleneckMbps",
			Type:       "number (Mbps)",
			Default:    "0",
			Required:   false,
			TechDesc:   "The rate of the slowest link on the path, or the rate the service is sold at; 0 is the line rate",
			LaymanDesc: "The speed you pay for or expect",
			Example:    "0",
		},
		{
			Name:       "TCP Window",
			Setting:    "rfc6349.windowBytes",
			Type:       "number (bytes)",
			Default:    "0",
			Required:   false,
			TechDesc:   "Receive window and send buffer at both ends, for each stream; 0 leaves them to the operating system",
			LaymanDesc: "How much may be on its way at once",
			Example:    "0",
		},
		{
			Name: "Streams", Setting: "rfc6349.streams", Type: "number", Default: "1", Required: false,
			TechDesc:   "TCP connections at the same time, each way",
			LaymanDesc: "How many transfers run together",
			Example:    "1",
		},
		{
			Name: "Duration", Setting: "rfc6349.duration", Type: "number (seconds)", Default: "31", Required: false,
			TechDesc:   "Each way; RFC 6349 asks for more than 30 seconds",
			LaymanDesc: "How long each half of the test runs",
			Example:    "31",
		},
		{
			Name:       "Most Transfer Time Ratio",
			Setting:    "rfc6349.maxTransferTimeRatio",
			Type:       "number",
			Default:    "0",
			Required:   false,
			TechDesc:   "Actual over ideal transfer time that still passes; 0 for no limit",
			LaymanDesc: "How much slower than ideal is acceptable",
			Example:    "0",
		},
		{
			Name:       "Least TCP Efficiency",
			Setting:    "rfc6349.minEfficiencyPct",
			Type:       "number (percentage)",
			Default:    "0",
			Required:   false,
			TechDesc:   "Share of the bytes sent that were not sent again; 0 for no limit",
			LaymanDesc: "How little may be sent twice",
			Example:    "0",
		},
		{
			Name:       "Most Buffer Delay",
			Setting:    "rfc6349.maxBufferDelayPct",
			Type:       "number (percentage)",
			Default:    "0",
			Required:   false,
			TechDesc:   "Growth of the round trip under load over the baseline; 0 for no limit",
			LaymanDesc: "How much longer the trip may take when the path is busy",
			Example:    "0",
		},
	}
}

func rfc6349Category() Category {
	return Category{
		ID:       CatRFC6349,
		Name:     StandardRFC6349,
		FullName: "Framework for TCP Throughput Testing",
		Summary:  "What TCP achieves on a path, with the operating system at both ends.",
		Description: `RFC 6349 measures a path the way applications use it, over TCP. It compares a
transfer with the best the slowest link could do, and shows whether loss, queueing or
a small window held it back. Both ends run Stem and are paired.`,
		Tests:     []string{"rfc6349_throughput"},
		WhenToUse: "Finding out what file transfers and applications can really achieve",
		Standard:  StandardRFC6349,
		SeeAlso:   []string{CatPathCheck},
	}
}
