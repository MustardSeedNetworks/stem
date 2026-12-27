// SPDX-License-Identifier: BUSL-1.1

package help

func twoWayThroughput() TestHelp {
	return TestHelp{
		ID:       "two_way_throughput",
		Name:     "Two-Way Throughput Test",
		Standard: "Stem's own method",
		Category: StandardPathUDP,

		Summary: "Loads both directions of a path at once, each at its own rate.",

		TechDesc: `This computer sends UDP frames to the paired reflector, and the reflector sends a stream
of its own back at the same time. The first trial has both rates as you enter them. If a
direction loses more than you allow, Stem lowers its rate until it holds, while the other
direction keeps its load. For each direction the result gives:
• What was sent, what could not be sent, and what arrived
• The loss, and what the receiving computer dropped itself
• The highest rates found that hold together in one trial

The reflector sends from UDP port 3843, and receives there.`,

		LaymanDesc: `Checks upload and download at the same time, each at the speed you pay for.`,

		WhenToUse: `• Lines with different upload and download rates
• Finding out whether one direction slows the other down`,

		WhenNotToUse: `• Equipment that cannot run Stem: both ends must, and be paired
• Measuring delay (use the path RTT check)`,

		Parameters: twoWayParameters(),

		Metrics: []Metric{
			{
				Name: "Frame Loss, Each Direction", Unit: "%", GoodRange: "Within the loss you allow",
				BadMeaning: "The path does not carry that rate while the other direction is loaded",
			},
			{
				Name: "Frames Not Sent", Unit: "frames", GoodRange: "0",
				BadMeaning: "That computer is too slow for the rate, so the path was not tested at it",
			},
		},

		SuccessCriteria:    "Both directions are within the loss you allow at the rates you entered, in one trial",
		FailureExplanation: "At least one direction clearly lost more than you allow at the rate you entered",

		Examples: []Example{
			{
				Desc:    "A line with 100 Mbps up and 20 Mbps down",
				Command: "stem test -i eth0 --peer 192.0.2.10 -t two_way_throughput --rate-up 100 --rate-down 20",
				Output:  verdictPass,
			},
		},

		Tips: []string{
			"Rates count whole frames without preamble and gap. A line's rate is often lower than its link speed",
		},
		CommonIssues: nil,

		RFCSection: "",
		SeeAlso:    []string{"rfc6349_throughput", "pathcheck_throughput"},
	}
}

func twoWayParameters() []Parameter {
	return []Parameter{
		{
			Name: "Rate to the Reflector", Setting: "twoWay.upMbps", Flag: "--rate-up",
			Type: "number (Mbps)", Default: "100", Required: false,
			TechDesc:   "Rate of whole frames; the default is lower on a link that carries less",
			LaymanDesc: "The upload speed you pay for or expect",
			Example:    "100",
		},
		{
			Name: "Rate from the Reflector", Setting: "twoWay.downMbps", Flag: "--rate-down",
			Type: "number (Mbps)", Default: "100", Required: false,
			TechDesc:   "Rate of whole frames; the reflector refuses more than its own link carries",
			LaymanDesc: "The download speed you pay for or expect",
			Example:    "20",
		},
		{
			Name: "Loss Allowed to the Reflector", Setting: "twoWay.maxLossUpPct", Flag: "--max-loss-up",
			Type: "number (percentage)", Default: "0", Required: false,
			TechDesc:   "Frame loss that still passes in this direction",
			LaymanDesc: "How much may get lost on the way there",
			Example:    "0.1",
		},
		{
			Name: "Loss Allowed from the Reflector", Setting: "twoWay.maxLossDownPct", Flag: "--max-loss-down",
			Type: "number (percentage)", Default: "0", Required: false,
			TechDesc:   "Frame loss that still passes in this direction",
			LaymanDesc: "How much may get lost on the way back",
			Example:    "0.1",
		},
		{
			Name: "Frame Size", Setting: "twoWay.frameSize", Flag: "--frame-sizes",
			Type: "number (bytes)", Default: "1518", Required: false,
			TechDesc:   "One size for both directions, 70 bytes or more",
			LaymanDesc: "How big each test message is",
			Example:    "1518",
		},
		{
			Name: "Duration", Setting: "twoWay.duration", Flag: "--duration",
			Type: "number (seconds)", Default: "60", Required: false,
			TechDesc:   "Measured time of each trial; a search takes several trials and at most an hour",
			LaymanDesc: "How long each attempt runs",
			Example:    "30",
		},
	}
}

func testCommandTwoWayFlags() []FlagHelp {
	return []FlagHelp{
		{
			Long:       "--rate-up",
			Type:       TypeFloat,
			Default:    "0",
			TechDesc:   "Rate to the reflector in Mbps, for two_way_throughput; 0 is 100, or less on a slow link",
			LaymanDesc: "Upload speed to test at",
		},
		{
			Long:       "--rate-down",
			Type:       TypeFloat,
			Default:    "0",
			TechDesc:   "Rate from the reflector in Mbps, for two_way_throughput; 0 is 100, or less on a slow link",
			LaymanDesc: "Download speed to test at",
		},
		{
			Long:       "--max-loss-up",
			Type:       TypeFloat,
			Default:    "0",
			TechDesc:   "Allowed frame loss percentage to the reflector, for two_way_throughput",
			LaymanDesc: "How much may be lost on the way there",
		},
		{
			Long:       "--max-loss-down",
			Type:       TypeFloat,
			Default:    "0",
			TechDesc:   "Allowed frame loss percentage from the reflector, for two_way_throughput",
			LaymanDesc: "How much may be lost on the way back",
		},
	}
}
