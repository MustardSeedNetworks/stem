/*
 * Stem - Test Documentation
 *
 * UDP probe help content.
 */

package help

// ============================================================================
// UDP probe - round-trip delay and loss at a steady interval.
// ============================================================================

func udpProbe() TestHelp {
	return buildTestHelp(
		testHelpMeta{
			ID:       "udp_probe",
			Name:     "UDP Probe",
			Standard: "None",
			Category: StandardProbe,
		},
		testHelpDescriptions{
			Summary: "Measures round-trip delay and loss with a light stream of UDP frames.",
			TechDesc: `Sends a set number of UDP frames, one at each interval, to the reflector and
	reports how many came back and the shortest, average and longest round trip.

	These are not Ethernet OAM frames (ITU-T G.8013/Y.1731, EtherType 0x8902), so
	they cannot test a MEP in a switch or in another vendor's equipment.`,
			LaymanDesc: `Sends a few small messages to the other end and times how long each takes to come
	back. It answers two questions: is the other end reachable, and how far away is it?`,
		},
		testHelpUsage{
			WhenToUse: `• Checking that the reflector answers before a longer test
	• Measuring round-trip delay and loss without loading the link`,
			WhenNotToUse: `• Ethernet OAM: testing a MEP, or monitoring a carrier service
	• One-way delay, which needs synchronized clocks at both ends`,
		},
		testHelpDetails{
			Parameters: []Parameter{
				{
					Name: "Count", Setting: "probe.count", Type: "integer (1-10000)", Default: "10",
					TechDesc: "Frames to send", LaymanDesc: "How many messages to send", Example: "100",
				},
				{
					Name: "Interval", Setting: "probe.intervalMs", Type: "integer (milliseconds)", Default: "100",
					TechDesc: "Time between frames", LaymanDesc: "How long to wait between messages", Example: "1000",
				},
				{
					Name: "Frame Size", Setting: "probe.frameSize", Type: "integer (bytes)", Default: "128",
					TechDesc: "Ethernet frame size, at least 70 bytes", LaymanDesc: "How big each message is",
					Example: "1518",
				},
			},
			Metrics: []Metric{
				{
					Name: "Round-Trip Time", Unit: "microseconds", GoodRange: "Informational",
					BadMeaning: "The path is long or busy",
				},
				{
					Name: "Loss", Unit: "percentage", GoodRange: "0%",
					BadMeaning: "Frames are lost on the way there or back",
				},
			},
			SuccessCriteria:    "None: the probe has no limits, so it gives no pass or fail",
			FailureExplanation: "An error means that nothing came back",
			Examples: []Example{
				{
					Desc:    "Probe a reflector",
					Command: "stem test -i eth0 --peer 192.0.2.10 -t udp_probe",
					Output:  "Verdict: inconclusive",
				},
			},
			Tips:         nil,
			CommonIssues: nil,
			RFCSection:   "",
			SeeAlso:      []string{TestTypeLatency, TestTypeFrameLoss},
		},
	)
}

func udpProbeCategory() Category {
	return Category{
		ID:       CatProbe,
		Name:     StandardProbe,
		FullName: "Round-Trip Delay and Loss, UDP Probe",
		Summary:  "Round-trip delay and loss with a light stream of UDP frames.",
		Description: `The probe sends UDP frames to the reflector and times them. It is not Ethernet
OAM (ITU-T G.8013/Y.1731) and cannot test a MEP.`,
		Tests:     []string{"udp_probe"},
		WhenToUse: "Checking reachability, and round-trip delay without loading the link",
		Standard:  "None",
		SeeAlso:   []string{CatRFC2544},
	}
}
