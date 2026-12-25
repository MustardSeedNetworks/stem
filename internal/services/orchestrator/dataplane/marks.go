// SPDX-License-Identifier: BUSL-1.1

package dataplane

import "github.com/MustardSeedNetworks/stem/internal/services/modtypes"

// ServiceMarks are the marks of a service at one load.
type ServiceMarks struct {
	Loss           modtypes.Mark `json:"loss"`
	Delay          modtypes.Mark `json:"delay"`
	DelayVariation modtypes.Mark `json:"delayVariation"`
}

// PathRTTMarks are the marks of a path's baseline RTT.
type PathRTTMarks struct {
	MinRTT modtypes.Mark `json:"minRTT"`
	MaxRTT modtypes.Mark `json:"maxRTT"`
}

// PathMarks are the marks of a path at the target rate.
type PathMarks struct {
	Rate     modtypes.Mark `json:"rate"`
	Delivery modtypes.Mark `json:"delivery"`
	// Window is absent without a window that limits the rate.
	Window modtypes.Mark `json:"window,omitzero"`
}

// TSNMarks are the marks of a TSN latency test.
type TSNMarks struct {
	MaxLatency    modtypes.Mark `json:"maxLatency"`
	MeanDeviation modtypes.Mark `json:"meanDeviation"`
	Loss          modtypes.Mark `json:"loss"`
}

// FirstAttempt is a stream that met its limits, but that this computer sent under 99 %
// of its rate. The result's own figures are those of the repeat.
type FirstAttempt struct {
	OfferedRateMbps  float64 `json:"offeredRateMbps"`
	ReceivedRateMbps float64 `json:"receivedRateMbps"`
	FramesTx         uint64  `json:"framesTx"`
	FramesRx         uint64  `json:"framesRx"`
	FLRPct           float64 `json:"flrPct"`
}

// load is what the marks of one trial have in common.
type load struct {
	sent      uint64
	short     bool // this computer sent less than the rate to test at
	explained bool // it could have caused what was missed itself
}

func (l load) mark(passed bool) modtypes.Mark {
	switch {
	case l.sent == 0:
		return modtypes.Unjudged(modtypes.Unmeasured)
	case passed && l.short:
		return modtypes.Unjudged(modtypes.SentTooLittle)
	case passed:
		return modtypes.Mark{State: modtypes.Met}
	case l.explained:
		return modtypes.Unjudged(modtypes.ComputerBehind)
	default:
		return modtypes.Mark{State: modtypes.NotMet}
	}
}

// timed marks a limit on delay, which needs the time of every frame that came back.
func (l load) timed(passed bool, timed, untimed uint64) modtypes.Mark {
	if timed == 0 || untimed > 0 {
		return modtypes.Unjudged(modtypes.Unmeasured)
	}
	return l.mark(passed)
}

// serviceMarks marks a service at one load.
func serviceMarks(trial load, loss, delay, variation bool, timed, untimed uint64) ServiceMarks {
	return ServiceMarks{
		Loss:           trial.mark(loss),
		Delay:          trial.timed(delay, timed, untimed),
		DelayVariation: trial.timed(variation, timed, untimed),
	}
}

// LimitMarks are the marks of the result's limits.
func (r *Y1564ConfigResult) LimitMarks() []*modtypes.Mark {
	var marks []*modtypes.Mark
	for i := range r.Steps {
		marks = append(marks, r.Steps[i].Limits.all()...)
	}
	for _, check := range []*Y1564RateCheck{r.Excess, r.Policing} {
		if check != nil {
			marks = append(marks, &check.Rate)
		}
	}
	return marks
}

// LimitMarks are the marks of the result's limits.
func (r *Y1564PerfResult) LimitMarks() []*modtypes.Mark { return r.Limits.all() }

// LimitMarks are the marks of the result's limits.
func (r *Y1564FullResult) LimitMarks() []*modtypes.Mark {
	return ofBoth(r.Config, r.Performance)
}

// LimitMarks are the marks of the result's limits.
func (r *MEFConfigResult) LimitMarks() []*modtypes.Mark {
	var marks []*modtypes.Mark
	for i := range min(int(r.NumSteps), len(r.Steps)) {
		marks = append(marks, r.Steps[i].Limits.all()...)
	}
	return marks
}

// LimitMarks are the marks of the result's limits.
func (r *MEFPerfResult) LimitMarks() []*modtypes.Mark { return r.Limits.all() }

// LimitMarks are the marks of the result's limits.
func (r *MEFFullResult) LimitMarks() []*modtypes.Mark {
	return ofBoth(r.Config, r.Performance)
}

// LimitMarks are the marks of the result's limits.
func (r *PathRTTResult) LimitMarks() []*modtypes.Mark {
	return []*modtypes.Mark{&r.Limits.MinRTT, &r.Limits.MaxRTT}
}

// LimitMarks are the marks of the result's limits.
func (r *PathThroughputResult) LimitMarks() []*modtypes.Mark {
	marks := append(r.Path.LimitMarks(), &r.Limits.Rate, &r.Limits.Delivery)
	if r.Limits.Window != (modtypes.Mark{}) {
		marks = append(marks, &r.Limits.Window)
	}
	return marks
}

// LimitMarks are the marks of the result's limits.
func (r *TSNLatencyResult) LimitMarks() []*modtypes.Mark {
	return []*modtypes.Mark{&r.Limits.MaxLatency, &r.Limits.MeanDeviation, &r.Limits.Loss}
}

// ofBoth are the marks of a test's two halves. One that did not run has none.
func ofBoth[C, P any, CM interface {
	*C
	modtypes.Marked
}, PM interface {
	*P
	modtypes.Marked
}](config CM, performance PM) []*modtypes.Mark {
	var marks []*modtypes.Mark
	if config != nil {
		marks = config.LimitMarks()
	}
	if performance != nil {
		marks = append(marks, performance.LimitMarks()...)
	}
	return marks
}

func (m *ServiceMarks) all() []*modtypes.Mark {
	return []*modtypes.Mark{&m.Loss, &m.Delay, &m.DelayVariation}
}
