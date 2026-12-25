// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"fmt"
	"slices"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Every measurement judges itself here (#1463, #2494). A judgement is a pass
// only when the measurement holds traffic and met criteria that were actually
// applied to it; a test with nothing to judge against is inconclusive.

// ErrCancelled reports a test that was stopped before it finished. What it had
// measured by then is not a result.
var ErrCancelled = errors.New("the test was cancelled")

// Limits the dataplane applies itself, which no test configuration changes.
// TestDataplaneLimitsMatchTheHeader holds them to rfc2544.h.
const (
	PathCheckMinThroughputPct = 90.0
	PathCheckMinDeliveryPct   = 95.0
	// GeneratorTolerance is how far short of its rate a trial may be sent and still
	// count as sent at that rate.
	GeneratorTolerance = 0.10
	// catchUpMs is the longest stop that the pacer makes up in full: CATCH_UP_MAX_NS in pacing.c.
	catchUpMs = 10.0
)

// Reasons a judgement is not a pass.
const (
	reasonCriteriaNotMet = "the service did not meet its acceptance criteria"
	reasonNoCriteria     = "measured, with no acceptance criteria to judge it against"
	reasonLossTooHigh    = "no trial met the acceptable loss"
	// adviceBusy ends the reason of every run this computer could not drive.
	adviceBusy = ". This computer may be too busy: close other programs, use larger frames or use a faster computer, " +
		"then run the test again"
	// adviceStopped ends the reason of a stream that was cut short by standing still, not
	// by a computer that is too slow throughout.
	adviceStopped = ". Something held Stem up for as long as %.0f ms, as another program or hardware monitoring can: " +
		"test for longer, at a lower rate or from another computer"
	// reasonHostLostAll is a search with no rate, because this computer could have
	// caused the loss at every one.
	reasonHostLostAll = "every rate lost frames, and this computer could have caused that itself, so no rate was found" +
		adviceBusy
	// reasonHostBehind is a miss that this computer could have caused itself.
	reasonHostBehind = "this computer fell behind while testing, and that alone could explain the limits that were missed, " +
		"so the service was not judged" + adviceBusy
	reasonNotJudged = "a limit was not judged"
)

// judgeMarks judges a test by its limits. One that was missed fails it, unless this
// computer could have caused every miss itself. Limits that were kept at less than the
// rate to test at are for the caller to tell from a pass.
func judgeMarks(marks []*modtypes.Mark) modtypes.Judgement {
	behind := func(m *modtypes.Mark) bool { return m.Reason == modtypes.ComputerBehind }
	unkept := func(m *modtypes.Mark) bool { return m.State != modtypes.Met && m.Reason != modtypes.SentTooLittle }
	switch {
	case slices.ContainsFunc(marks, missed):
		return modtypes.Fail(reasonCriteriaNotMet)
	case slices.ContainsFunc(marks, behind):
		return modtypes.Inconclusive(reasonHostBehind)
	case len(marks) == 0 || slices.ContainsFunc(marks, unkept):
		return modtypes.Inconclusive(reasonNotJudged)
	default:
		return modtypes.Pass()
	}
}

func missed(m *modtypes.Mark) bool { return m.State == modtypes.NotMet }

// notAllTimed judges a test whose delay limits cover only some of the frames
// that came back. It is an error, not a miss: the frames left out may be the
// slow ones, or not.
func notAllTimed(untimed, timed uint64) modtypes.Judgement {
	return modtypes.NotMeasured(fmt.Sprintf(
		"%d of the %d frames that came back could not be timed, so the delay limits were not judged",
		untimed, untimed+timed))
}

// notMeasured judges a test that sent nothing or got nothing back.
func notMeasured(err error) modtypes.Judgement {
	return modtypes.NotMeasured("the test " + err.Error())
}

// LatencyResults is one RFC 2544 latency measurement per load level.
type LatencyResults []LatencyResultCLI

// FrameLossResults is one RFC 2544 frame loss measurement per offered rate.
type FrameLossResults []FrameLossResultCLI

// Y1564FullResult is a Y.1564 configuration test and the performance test that
// followed it.
type Y1564FullResult struct {
	Config      *Y1564ConfigResult `json:"config,omitempty"`
	Performance *Y1564PerfResult   `json:"performance,omitempty"`
}

// MEFFullResult is a MEF configuration test and the performance test that
// followed it. Performance is nil when the configuration did not pass: the
// performance test then does not run.
type MEFFullResult struct {
	Config      *MEFConfigResult `json:"config,omitempty"`
	Performance *MEFPerfResult   `json:"performance,omitempty"`
}

// Judge passes a search that found a rate within the acceptable loss. One the
// test master could not drive that far found its own limit, not the device's.
func (r *ThroughputResultCLI) Judge() modtypes.Judgement {
	switch {
	case r.OfferedRatePct <= 0 && r.GeneratorLimited:
		return modtypes.Inconclusive(reasonHostLostAll)
	case r.OfferedRatePct <= 0:
		return modtypes.Fail(ErrThroughputNoPassingRate.Error())
	case r.MaxRatePPS <= 0:
		return notMeasured(ErrNoTrialsRun)
	case r.GeneratorLimited:
		return masterLimited(r.MaxRatePPS)
	default:
		return modtypes.Pass()
	}
}

// Judge is inconclusive: RFC 2544 latency has no threshold.
func (LatencyResults) Judge() modtypes.Judgement { return modtypes.Inconclusive(reasonNoCriteria) }

// Judge is inconclusive: RFC 2544 frame loss is a curve, with no threshold. It
// says when this computer spoiled part of the curve.
func (r FrameLossResults) Judge() modtypes.Judgement {
	short, spoiled := 0, 0
	for _, row := range r {
		if row.SentPct > 0 && row.SentPct < row.OfferedPct*(1-GeneratorTolerance) {
			short++
		}
		if row.HostLossPct > 0 {
			spoiled++
		}
	}
	switch {
	case spoiled > 0:
		return modtypes.Inconclusive(fmt.Sprintf(
			"at %d of the %d rates this computer could have caused some of the loss itself, "+
				"so the device may lose less than is shown there"+adviceBusy, spoiled, len(r)))
	case short > 0:
		return modtypes.Inconclusive(fmt.Sprintf(
			"at %d of the %d rates this computer sent less than it should, so the loss shown there is at the "+
				"lower rate it sent"+adviceBusy, short, len(r)))
	default:
		return modtypes.Inconclusive(reasonNoCriteria)
	}
}

// nothingReturned reports a test that got no frame back at any rate. It says nothing
// about the service: the reflector may not be there, or not answer Stem (stem#2635).
func (r *Y1564ConfigResult) nothingReturned() bool {
	for _, step := range r.Steps {
		if step.FramesRx > 0 {
			return false
		}
	}
	for _, check := range []*Y1564RateCheck{r.Excess, r.Policing} {
		if check != nil && check.ReceivedRateMbps > 0 {
			return false
		}
	}
	return true
}

// Judge applies the dataplane's verdict to a service whose every step was sent.
func (r *Y1564ConfigResult) Judge() modtypes.Judgement {
	if r.NothingTransmitted() {
		return modtypes.NotMeasured(ErrY1564NothingTransmitted.Error())
	}
	if r.nothingReturned() {
		return notMeasured(ErrNoFramesReturned)
	}
	for _, step := range r.Steps {
		if step.FramesUntimed > 0 {
			return notAllTimed(step.FramesUntimed, step.FramesTimed)
		}
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass {
		return r.belowTarget()
	}
	for _, check := range []*Y1564RateCheck{r.Excess, r.Policing} {
		if check != nil && missed(&check.Rate) {
			return modtypes.Fail(check.reason())
		}
	}
	return judged
}

// belowTarget is a pass, unless a stream was sent at less than its rate.
func (r *Y1564ConfigResult) belowTarget() modtypes.Judgement {
	for _, step := range r.Steps {
		if step.GeneratorLimited {
			return belowTarget(step.OfferedRateMbps, step.TargetRateMbps, step.HostStallMaxMs, step.FirstAttempt)
		}
	}
	for _, check := range []*Y1564RateCheck{r.Excess, r.Policing} {
		if check != nil && check.GeneratorLimited {
			return belowTarget(check.OfferedRateMbps, check.TargetRateMbps, check.HostStallMaxMs, check.FirstAttempt)
		}
	}
	return modtypes.Pass()
}

// Judge applies the dataplane's verdict to a service that was sent and answered.
func (r *Y1564PerfResult) Judge() modtypes.Judgement {
	if r.FramesTx > 0 && r.FramesRx == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	return r.judgeAnswered()
}

// judgeAnswered judges a service whose reflector is known to answer, so that getting
// nothing back is the service's doing.
func (r *Y1564PerfResult) judgeAnswered() modtypes.Judgement {
	if r.NothingTransmitted() {
		return modtypes.NotMeasured(ErrY1564NothingTransmitted.Error())
	}
	if r.FramesUntimed > 0 {
		return notAllTimed(r.FramesUntimed, r.FramesTimed)
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass && r.GeneratorLimited {
		return belowTarget(r.OfferedRateMbps, r.TargetRateMbps, r.HostStallMaxMs, nil)
	}
	return judged
}

// Judge passes a service whose two halves both passed. A configuration test that passed
// got its frames back.
func (r *Y1564FullResult) Judge() modtypes.Judgement {
	return firstNotPassed(r.Config.Judge(), r.Performance.judgeAnswered())
}

// Judge applies the dataplane's verdict to a service whose every step was sent.
func (r *MEFConfigResult) Judge() modtypes.Judgement {
	if r.NumSteps == 0 {
		return notMeasured(ErrNoTrialsRun)
	}
	steps := r.Steps[:min(int(r.NumSteps), len(r.Steps))]
	if slices.ContainsFunc(steps, func(step MEFStepResult) bool { return step.FramesTx == 0 }) {
		return notMeasured(ErrNoTrialsRun)
	}
	if !slices.ContainsFunc(steps, func(step MEFStepResult) bool { return step.FramesRx > 0 }) {
		return notMeasured(ErrNoFramesReturned)
	}
	for _, step := range steps {
		if step.FramesUntimed > 0 {
			return notAllTimed(step.FramesUntimed, step.FramesTimed)
		}
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict != modtypes.VerdictPass {
		return judged
	}
	for _, step := range steps {
		if step.GeneratorLimited {
			return belowTarget(step.OfferedRateMbps, step.TargetRateMbps, step.HostStallMaxMs, step.FirstAttempt)
		}
	}
	return judged
}

// Judge applies the dataplane's verdict to a service that was sent and answered.
func (r *MEFPerfResult) Judge() modtypes.Judgement {
	if r.FramesTx > 0 && r.FramesRx == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	return r.judgeAnswered()
}

// judgeAnswered judges a service whose reflector is known to answer.
func (r *MEFPerfResult) judgeAnswered() modtypes.Judgement {
	if r.FramesTx == 0 {
		return notMeasured(ErrNoTrialsRun)
	}
	if r.FramesUntimed > 0 {
		return notAllTimed(r.FramesUntimed, r.FramesTimed)
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass && r.GeneratorLimited {
		return belowTarget(r.OfferedRateMbps, r.TargetRateMbps, r.HostStallMaxMs, nil)
	}
	return judged
}

// Judge passes a service whose two halves both passed. A configuration test that passed
// got its frames back.
func (r *MEFFullResult) Judge() modtypes.Judgement {
	if r.Performance == nil {
		return r.Config.Judge()
	}
	return firstNotPassed(r.Config.Judge(), r.Performance.judgeAnswered())
}

// firstNotPassed is the judgement of a test made of consecutive phases, where
// a later phase means nothing once an earlier one has not passed.
func firstNotPassed(phases ...modtypes.Judgement) modtypes.Judgement {
	for _, phase := range phases {
		if phase.Verdict != modtypes.VerdictPass {
			return phase
		}
	}
	return modtypes.Pass()
}

// Judge passes a search that found a throughput within the acceptable loss.
func (r *RFC2889ForwardingResult) Judge() modtypes.Judgement {
	switch {
	case r.FramesTx == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.FramesRx == 0:
		return notMeasured(ErrNoFramesReturned)
	case r.ThroughputFps <= 0 && r.GeneratorLimited:
		return modtypes.Inconclusive(reasonHostLostAll)
	case r.ThroughputFps <= 0:
		return modtypes.Fail(reasonLossTooHigh)
	case r.GeneratorLimited:
		return masterLimited(r.ThroughputFps)
	default:
		return modtypes.Pass()
	}
}

// Judge judges a broadcast test as the forwarding test it is. No answer at all is
// not the reflector's doing: the session shows that it is there.
func (r *RFC2889BroadcastResult) Judge() modtypes.Judgement {
	if r.FramesTx > 0 && r.FramesRx == 0 {
		return notMeasured(ErrNoBroadcastAnswered)
	}
	return r.RFC2889ForwardingResult.Judge()
}

// judgeUngraded judges a measurement of a test that has no criteria.
func judgeUngraded(sent, received uint64) modtypes.Judgement {
	switch {
	case sent == 0:
		return notMeasured(ErrNoTrialsRun)
	case received == 0:
		return notMeasured(ErrNoFramesReturned)
	default:
		return modtypes.Inconclusive(reasonNoCriteria)
	}
}

// Judge applies the dataplane's verdict to a path that was offered the target.
// One this computer could not load that far is not judged on its rate, but fails
// if it missed another limit even so.
func (r *PathThroughputResult) Judge() modtypes.Judgement {
	switch {
	case r.Path.FramesTx == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.Path.RTTSamples == 0:
		return notMeasured(ErrNoFramesReturned)
	case r.Path.Untimed > 0:
		return notAllTimed(r.Path.Untimed, r.Path.RTTSamples)
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass && r.GeneratorLimited {
		return modtypes.Inconclusive(fmt.Sprintf(
			"this computer sent %.1f Mbps of the %.1f Mbps target; the path met its other limits at that rate, "+
				"but was not tested at its target", r.OfferedRateMbps, r.TargetRateMbps))
	}
	return judged
}

// Judge applies the baseline RTT limits.
func (r *PathRTTResult) Judge() modtypes.Judgement {
	switch {
	case r.FramesTx == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.RTTSamples == 0:
		return notMeasured(ErrNoFramesReturned)
	case r.Untimed > 0:
		return notAllTimed(r.Untimed, r.RTTSamples)
	default:
		return judgeMarks(r.LimitMarks())
	}
}

// Judge applies the dataplane's verdict to a test that timed frames.
func (r *TSNLatencyResult) Judge() modtypes.Judgement {
	if r.Samples == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	if r.Untimed > 0 {
		return notAllTimed(r.Untimed, r.Samples)
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass && r.GeneratorLimited {
		return modtypes.Inconclusive(fmt.Sprintf(
			"this computer sent %.1f%% of line rate of the %.0f%% target; the path met its limits at that load, "+
				"but was not tested at its target", r.OfferedLoadPct, r.TargetLoadPct))
	}
	return judged
}

// Judge is inconclusive: a raw stream has no threshold.
func (r *TrafficGenResult) Judge() modtypes.Judgement {
	return judgeUngraded(r.PacketsSent, r.PacketsRecv)
}

// belowTarget is a service that met its limits at less than the rate it was to
// be tested at. One that missed a limit even so has failed.
func belowTarget(offeredMbps, targetMbps, stallMs float64, first *FirstAttempt) modtypes.Judgement {
	again, advice := "", adviceBusy
	if first != nil {
		again = ", even when the stream was repeated"
	}
	if stallMs > catchUpMs {
		advice = fmt.Sprintf(adviceStopped, stallMs)
	}
	return modtypes.Inconclusive(fmt.Sprintf(
		"this computer sent %.2f Mbps of the %.2f Mbps target%s; the service met its limits at that rate, "+
			"but was not tested at its target", offeredMbps, targetMbps, again) + advice)
}

// masterLimited is a search that this computer stopped: it could send no faster, or
// at any faster rate it could have caused the loss itself. The rate is a lower
// bound on the device, which did nothing wrong.
func masterLimited(framesPerSecond float64) modtypes.Judgement {
	return modtypes.Inconclusive(fmt.Sprintf(
		"the device returned everything up to %.0f frames a second, the most this computer could test it at, "+
			"so its own limit is at least that and was not found"+adviceBusy, framesPerSecond))
}

// Judge is inconclusive: the probe has no limits. One that got nothing back
// measured nothing (#1731).
func (r *ProbeResult) Judge() modtypes.Judgement {
	switch {
	case r.FramesSent == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.FramesReceived == 0:
		return notMeasured(ErrNoFramesReturned)
	default:
		return modtypes.Inconclusive(reasonNoCriteria)
	}
}

// reason says which way a service that failed above its CIR went wrong.
func (c *Y1564RateCheck) reason() string {
	if c.ReceivedRateMbps > c.HighestPassingMbps {
		return fmt.Sprintf("offered %.2f Mbps, the service let %.2f through, above the %.2f Mbps that CIR + EIR allows",
			c.TargetRateMbps, c.ReceivedRateMbps, c.HighestPassingMbps)
	}
	return fmt.Sprintf("offered %.2f Mbps, the service carried %.2f, less than the %.2f Mbps its CIR guarantees",
		c.TargetRateMbps, c.ReceivedRateMbps, c.LowestPassingMbps)
}
