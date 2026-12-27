// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// RatePair is a two-way test as it is kept and shown.
type RatePair struct {
	FrameSize int `json:"frameSize"`
	// Seconds is how long each trial was measured.
	Seconds int    `json:"seconds"`
	Up      Course `json:"up"`
	Down    Course `json:"down"`
	// SharedCapacity is that one direction carried more once the other was lowered: the rates
	// found are one of several pairs that the path carries.
	SharedCapacity bool `json:"sharedCapacity"`
	Trials         int  `json:"trials"`
	// NotFound is why no rates were found that hold together. A test that failed at the rates
	// entered has failed all the same.
	NotFound *i18n.Why `json:"notFound,omitempty"`
}

// Course is one direction of a test.
type Course struct {
	// MaxLossPct is how much may be lost, in percent of the frames.
	MaxLossPct float64 `json:"maxLossPct"`
	// Asked is the trial at the rates entered, and Held the one in which both directions kept to
	// their limits together. Held is nil when there is none.
	Asked Rate  `json:"asked"`
	Held  *Rate `json:"held,omitempty"`
	// Loss is how the loss at the rate entered stands to MaxLossPct.
	Loss modtypes.Mark `json:"loss"`
	// Nothing is that no rate kept the loss within its limit.
	Nothing bool `json:"nothing,omitempty"`
}

// Rate is what one direction did in one trial. All rates are of whole frames, in Mbps.
type Rate struct {
	Mbps          float64 `json:"mbps"`
	SentMbps      float64 `json:"sentMbps"`
	DeliveredMbps float64 `json:"deliveredMbps"`
	Sent          uint64  `json:"sent"`
	// NotSent is due and not sent: that computer could not.
	NotSent  uint64  `json:"notSent"`
	Received uint64  `json:"received"`
	Lost     uint64  `json:"lost"`
	LossPct  float64 `json:"lossPct"`
	// ReceiverDropped is of the whole trial, and null when that computer cannot tell.
	ReceiverDropped *uint64 `json:"receiverDropped" jsonschema:"nullable"`
	Duplicates      uint64  `json:"duplicates"`
	Foreign         uint64  `json:"foreign"`
}

// Result is o as test's result.
func (o *Outcome) Result(test Test) *RatePair {
	course := func(way Direction) Course {
		c := Course{
			MaxLossPct: test.Asked[way].LossPct, Nothing: o.Nothing[way],
			Asked: *o.Asked.Ways[way].rate(test.FrameSize), Loss: o.Asked.Ways[way].mark(o.AtAsked[way]),
		}
		if o.Held != nil {
			c.Held = o.Held.Ways[way].rate(test.FrameSize)
		}
		return c
	}
	r := &RatePair{
		FrameSize: test.FrameSize, Seconds: test.Seconds, Up: course(Up), Down: course(Down),
		SharedCapacity: o.Shared, Trials: o.Trials,
	}
	if o.Doubt != "" {
		r.NotFound = new(o.why(test.FrameSize))
	}
	return r
}

func (w *Way) rate(frameSize int) *Rate {
	return &Rate{
		Mbps: w.Mbps, SentMbps: w.SentMbps(frameSize), DeliveredMbps: w.DeliveredMbps(frameSize),
		Sent: w.Sent, NotSent: w.NotSent, Received: w.Received, Lost: w.Lost(), LossPct: w.LossPct(),
		ReceiverDropped: w.Dropped, Duplicates: w.Duplicates, Foreign: w.Foreign,
	}
}

// LimitMarks are the marks of the two losses.
func (r *RatePair) LimitMarks() []*modtypes.Mark { return []*modtypes.Mark{&r.Up.Loss, &r.Down.Loss} }

func (w *Way) mark(verdict modtypes.Verdict) modtypes.Mark {
	switch {
	case verdict == modtypes.VerdictPass:
		return modtypes.Mark{State: modtypes.Met}
	case verdict == modtypes.VerdictFail:
		return modtypes.Mark{State: modtypes.NotMet}
	case w.Dropped == nil, !w.Overlapped:
		return modtypes.Unjudged(modtypes.Unmeasured)
	case w.fellShort():
		return modtypes.Unjudged(modtypes.SentTooLittle)
	}
	return modtypes.Unjudged(modtypes.ComputerBehind)
}

// at is the rate that a loss was measured at: the one sent, when the sender fell short.
func (r *Rate) at() float64 {
	const percent = 100
	if percent*r.SentMbps < minSentPct*r.Mbps {
		return r.SentMbps
	}
	return r.Mbps
}

// Judge answers whether the path carries the rates entered. It passes only when one trial held
// both directions to their limits there. A direction that clearly lost too much there fails it,
// whatever kept the search after it from finding a lower rate. The rest has no verdict.
func (r *RatePair) Judge() modtypes.Judgement {
	courses := [2]*Course{Up: &r.Up, Down: &r.Down}
	for d, c := range courses {
		if c.Loss.State == modtypes.NotMet && c.Nothing {
			return modtypes.Fail(Direction(d).way().TwoWay(i18n.TwoWayNothing))
		}
	}
	for d, c := range courses {
		if c.Loss.State == modtypes.NotMet {
			return modtypes.Fail(Direction(d).way().Lost(c.Asked.LossPct, c.MaxLossPct, c.Asked.at()))
		}
	}
	switch {
	case r.NotFound != nil:
		return modtypes.Inconclusive(*r.NotFound)
	case r.Up.Loss.State != modtypes.Met || r.Down.Loss.State != modtypes.Met:
		return modtypes.NotMeasured(i18n.NoVerdict.Why())
	}
	return modtypes.Pass()
}

func (d Direction) way() i18n.Way {
	if d == Up {
		return i18n.Up
	}
	return i18n.Down
}

// why is the Doubt as the operator is told it.
func (o *Outcome) why(frameSize int) i18n.Why {
	about := Up
	if !o.About[Up] {
		about = Down
	}
	way := about.way()
	switch o.Doubt {
	case SentTooLittle:
		sender := &o.Doubted.Ways[about]
		return way.SentLess(sender.SentMbps(frameSize), sender.Mbps)
	case SentUnevenly:
		return way.TwoWay(i18n.TwoWayBursts)
	case ReceiverDropped:
		return way.TwoWay(i18n.TwoWayReceiverDropped)
	case DropsUnknown:
		return way.TwoWay(i18n.TwoWayDropsUnknown)
	case NotTogether:
		return way.TwoWay(i18n.TwoWayAlone)
	case Unsteady:
		return i18n.TwoWayUnsteady.Why()
	case NotEnoughTime:
		return i18n.TwoWayNoTime.Why()
	}
	return i18n.NoVerdict.Why()
}
