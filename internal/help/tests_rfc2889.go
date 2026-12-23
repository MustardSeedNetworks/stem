/*
 * Stem - Test Documentation
 *
 * RFC 2889 test help content.
 */

package help

// ============================================================================
// RFC 2889 - Benchmarking Methodology for LAN Switching Devices.
// ============================================================================

func rfc2889Forwarding() TestHelp {
	return TestHelp{
		ID:       "rfc2889_forwarding",
		Name:     "Two-Port Forwarding Test",
		Standard: "RFC 2889 Section 5.1.4",
		Category: StandardRFC2889,

		Summary: "Measures how fast a switch moves frames between two of its ports.",

		TechDesc: `The test master is on one switch port and the reflector on another. The test
searches for the throughput, the highest rate without loss, then offers the full
line rate and measures the rate frames come back at. It reports:
• Throughput (section 5.1.4.1)
• The highest forwarding rate of any trial, with the load offered (5.1.4.2)
• The forwarding rate at maximum offered load, with the load offered (5.1.4.2)

Each frame crosses the switch twice, so a loss may be on either pass.

Stem uses two ports, so this is not RFC 2889's full mesh. The address caching (5.7),
address learning (5.8) and congestion control (5.5) tests need three or four ports,
and Stem does not run them.`,

		LaymanDesc: `Sends data through a switch from one port to another, faster and faster, and finds
the point where the switch starts to drop some of it.

It then sends as fast as the line allows and measures how much still gets through.`,

		WhenToUse: `• Checking that a switch forwards at line rate between two ports
• Comparing two ports, or a switch before and after a change`,

		WhenNotToUse: `• Measuring what a switch carries with every port busy
• Service provider testing (use Y.1564)`,

		Parameters: []Parameter{
			{
				Name:       "Acceptable Loss",
				Setting:    "rfc2889.acceptableLoss",
				Type:       "number (percentage)",
				Default:    "0",
				Required:   false,
				TechDesc:   "Loss a trial may have and still count towards the throughput; RFC 2889 uses 0",
				LaymanDesc: "How much missing data to put up with",
				Example:    "0",
			},
		},

		Metrics: []Metric{
			{
				Name:       "Throughput",
				Unit:       "frames per second",
				GoodRange:  "Line rate",
				BadMeaning: "The switch drops frames below line rate",
			},
			{
				Name:       "Forwarding Rate at Maximum Offered Load",
				Unit:       "frames per second",
				GoodRange:  "The load that was offered",
				BadMeaning: "The switch forwards less than it is offered under full load",
			},
		},

		SuccessCriteria:    "A rate was found that the switch forwards within the acceptable loss",
		FailureExplanation: "The switch lost frames at every rate tried",

		Examples: []Example{
			{
				Desc:    "Two-port forwarding test",
				Command: "stem test -i eth0 --peer 192.0.2.10 -t rfc2889_forwarding",
				Output:  verdictPass,
			},
		},

		Tips:         nil,
		CommonIssues: nil,

		RFCSection: "Section 5.1.4",
		SeeAlso:    []string{TestTypeThroughput},
	}
}

func rfc2889Broadcast() TestHelp {
	return TestHelp{
		ID:       "rfc2889_broadcast",
		Name:     "Broadcast Forwarding Test",
		Standard: "RFC 2889 Section 5.10",
		Category: StandardRFC2889,

		Summary: "Measures how fast a switch forwards broadcast frames, and how long one takes.",

		TechDesc: `Every frame goes to the broadcast address, and the reflector answers each one with a
unicast frame. The search is the two-port forwarding test's, and ten single frames
then give the latency. It reports:
• Throughput and forwarding rates, each with the load offered
• The round-trip latency of one broadcast frame with no other load

A loss may be of the broadcast or of its answer. RFC 2889 uses several receiving
ports; Stem uses one.

A reflector answers broadcasts only for the test master it is paired with, so save it
on the Devices page and pair it there first.`,

		LaymanDesc: `Sends messages meant for everyone through a switch, faster and faster, and finds the
point where it starts to drop some.`,

		WhenToUse: `• Checking that a switch forwards broadcasts at the rate you need
• Finding the rate at which a switch's storm control starts to drop them`,

		WhenNotToUse: `• A network that carries other traffic: every device on it receives every frame`,

		Parameters: rfc2889Forwarding().Parameters,

		Metrics: []Metric{
			{
				Name:       "Throughput",
				Unit:       "frames per second",
				GoodRange:  "Line rate, or the switch's broadcast limit",
				BadMeaning: "The switch drops broadcast frames below that rate",
			},
			{
				Name:       "Latency",
				Unit:       "microseconds, round trip",
				GoodRange:  "Close to the two-port latency",
				BadMeaning: "The switch handles broadcast frames in software",
			},
		},

		SuccessCriteria:    "A rate was found that the switch forwards within the acceptable loss",
		FailureExplanation: "The switch lost frames at every rate tried, or limits broadcast traffic",

		Examples: []Example{
			{
				Desc:    "Broadcast forwarding test",
				Command: "stem test -i eth0 --peer 192.0.2.10 -t rfc2889_broadcast",
				Output:  verdictPass,
			},
		},

		Tips:         nil,
		CommonIssues: nil,

		RFCSection: "Section 5.10",
		SeeAlso:    []string{"rfc2889_forwarding"},
	}
}
