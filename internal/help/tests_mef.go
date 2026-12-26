/*
 * Stem - Test Documentation
 *
 * MEF test help content.
 */

package help

// ============================================================================
// MEF Tests - Carrier Ethernet Service Tests.
// ============================================================================

func mefConfig() TestHelp {
	return buildTestHelp(
		testHelpMeta{
			ID:       "mef_config",
			Name:     "MEF Service Configuration Test",
			Standard: standardMEF481,
			Category: StandardMEF,
		},
		mefConfigDescriptions(),
		mefConfigUsage(),
		mefConfigDetails(),
	)
}

func mefConfigDescriptions() testHelpDescriptions {
	return testHelpDescriptions{
		Summary: "Checks a service at 25, 50, 75 and 100% of its CIR against your limits.",
		TechDesc: `The MEF Service Configuration Test validates that a carrier ethernet
service carries its CIR in steps of 25%, 50%, 75% and 100%, with the mean frame delay,
frame delay range and frame loss ratio within your limits at each. All are round trips.
It does not test the EIR, traffic policing, burst sizes or classes of service (CoS).`,
		LaymanDesc: `Checks that a business ethernet service carries the speed it was sold with, using
the measures defined by MEF, the industry group for these services.

At each step up to the full speed it checks:
• Delay: how long data takes there and back
• Steadiness: how much that delay varies
• Loss: whether any data goes missing`,
	}
}

func mefConfigUsage() testHelpUsage {
	return testHelpUsage{
		WhenToUse:    `• Checking a new or changed carrier ethernet service at its CIR`,
		WhenNotToUse: `• Services with an EIR or several classes of service, which it does not test`,
	}
}

func mefConfigDetails() testHelpDetails {
	return testHelpDetails{
		Parameters:         mefConfigParameters(),
		Metrics:            mefConfigMetrics(),
		SuccessCriteria:    "",
		FailureExplanation: "",
		Examples:           mefConfigExamples(),
		Tips:               nil,
		CommonIssues:       nil,
		RFCSection:         "",
		SeeAlso:            []string{"y1564_config", "mef_perf"},
	}
}

func mefConfigParameters() []Parameter {
	return []Parameter{
		{
			Name:       TermCIR,
			Setting:    SettingY1564CIR,
			Flag:       FlagCIR,
			Type:       "float (Mbps)",
			Default:    "100",
			Required:   true,
			TechDesc:   TermCIRFull,
			LaymanDesc: "Guaranteed bandwidth",
			Example:    ExampleCIR100,
		},
	}
}

func mefConfigMetrics() []Metric {
	return []Metric{
		{
			Name: "Mean Frame Delay", Unit: "microseconds", GoodRange: "Within your limit",
			BadMeaning: "The service is slower than you allow",
		},
		{
			Name: "Frame Loss Ratio", Unit: "percentage", GoodRange: "Within your limit",
			BadMeaning: "The service drops frames at or below its CIR",
		},
	}
}

func mefConfigExamples() []Example {
	return []Example{
		{
			Desc:    "MEF configuration test",
			Command: "stem test -i eth0 --peer 192.0.2.10 -t mef_config --cir 100",
			Output:  verdictPass,
		},
	}
}

func mefPerformance() TestHelp {
	return TestHelp{
		ID:       "mef_perf",
		Name:     "MEF Performance Test",
		Standard: standardMEF481,
		Category: StandardMEF,

		Summary: "Runs a service at its CIR and checks the whole run against your limits.",

		TechDesc: `The MEF Performance Test runs the service at its CIR for the time you set and
judges the mean frame delay, frame delay range and frame loss ratio of the whole run
against your limits. All are round trips.`,

		LaymanDesc: `Long-running test to make sure your carrier service stays good
over time, not just during a quick test.

Runs at the full speed you bought for as long as you set, to check that it holds up.

This catches problems that only show up after running for a while.`,

		WhenToUse: `• After MEF Config test passes
• Extended service validation
• Pre-production sign-off`,

		WhenNotToUse: `• Quick spot checks`,

		Parameters: []Parameter{
			{
				Name:       LabelDuration,
				Setting:    SettingY1564PerfDuration,
				Flag:       FlagDuration,
				Type:       "integer (seconds)",
				Default:    "60",
				Required:   false,
				TechDesc:   "Test duration",
				LaymanDesc: "How long to run",
				Example:    ExampleDuration,
			},
		},

		Metrics: nil,

		SuccessCriteria:    "",
		FailureExplanation: "",

		Examples: []Example{
			{
				Desc:    "MEF performance test",
				Command: "stem test -i eth0 --peer 192.0.2.10 -t mef_perf --cir 100",
				Output:  verdictPass,
			},
		},

		Tips:         nil,
		CommonIssues: nil,

		RFCSection: "",
		SeeAlso:    []string{"mef_config", "y1564_perf"},
	}
}

func mefFull() TestHelp {
	return TestHelp{
		ID:       "mef",
		Name:     "MEF Full Test Suite",
		Standard: standardMEF481,
		Category: StandardMEF,

		Summary: "The configuration test, then the performance test if it passed.",

		TechDesc: `Runs the MEF Service Configuration Test and, if it passes, the MEF
Performance Test. The metrics are those of MEF 48.1, measured as round trips.
The result is a comparison with your limits, not a certification.`,

		LaymanDesc: `Every MEF test in one run.

1. Configuration Test - check the service in steps up to its full speed
2. Performance Test - if step 1 passed, check that it stays good over time`,

		WhenToUse: `• Checking a new or changed carrier ethernet service against your limits`,

		WhenNotToUse: `• Troubleshooting (use individual tests)`,

		Parameters: nil,

		Metrics: nil,

		SuccessCriteria:    "",
		FailureExplanation: "",

		Examples: []Example{
			{
				Desc:    "Full MEF test",
				Command: "stem test -i eth0 --peer 192.0.2.10 -t mef --cir 100",
				Output:  verdictPass,
			},
		},

		Tips:         nil,
		CommonIssues: nil,

		RFCSection: "",
		SeeAlso:    []string{"mef_config", "mef_perf", "y1564"},
	}
}
