// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"slices"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Every measurement judges itself here (#1463, #2494). A judgement is a pass
// only when the measurement holds traffic and met criteria that were actually
// applied to it; a test with nothing to judge against is inconclusive.

// ErrCancelled reports a test that was stopped before it finished. What it had
// measured by then is not a result.
var ErrCancelled = errors.New("the test was cancelled")

// ErrPortGone reports a test whose port disappeared from this computer.
var ErrPortGone = errors.New("the port disappeared during the test")

// ErrPortOff reports a test whose port was turned off on this computer.
var ErrPortOff = errors.New("the port was turned off during the test")

// ErrLinkLost reports a test whose port was without a link at some time. Frames are lost
// then, and nothing shows whether the cable, the port or the device was the cause.
var ErrLinkLost = errors.New("the port lost its link during the test")

// PortFailed reports whether err says that the test's port or its link failed.
func PortFailed(err error) bool {
	return errors.Is(err, ErrPortGone) || errors.Is(err, ErrPortOff) || errors.Is(err, ErrLinkLost)
}

// ErrProgramRemoved reports a test whose XDP program was taken off the port from outside.
// The replies since then went to the operating system, so they are missing from the count.
var ErrProgramRemoved = errors.New("the XDP program was taken off the port during the test")

// Limits the dataplane applies itself, which no test configuration changes.
// TestDataplaneLimitsMatchTheHeader holds them to rfc2544.h.
const (
	PathCheckMinThroughputPct = 90.0
	PathCheckMinDeliveryPct   = 95.0
	// catchUpMs is the longest stop that the pacer makes up in full: CATCH_UP_MAX_NS in pacing.c.
	catchUpMs = 10.0
)

// judgeMarks judges a test by its limits. One that was missed fails it, unless this
// computer could have caused every miss itself. Limits that were kept at less than the
// rate to test at are for the caller to tell from a pass.
func judgeMarks(marks []*modtypes.Mark) modtypes.Judgement {
	behind := func(m *modtypes.Mark) bool { return m.Reason == modtypes.ComputerBehind }
	unkept := func(m *modtypes.Mark) bool { return m.State != modtypes.Met && m.Reason != modtypes.SentTooLittle }
	switch {
	case slices.ContainsFunc(marks, missed):
		return modtypes.Fail(i18n.ServiceMissed.Why())
	case slices.ContainsFunc(marks, behind):
		return modtypes.Inconclusive(i18n.HostBehind.Why())
	case len(marks) == 0 || slices.ContainsFunc(marks, unkept):
		return modtypes.Inconclusive(i18n.LimitNotJudged.Why())
	default:
		return modtypes.Pass()
	}
}

func missed(m *modtypes.Mark) bool { return m.State == modtypes.NotMet }

// notAllTimed judges a test whose delay limits cover only some of the frames
// that came back. It is an error, not a miss: the frames left out may be the
// slow ones, or not.
func notAllTimed(untimed, timed uint64) modtypes.Judgement {
	return modtypes.NotMeasured(i18n.Untimed(untimed, untimed+timed))
}

// notMeasured judges a test that has nothing to judge.
func notMeasured(why i18n.PlainReason) modtypes.Judgement {
	return modtypes.NotMeasured(why.Why())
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
		return modtypes.Inconclusive(i18n.HostLostAll.Why())
	case r.OfferedRatePct <= 0:
		return modtypes.Fail(i18n.NoPassingRate.Why())
	case r.MaxRatePPS <= 0:
		return notMeasured(i18n.NoTrials)
	case r.GeneratorLimited:
		return masterLimited(r.MaxRatePPS)
	default:
		return modtypes.Pass()
	}
}

// Judge is inconclusive: RFC 2544 latency has no threshold. It says when this computer
// sent less than the load.
func (r LatencyResults) Judge() modtypes.Judgement {
	short := 0
	for _, row := range r {
		if row.SentShort {
			short++
		}
	}
	if short > 0 {
		return modtypes.Inconclusive(i18n.TimedAtLess(short, len(r)))
	}
	return modtypes.Inconclusive(i18n.NoCriteria.Why())
}

// Judge is inconclusive: RFC 2544 frame loss is a curve, with no threshold. It
// says when this computer spoiled part of the curve.
func (r FrameLossResults) Judge() modtypes.Judgement {
	short, spoiled := 0, 0
	for _, row := range r {
		if row.SentShort {
			short++
		}
		if row.HostLossPct > 0 {
			spoiled++
		}
	}
	switch {
	case spoiled > 0:
		return modtypes.Inconclusive(i18n.LostHere(spoiled, len(r)))
	case short > 0:
		return modtypes.Inconclusive(i18n.SentLess(short, len(r)))
	default:
		return modtypes.Inconclusive(i18n.NoCriteria.Why())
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
		return notMeasured(i18n.StepNotSent)
	}
	if r.nothingReturned() {
		return notMeasured(i18n.NothingReturned)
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
		return notMeasured(i18n.NothingReturned)
	}
	return r.judgeAnswered()
}

// judgeAnswered judges a service whose reflector is known to answer, so that getting
// nothing back is the service's doing.
func (r *Y1564PerfResult) judgeAnswered() modtypes.Judgement {
	if r.NothingTransmitted() {
		return notMeasured(i18n.StepNotSent)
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
		return notMeasured(i18n.NoTrials)
	}
	steps := r.Steps[:min(int(r.NumSteps), len(r.Steps))]
	if slices.ContainsFunc(steps, func(step MEFStepResult) bool { return step.FramesTx == 0 }) {
		return notMeasured(i18n.NoTrials)
	}
	if !slices.ContainsFunc(steps, func(step MEFStepResult) bool { return step.FramesRx > 0 }) {
		return notMeasured(i18n.NothingReturned)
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
		return notMeasured(i18n.NothingReturned)
	}
	return r.judgeAnswered()
}

// judgeAnswered judges a service whose reflector is known to answer.
func (r *MEFPerfResult) judgeAnswered() modtypes.Judgement {
	if r.FramesTx == 0 {
		return notMeasured(i18n.NoTrials)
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
		return notMeasured(i18n.NoTrials)
	case r.FramesRx == 0:
		return notMeasured(i18n.NothingReturned)
	case r.ThroughputFps <= 0 && r.GeneratorLimited:
		return modtypes.Inconclusive(i18n.HostLostAll.Why())
	case r.ThroughputFps <= 0:
		return modtypes.Fail(i18n.LossTooHigh.Why())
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
		return notMeasured(i18n.BroadcastUnheard)
	}
	return r.RFC2889ForwardingResult.Judge()
}

// judgeUngraded judges a measurement of a test that has no criteria.
func judgeUngraded(sent, received uint64) modtypes.Judgement {
	switch {
	case sent == 0:
		return notMeasured(i18n.NoTrials)
	case received == 0:
		return notMeasured(i18n.NothingReturned)
	default:
		return modtypes.Inconclusive(i18n.NoCriteria.Why())
	}
}

// Judge applies the dataplane's verdict to a path that was offered the target.
// One this computer could not load that far is not judged on its rate, but fails
// if it missed another limit even so.
func (r *PathThroughputResult) Judge() modtypes.Judgement {
	switch {
	case r.Path.FramesTx == 0:
		return notMeasured(i18n.NoTrials)
	case r.Path.RTTSamples == 0:
		return notMeasured(i18n.NothingReturned)
	case r.Path.Untimed > 0:
		return notAllTimed(r.Path.Untimed, r.Path.RTTSamples)
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass && r.GeneratorLimited {
		return modtypes.Inconclusive(i18n.PathSentBelow(r.OfferedRateMbps, r.TargetRateMbps))
	}
	return judged
}

// Judge applies the baseline RTT limits.
func (r *PathRTTResult) Judge() modtypes.Judgement {
	switch {
	case r.FramesTx == 0:
		return notMeasured(i18n.NoTrials)
	case r.RTTSamples == 0:
		return notMeasured(i18n.NothingReturned)
	case r.Untimed > 0:
		return notAllTimed(r.Untimed, r.RTTSamples)
	default:
		return judgeMarks(r.LimitMarks())
	}
}

// Judge applies the dataplane's verdict to a test that timed frames.
func (r *TSNLatencyResult) Judge() modtypes.Judgement {
	if r.Samples == 0 {
		return notMeasured(i18n.NothingReturned)
	}
	if r.Untimed > 0 {
		return notAllTimed(r.Untimed, r.Samples)
	}
	judged := judgeMarks(r.LimitMarks())
	if judged.Verdict == modtypes.VerdictPass && r.GeneratorLimited {
		return modtypes.Inconclusive(i18n.LoadSentBelow(r.OfferedLoadPct, r.TargetLoadPct))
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
	if stallMs <= catchUpMs {
		stallMs = 0
	}
	return modtypes.Inconclusive(i18n.ServiceSentBelow(offeredMbps, targetMbps, first != nil, stallMs))
}

// masterLimited is a search that this computer stopped: it could send no faster, or
// at any faster rate it could have caused the loss itself. The rate is a lower
// bound on the device, which did nothing wrong.
func masterLimited(framesPerSecond float64) modtypes.Judgement {
	return modtypes.Inconclusive(i18n.AtLeast(framesPerSecond))
}

// Judge is inconclusive: the probe has no limits. One that got nothing back
// measured nothing (#1731).
func (r *ProbeResult) Judge() modtypes.Judgement {
	switch {
	case r.FramesSent == 0:
		return notMeasured(i18n.NoTrials)
	case r.FramesReceived == 0:
		return notMeasured(i18n.NothingReturned)
	default:
		return modtypes.Inconclusive(i18n.NoCriteria.Why())
	}
}

// reason says which way a service that failed above its CIR went wrong.
func (c *Y1564RateCheck) reason() i18n.Why {
	if c.ReceivedRateMbps > c.HighestPassingMbps {
		return i18n.LetThrough(c.TargetRateMbps, c.ReceivedRateMbps, c.HighestPassingMbps)
	}
	return i18n.HeldBack(c.TargetRateMbps, c.ReceivedRateMbps, c.LowestPassingMbps)
}
