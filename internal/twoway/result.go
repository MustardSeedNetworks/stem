// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// RatePair is a two-way test as it is kept and shown.
type RatePair struct {
	FrameSize int `json:"frameSize"`
	// Seconds is how long each trial of the search was measured. The one that a result rests on
	// may be longer.
	Seconds int    `json:"seconds"`
	Up      Course `json:"up"`
	Down    Course `json:"down"`
	// SharedCapacity is that one direction carried more once the other was lowered: the rates
	// found are one of several pairs that the path carries.
	SharedCapacity bool `json:"sharedCapacity"`
	Trials         int  `json:"trials"`
	// Repeated is how many trials were run once more because the frames of a direction came later
	// and later.
	Repeated int `json:"repeated"`
	// NoticedPct is by how much the rates found had to be above what the path carries, in percent,
	// for this run to notice it although a queue on the path loses nothing. It is left out when no
	// rates were found.
	NoticedPct float64 `json:"noticedPct,omitempty"`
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
	// Unconfirmed is the highest rate that held together with the other direction's, when the
	// search ended before it could say more: the trial was too short to rest a result on, or no
	// higher rate could be checked after it.
	Unconfirmed *Rate `json:"unconfirmed,omitempty"`
	// Loss is how the loss at the rate entered stands to MaxLossPct.
	Loss modtypes.Mark `json:"loss"`
	// Slowed is that at the rate entered the frames came later and later, and did so again: the
	// path delivers more slowly than they were sent, and a queue on it hid that from the loss.
	Slowed bool `json:"slowed,omitempty"`
	// Nothing is that the path carries no rate.
	Nothing bool `json:"nothing,omitempty"`
}

// Rate is what one direction did in one trial. All rates are of whole frames, in Mbps.
type Rate struct {
	// Seconds is how long the trial was measured.
	Seconds       int     `json:"seconds"`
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
	// DelayGrowthMs is how much longer the last frames took than the first ones, and null when
	// too few arrived.
	DelayGrowthMs *float64 `json:"delayGrowthMs" jsonschema:"nullable"`
	Duplicates    uint64   `json:"duplicates"`
	Foreign       uint64   `json:"foreign"`
}

// Result is o as test's result.
func (o *Outcome) Result(test Test) *RatePair {
	course := func(way Direction) Course {
		c := Course{
			MaxLossPct: test.Asked[way].LossPct, Nothing: o.Nothing[way],
			Asked:  *o.Asked.Ways[way].rate(test.FrameSize),
			Slowed: o.SlowedAtAsked[way] && o.AtAsked[way] == modtypes.VerdictFail,
		}
		c.Loss = o.Asked.Ways[way].mark(o.AtAsked[way], o.SlowedAtAsked[way])
		if o.Held != nil {
			c.Held = o.Held.Ways[way].rate(test.FrameSize)
		}
		if o.Unconfirmed != nil {
			c.Unconfirmed = o.Unconfirmed.Ways[way].rate(test.FrameSize)
		}
		return c
	}
	r := &RatePair{
		FrameSize: test.FrameSize, Seconds: test.Seconds, Up: course(Up), Down: course(Down),
		SharedCapacity: o.Shared, Trials: o.Trials, Repeated: o.Repeated, NoticedPct: o.noticedPct(),
	}
	if o.Doubt != "" {
		r.NotFound = new(o.why(test.FrameSize))
	}
	return r
}

// noticedPct is of the direction that shows less.
func (o *Outcome) noticedPct() float64 {
	if o.Held == nil {
		return 0
	}
	return max(o.Held.Ways[Up].unseenPct(), o.Held.Ways[Down].unseenPct())
}

func (w *Way) rate(frameSize int) *Rate {
	var growth *float64
	if w.Delay != nil {
		growth = &w.Delay.GrowthMs
	}
	return &Rate{
		Seconds: int(w.Seconds), Mbps: w.Mbps,
		SentMbps: w.SentMbps(frameSize), DeliveredMbps: w.DeliveredMbps(frameSize),
		Sent: w.Sent, NotSent: w.NotSent, Received: w.Received, Lost: w.Lost(), LossPct: w.LossPct(),
		ReceiverDropped: w.Dropped, DelayGrowthMs: growth, Duplicates: w.Duplicates, Foreign: w.Foreign,
	}
}

// LimitMarks are the marks of the two losses.
func (r *RatePair) LimitMarks() []*modtypes.Mark { return []*modtypes.Mark{&r.Up.Loss, &r.Down.Loss} }

// mark is how the loss stands to its limit. A direction that slowed kept to it.
func (w *Way) mark(verdict modtypes.Verdict, slowed bool) modtypes.Mark {
	switch {
	case verdict == modtypes.VerdictPass, slowed:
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
// both directions to their limits there. A direction that clearly lost too much there, or that
// delivered more slowly than the frames were sent, fails it,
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
	for d, c := range courses {
		if c.Slowed && c.Loss.State == modtypes.Met && c.Asked.DelayGrowthMs != nil {
			return modtypes.Fail(Direction(d).way().Slowed(c.Asked.at(), *c.Asked.DelayGrowthMs))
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
	case DelayUnknown:
		return way.TwoWay(i18n.TwoWayDelayUnknown)
	case NotTogether:
		return way.TwoWay(i18n.TwoWayAlone)
	case Unsteady:
		return i18n.TwoWayUnsteady.Why()
	case NotEnoughTime:
		return i18n.TwoWayNoTime.Why()
	}
	return i18n.NoVerdict.Why()
}
