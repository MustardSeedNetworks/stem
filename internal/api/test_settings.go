// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
)

const (
	maxPercent = 100.0

	// The segment sizes a path check can send: IPv4's minimum (RFC 9293) to the
	// payload of a 9000-byte packet.
	minMSS     = 536
	maxMSS     = 8960
	maxStreams = 64
)

// validateTestSettings refuses a setting the step's test cannot honor, naming
// the field. A setting that was accepted and then ignored would leave the run
// judged on something other than what was asked.
func validateTestSettings(step RunPlanStep) error {
	if step.Config == nil {
		return nil
	}
	if err := checkMarks(step.Config.marks(step.TestType)); err != nil {
		return err
	}
	if rfc2544 := step.Config.RFC2544; rfc2544 != nil && IsRFC2544Test(step.TestType) {
		return checkTrials(step.TestType, rfc2544.Trials)
	}
	if tsn := step.Config.TSN; tsn != nil && isTSNTest(step.TestType) {
		return checkPercent("maxLossPct", "TSN loss limit", tsn.MaxLossPct)
	}
	if y1564 := step.Config.Y1564; y1564 != nil && IsServiceActivationTest(step.TestType) {
		return checkBandwidthProfile(step.TestType, y1564)
	}
	if rfc2889 := step.Config.RFC2889; rfc2889 != nil && isRFC2889Test(step.TestType) {
		return cmp.Or(
			checkPercent("acceptableLoss", "acceptable loss", rfc2889.AcceptableLoss),
			checkBroadcastTime(step),
		)
	}
	if tcp := step.Config.RFC6349; tcp != nil && step.TestType == certify.TestTCPThroughput {
		return checkTCP(tcp)
	}
	if path := step.Config.PathCheck; path != nil && isPathCheckTest(step.TestType) {
		return checkPathCheck(path)
	}
	return nil
}

// RepeatsTrials reports whether an RFC 2544 test runs as often as its trials
// setting says and averages. The others run once: a search or a sweep decides
// how many trials it needs.
func RepeatsTrials(testType string) bool {
	return modtypes.UsesSetting(testType, "trials")
}

// checkTrials refuses a number of trials that testType would ignore (stem#2502).
// 0 is "unset".
func checkTrials(testType string, trials int) error {
	switch {
	case trials < 0:
		return apierr.Invalid("trials", "The number of trials is below 0.",
			"Choose 1 or more, or leave it out for the default of 3.")
	case trials != 0 && !RepeatsTrials(testType):
		return apierr.Invalid("trials", testType+" does not repeat its measurement.",
			"Leave the number of trials out. It applies to rfc2544_back_to_back and rfc2544_system_recovery.")
	default:
		return nil
	}
}

func checkPercent(field, name string, value float64) error {
	if value >= 0 && value <= maxPercent {
		return nil
	}
	return apierr.Invalid(field,
		fmt.Sprintf("The %s %g%% is outside 0%% to 100%%.", name, value),
		"Choose a percentage from 0 to 100. 0 allows no loss.")
}

// checkPathCheck refuses a path check no measurement could meet, or whose
// frames cannot be sent. A size, window, stream count or duration of 0 is
// "unset"; the RTT limits have no such reading, so the maximum must be given.
func checkPathCheck(c *PathCheckTestConfig) error {
	switch {
	case c.TargetRateMbps < 0:
		return apierr.Invalid("targetRateMbps", "The target rate is below 0 Mbps.",
			"Set the rate the path should carry, or 0 for what the line carries.")
	case c.MinRTTMs < 0:
		return apierr.Invalid("minRTTMs", "The minimum RTT is below 0 ms.", "Set 0 for no lower limit.")
	case c.MaxRTTMs <= 0 || c.MaxRTTMs < c.MinRTTMs:
		return apierr.Invalid("maxRTTMs",
			fmt.Sprintf("No path can meet a maximum RTT of %g ms with a minimum of %g ms.", c.MaxRTTMs, c.MinRTTMs),
			"Set the highest baseline RTT that passes, above 0 and at least the minimum.")
	case c.MSS != 0 && (c.MSS < minMSS || c.MSS > maxMSS):
		return apierr.Invalid("mss",
			fmt.Sprintf("The segment size %d is outside %d to %d bytes.", c.MSS, minMSS, maxMSS),
			"Choose a size within that range, or 0 for the default of 1460.")
	case c.ParallelStreams > maxStreams:
		return apierr.Invalid("parallelStreams",
			fmt.Sprintf("%d streams is above the limit of %d.", c.ParallelStreams, maxStreams),
			"Choose 1 to 64 streams.")
	}
	return nil
}

// checkBandwidthProfile refuses the parts of a bandwidth profile that testType
// does not exercise.
func checkBandwidthProfile(testType string, c *Y1564TestConfig) error {
	switch {
	case c.EIR < 0:
		return apierr.Invalid("eir", "The EIR is below 0 Mbps.", "Set the service's excess rate, or 0 for none.")
	case c.EIR != 0 && !servicetest.TestsAboveCIR(testType):
		return apierr.Invalid("eir", testType+" runs at the CIR and does not test the excess information rate.",
			"Leave the EIR out, or run y1564_config or y1564.")
	case c.Policing && !servicetest.TestsAboveCIR(testType):
		return apierr.Invalid("policing", testType+" does not test traffic policing.",
			"Turn it off, or run y1564_config or y1564.")
	case c.CBS != 0:
		return apierr.Invalid("cbs", "Stem does not test burst sizes, which Y.1564 makes optional.",
			"Leave the CBS out.")
	case c.EBS != 0:
		return apierr.Invalid("ebs", "Stem does not test burst sizes, which Y.1564 makes optional.",
			"Leave the EBS out.")
	default:
		return nil
	}
}

// checkBroadcastTime refuses a broadcast test that could outlast its session with the
// reflector, which would only show after the tests before it.
func checkBroadcastTime(step RunPlanStep) error {
	if step.TestType != certify.TestRFC2889Broadcast {
		return nil
	}
	duration, warmup := certify.BroadcastTrial(convertToModuleConfig("", step.TestType, step.Config))
	longest := certify.LongestBroadcastTrial(maxSessionTime)
	if duration+warmup <= longest {
		return nil
	}
	field, why := "duration", i18n.OverBroadcastTrial((longest-warmup).Seconds(), warmup.Seconds())
	if longest-warmup < time.Second {
		field, why = "warmup", i18n.OverBroadcastWarmup((longest - time.Second).Seconds())
	}
	text := failed(why)
	return apierr.Wrap(&failureError{failure: why, cause: "the broadcast test could outlast its session"},
		apierr.InvalidInput, text.Message, text.Hint).WithField(field)
}

// checkTCP refuses a TCP test that could not run, or a limit nothing could meet.
func checkTCP(c *RFC6349TestConfig) error {
	const minWindow, maxWindow, maxSeconds = 4 << 10, 1 << 30, 300
	switch {
	case c.BottleneckMbps < 0:
		return apierr.Invalid("bottleneckMbps", "The path's rate is below 0 Mbps.",
			"Set the rate of the slowest link, or 0 for the line rate.")
	case c.Streams > maxStreams:
		return apierr.Invalid("streams", fmt.Sprintf("%d streams is above the limit of %d.", c.Streams, maxStreams),
			"Choose 1 to 64 streams.")
	case c.Duration > maxSeconds:
		return apierr.Invalid(
			"duration",
			fmt.Sprintf("%d seconds each way is above the limit of %d.", c.Duration, maxSeconds),
			"Choose a shorter duration.",
		)
	case c.WindowBytes != 0 && (c.WindowBytes < minWindow || c.WindowBytes > maxWindow):
		return apierr.Invalid("windowBytes",
			fmt.Sprintf("The window %d is outside %d to %d bytes.", c.WindowBytes, minWindow, maxWindow),
			"Choose a size within that range, or 0 to leave it to the operating system.")
	case c.MaxTransferTimeRatio != 0 && c.MaxTransferTimeRatio < 1:
		return apierr.Invalid(
			"maxTransferTimeRatio",
			"No transfer can take less than its ideal time, which is a ratio of 1.",
			"Set the highest ratio that passes, at least 1, or 0 for no limit.",
		)
	case c.MaxBufferDelayPct < 0:
		return apierr.Invalid("maxBufferDelayPct", "The buffer delay limit is below 0 %.", "Set 0 for no limit.")
	}
	return checkPercent("minEfficiencyPct", "TCP efficiency", c.MinEfficiencyPct)
}
