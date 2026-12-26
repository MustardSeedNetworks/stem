// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Result is a two-way test as it is kept and shown.
type Result struct {
	FrameSize int `json:"frameSize"`
	// Seconds is how long each trial was measured.
	Seconds int    `json:"seconds"`
	Up      Course `json:"up"`
	Down    Course `json:"down"`
	// SharedCapacity is that one direction carried more once the other was lowered: the rates
	// found are one of several pairs that the path carries.
	SharedCapacity bool `json:"sharedCapacity"`
	Trials         int  `json:"trials"`

	doubt Doubt
	about Direction
	// doubted is the direction that the doubt is about, in the trial that it is about.
	doubted *Rate
}

// Course is one direction of a test.
type Course struct {
	// MaxLossPct is how much may be lost, in percent of the frames.
	MaxLossPct float64 `json:"maxLossPct"`
	// Asked is the trial at the rates entered, and Held the one in which both directions kept to
	// their limits together. Held is nil when there is none.
	Asked Rate  `json:"asked"`
	Held  *Rate `json:"held,omitempty"`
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
func (o *Outcome) Result(test Test) *Result {
	course := func(way Direction) Course {
		c := Course{
			MaxLossPct: test.Asked[way].LossPct, Nothing: o.Nothing[way],
			Asked: *o.Asked.Ways[way].rate(test.FrameSize),
		}
		if o.Held != nil {
			c.Held = o.Held.Ways[way].rate(test.FrameSize)
		}
		return c
	}
	r := &Result{
		FrameSize: test.FrameSize, Seconds: test.Seconds, Up: course(Up), Down: course(Down),
		SharedCapacity: o.Shared, Trials: o.Trials, doubt: o.Doubt,
	}
	if o.Doubted != nil {
		if !o.About[Up] {
			r.about = Down
		}
		r.doubted = o.Doubted.Ways[r.about].rate(test.FrameSize)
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

// at is the rate that a loss was measured at: the one sent, when the sender fell short.
func (r *Rate) at() float64 {
	const percent = 100
	if percent*r.SentMbps < minSentPct*r.Mbps {
		return r.SentMbps
	}
	return r.Mbps
}

// Judge passes a test only when one trial held both directions to their limits at the rates
// entered. A network that carried less fails it, and one that nobody could judge does neither.
func (r *Result) Judge() modtypes.Judgement {
	courses := [2]*Course{Up: &r.Up, Down: &r.Down}
	switch {
	case r.doubt != "":
		return modtypes.Inconclusive(r.why())
	case r.Up.Nothing || r.Down.Nothing:
		for d, c := range courses {
			if c.Nothing {
				return modtypes.Fail(Direction(d).way().TwoWay(i18n.TwoWayNothing))
			}
		}
	case r.Up.Held == nil || r.Down.Held == nil:
		return modtypes.NotMeasured(i18n.NoVerdict.Why())
	}
	for d, c := range courses {
		if c.Asked.LossPct > c.MaxLossPct {
			return modtypes.Fail(Direction(d).way().Lost(c.Asked.LossPct, c.MaxLossPct, c.Asked.at()))
		}
	}
	return modtypes.Pass()
}

func (d Direction) way() i18n.Way {
	if d == Up {
		return i18n.Up
	}
	return i18n.Down
}

func (r *Result) why() i18n.Why {
	way := r.about.way()
	switch r.doubt {
	case SentTooLittle:
		return way.SentLess(r.doubted.SentMbps, r.doubted.Mbps)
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
