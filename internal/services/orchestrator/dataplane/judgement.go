// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"fmt"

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
	RFC6349MinThroughputPct    = 90.0
	RFC6349MinTCPEfficiencyPct = 95.0
	RFC2889LearningMaxLossPct  = 1.0
	RecoveryLimitSec           = 60
	ResetLimitSec              = 300
)

// Reasons a judgement is not a pass.
const (
	reasonCriteriaNotMet = "the service did not meet its acceptance criteria"
	reasonNoCriteria     = "measured, with no acceptance criteria to judge it against"
	reasonNoRecovery     = "the device did not recover within 60 seconds of the overload"
	reasonNoReset        = "no reset was observed, so there was nothing to time"
	reasonNoResetEnd     = "the device stopped forwarding and did not resume"
	reasonNoBurst        = "no burst came back without loss"
	reasonLossTooHigh    = "no trial met the acceptable loss"
	reasonOneAddress     = "every frame carried the same MAC addresses, so the address table was not exercised"
	reasonUnicast        = "the frames were sent to a unicast address, so broadcast forwarding was not exercised"
)

func judgeCriteria(met bool) modtypes.Judgement {
	if met {
		return modtypes.Pass()
	}
	return modtypes.Fail(reasonCriteriaNotMet)
}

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
	Config      *Y1564ConfigResult `json:"config"`
	Performance *Y1564PerfResult   `json:"performance"`
}

// MEFFullResult is a MEF configuration test and the performance test that
// followed it. The performance test does not run when the configuration fails.
type MEFFullResult struct {
	Config      *MEFConfigResult `json:"config"`
	Performance *MEFPerfResult   `json:"performance"`
}

// Judge passes a search that found a rate within the acceptable loss. One the
// test master could not drive that far found its own limit, not the device's.
func (r *ThroughputResultCLI) Judge() modtypes.Judgement {
	switch {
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

// Judge is inconclusive: RFC 2544 frame loss is a curve, with no threshold.
func (FrameLossResults) Judge() modtypes.Judgement { return modtypes.Inconclusive(reasonNoCriteria) }

// Judge passes a search that found a burst returned without loss.
func (r *BackToBackResultCLI) Judge() modtypes.Judgement {
	if r.MaxBurstFrames == 0 {
		return modtypes.Fail(reasonNoBurst)
	}
	return modtypes.Pass()
}

// Judge passes a device that returned to lossless forwarding. The dataplane
// reports a negative time for one that never did.
func (r *RecoveryResultCLI) Judge() modtypes.Judgement {
	switch {
	case r.Trials == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.RecoveryTimeMs < 0:
		return modtypes.Fail(reasonNoRecovery)
	default:
		return modtypes.Pass()
	}
}

// Judge passes a device that was seen to stop and resume forwarding. Frames
// lost with no completed trial are a device that stopped and did not resume.
func (r *ResetResultCLI) Judge() modtypes.Judgement {
	switch {
	case r.Trials > 0 && r.ResetTimeMs >= 0:
		return modtypes.Pass()
	case r.FramesLost > 0:
		return modtypes.Fail(reasonNoResetEnd)
	default:
		return modtypes.Inconclusive(reasonNoReset)
	}
}

// Judge applies the dataplane's verdict to a service whose every step was sent.
func (r *Y1564ConfigResult) Judge() modtypes.Judgement {
	if r.NothingTransmitted() {
		return modtypes.NotMeasured(ErrY1564NothingTransmitted.Error())
	}
	for _, step := range r.Steps {
		if step.FramesUntimed > 0 {
			return notAllTimed(step.FramesUntimed, step.FramesTimed)
		}
	}
	for _, step := range r.Steps {
		if r.ServicePass && step.GeneratorLimited {
			return belowTarget(step.OfferedRateMbps, step.TargetRateMbps)
		}
	}
	return judgeCriteria(r.ServicePass)
}

// Judge applies the dataplane's verdict to a service that was sent.
func (r *Y1564PerfResult) Judge() modtypes.Judgement {
	if r.NothingTransmitted() {
		return modtypes.NotMeasured(ErrY1564NothingTransmitted.Error())
	}
	if r.FramesUntimed > 0 {
		return notAllTimed(r.FramesUntimed, r.FramesTimed)
	}
	if r.ServicePass && r.GeneratorLimited {
		return belowTarget(r.OfferedRateMbps, r.TargetRateMbps)
	}
	return judgeCriteria(r.ServicePass)
}

// Judge passes a service whose two halves both passed.
func (r *Y1564FullResult) Judge() modtypes.Judgement {
	return firstNotPassed(r.Config.Judge(), r.Performance.Judge())
}

// Judge applies the dataplane's verdict to a service whose every step was sent.
func (r *MEFConfigResult) Judge() modtypes.Judgement {
	if r.NumSteps == 0 {
		return notMeasured(ErrNoTrialsRun)
	}
	for _, step := range r.Steps[:min(int(r.NumSteps), len(r.Steps))] {
		if step.FramesTx == 0 {
			return notMeasured(ErrNoTrialsRun)
		}
		if step.FramesUntimed > 0 {
			return notAllTimed(step.FramesUntimed, step.FramesTimed)
		}
	}
	for _, step := range r.Steps[:min(int(r.NumSteps), len(r.Steps))] {
		if r.OverallPassed && step.GeneratorLimited {
			return belowTarget(step.OfferedRateMbps, step.TargetRateMbps)
		}
	}
	return judgeCriteria(r.OverallPassed)
}

// Judge applies the dataplane's verdict to a service that was sent.
func (r *MEFPerfResult) Judge() modtypes.Judgement {
	if r.FramesTx == 0 {
		return notMeasured(ErrNoTrialsRun)
	}
	if r.FramesUntimed > 0 {
		return notAllTimed(r.FramesUntimed, r.FramesTimed)
	}
	if r.OverallPassed && r.GeneratorLimited {
		return belowTarget(r.OfferedRateMbps, r.TargetRateMbps)
	}
	return judgeCriteria(r.OverallPassed)
}

// Judge passes a service whose two halves both passed.
func (r *MEFFullResult) Judge() modtypes.Judgement {
	return firstNotPassed(r.Config.Judge(), r.Performance.Judge())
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

// Judge passes a search that found a forwarding rate within the acceptable
// loss.
func (r *RFC2889ForwardingResult) Judge() modtypes.Judgement {
	switch {
	case r.FramesTx == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.FramesRx == 0:
		return notMeasured(ErrNoFramesReturned)
	case r.MaxRateFps <= 0:
		return modtypes.Fail(reasonLossTooHigh)
	case r.GeneratorLimited:
		return masterLimited(r.MaxRateFps)
	default:
		return modtypes.Pass()
	}
}

// Judge never passes: the trials do not vary the addresses they send.
func (r *RFC2889CachingResult) Judge() modtypes.Judgement {
	if r.AddressesCached == 0 {
		return modtypes.Fail(reasonLossTooHigh)
	}
	return modtypes.Inconclusive(reasonOneAddress)
}

// Judge never passes: the trials do not vary the addresses they send.
func (r *RFC2889LearningResult) Judge() modtypes.Judgement {
	if r.LearningRateFps <= 0 {
		return modtypes.Fail(reasonLossTooHigh)
	}
	return modtypes.Inconclusive(reasonOneAddress)
}

// Judge never passes: the trials send unicast frames.
func (r *RFC2889BroadcastResult) Judge() modtypes.Judgement {
	if r.BroadcastRateFps <= 0 {
		return modtypes.Fail(reasonLossTooHigh)
	}
	return modtypes.Inconclusive(reasonUnicast)
}

// Judge is inconclusive: congestion behaviour is described, not graded.
func (r *RFC2889CongestionResult) Judge() modtypes.Judgement {
	return judgeUngraded(r.FramesTx, r.FramesRx)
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

// Judge applies the dataplane's verdict. TCP efficiency is the share of frames
// that came back, so zero is a silent peer.
func (r *RFC6349Result) Judge() modtypes.Judgement {
	switch {
	case r.BytesTransferred == 0:
		return notMeasured(ErrNoTrialsRun)
	case r.TCPEfficiency <= 0:
		return notMeasured(ErrNoFramesReturned)
	default:
		return judgeCriteria(r.Passed)
	}
}

// Judge is inconclusive: the path analysis describes the path.
func (r *TCPPathInfo) Judge() modtypes.Judgement {
	if r.RTTSamples == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	return modtypes.Inconclusive(reasonNoCriteria)
}

// Judge is inconclusive: the Y.1731 tests take no threshold.
func (r *Y1731DelayResult) Judge() modtypes.Judgement {
	return judgeUngraded(uint64(r.FramesSent), uint64(r.FramesReceived))
}

// Judge is inconclusive: the Y.1731 tests take no threshold.
func (r *Y1731LossResult) Judge() modtypes.Judgement {
	return judgeUngraded(r.FramesTx, r.FramesRx)
}

// Judge is inconclusive: the Y.1731 tests take no threshold.
func (r *Y1731LoopbackResult) Judge() modtypes.Judgement {
	return judgeUngraded(r.LBMSent, r.LBRReceived)
}

// Judge applies the dataplane's verdict to a test that timed frames.
func (r *TSNTimingResult) Judge() modtypes.Judgement {
	if r.Samples == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	return judgeCriteria(r.GateTimingPassed)
}

// Judge applies the dataplane's verdict to a test whose every class was sent.
func (r *TSNIsolationResult) Judge() modtypes.Judgement {
	classes := r.ClassResults[:min(int(r.NumClasses), len(r.ClassResults))]
	if len(classes) == 0 {
		return notMeasured(ErrNoTrialsRun)
	}
	var received uint64
	for _, class := range classes {
		if class.FramesTx == 0 {
			return notMeasured(ErrNoTrialsRun)
		}
		received += class.FramesRx
	}
	if received == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	return judgeCriteria(r.OverallPassed)
}

// Judge applies the dataplane's verdict to a test that timed frames.
func (r *TSNLatencyResult) Judge() modtypes.Judgement {
	if r.Samples == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	if r.Untimed > 0 {
		return notAllTimed(r.Untimed, r.Samples)
	}
	return judgeCriteria(r.OverallPassed)
}

// Judge applies the suite's own verdict, which covers every phase.
func (r *TSNFullResult) Judge() modtypes.Judgement {
	if r.TimingResult.Samples == 0 {
		return notMeasured(ErrNoFramesReturned)
	}
	return judgeCriteria(r.OverallPassed)
}

// Judge is inconclusive: a raw stream has no threshold.
func (r *TrafficGenResult) Judge() modtypes.Judgement {
	return judgeUngraded(r.PacketsSent, r.PacketsRecv)
}

// belowTarget is a service that met its limits at less than the rate it was to
// be tested at. One that missed a limit even so has failed.
func belowTarget(offeredMbps, targetMbps float64) modtypes.Judgement {
	return modtypes.Inconclusive(fmt.Sprintf(
		"this computer sent %.2f Mbps of the %.2f Mbps target; the service met its limits at that rate, "+
			"but was not tested at its target", offeredMbps, targetMbps))
}

// masterLimited is a search that ended because the test master could send no
// faster. What it sent is a lower bound on the device, which did nothing wrong.
func masterLimited(framesPerSecond float64) modtypes.Judgement {
	return modtypes.Inconclusive(fmt.Sprintf(
		"this computer sent at most %.0f frames a second; the device returned all of them, "+
			"so its own limit is at least that and was not found", framesPerSecond))
}
