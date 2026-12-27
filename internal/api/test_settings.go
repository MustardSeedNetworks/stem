// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
)

// maxStreams is the most TCP streams a test can ask for (setting_limits.json).
const maxStreams = 64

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
	if y1564 := step.Config.Y1564; y1564 != nil && IsServiceActivationTest(step.TestType) {
		return checkBandwidthProfile(step.TestType, y1564)
	}
	if rfc2889 := step.Config.RFC2889; rfc2889 != nil && isRFC2889Test(step.TestType) {
		return checkBroadcastTime(step)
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
	case trials != 0 && !RepeatsTrials(testType):
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedTrialsNotUsed,
			apierr.Values{"test": testType},
		).WithField("trials")
	default:
		return nil
	}
}

// checkPathCheck refuses a path check no measurement could meet.
func checkPathCheck(c *PathCheckTestConfig) error {
	if c.MaxRTTMs <= 0 || c.MaxRTTMs < c.MinRTTMs {
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedPathRTT,
			apierr.Values{"maximum": c.MaxRTTMs, "minimum": c.MinRTTMs},
		).WithField("maxRTTMs")
	}
	return nil
}

// checkBandwidthProfile refuses the parts of a bandwidth profile that testType
// does not exercise.
func checkBandwidthProfile(testType string, c *Y1564TestConfig) error {
	switch {
	case c.EIR != 0 && !servicetest.TestsAboveCIR(testType):
		return refuse(apierr.InvalidInput, i18n.RefusedEIRNotTested, apierr.Values{"test": testType}).WithField("eir")
	case c.Policing && !servicetest.TestsAboveCIR(testType):
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedPolicingNotTested,
			apierr.Values{"test": testType},
		).WithField("policing")
	case c.CBS != 0:
		return refuse(apierr.InvalidInput, i18n.RefusedBurstNotTested, nil).WithField("cbs")
	case c.EBS != 0:
		return refuse(apierr.InvalidInput, i18n.RefusedBurstNotTested, nil).WithField("ebs")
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
	return refuseFor(apierr.InvalidInput, why).
		WithCause(&failureError{failure: why, cause: "the broadcast test could outlast its session"}).WithField(field)
}
