// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"cmp"
	"context"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	// Repeats is how often a trial is repeated that shows nothing about the network.
	Repeats = 3
	// MaxTrials is far more than a search needs.
	MaxTrials = 60

	// resolution is how close the search comes to the rate, as a share of the one entered.
	resolution = 0.001
	// minFrames is the fewest frames of a trial that say anything about its loss.
	minFrames = 10
	// sharedShare is how much more has to arrive in one direction, as a share of its rate, once
	// the other was lowered, before the two count as sharing something.
	sharedShare = 0.01
	// rounds is how often both directions may be searched before the path counts as unsteady.
	rounds = 3
	// guesses is how often the rate that arrived is tried before the search halves its range.
	guesses = 2
)

// Asked is one direction as the operator wants it.
type Asked struct {
	Mbps float64
	// LossPct is how much may be lost, in percent of the frames.
	LossPct float64
}

// Test is a two-way test.
type Test struct {
	Asked     [2]Asked
	FrameSize int
	// Seconds is how long each trial is measured.
	Seconds int
	// Trials is how many there is time for, or 0 for MaxTrials.
	Trials int
}

// trialSetup is what a trial takes beside its own time: its messages to and fro.
const trialSetup = time.Second

// Within sets how many trials t has time for in a session of at most longest, and returns how
// long a session it needs. That is 0 when there is no time for a trial and its repeats.
func (t *Test) Within(longest time.Duration) time.Duration {
	one := refsession.TwoWay{Seconds: t.Seconds}.TrialTakes() + trialSetup
	t.Trials = int(min(MaxTrials, longest/one))
	if t.Trials < 1+Repeats {
		return 0
	}
	return time.Duration(t.Trials) * one
}

// step is the least that a direction's rate is changed by.
func (t *Test) step(way Direction) float64 {
	const bitsPerByte, perMega = 8, 1e6
	fewest := float64(minFrames*t.FrameSize) * bitsPerByte / float64(t.Seconds) / perMega
	return max(t.Asked[way].Mbps*resolution, fewest)
}

// Outcome is what a test found.
type Outcome struct {
	// Asked is the trial at the rates entered.
	Asked *Trial
	// AtAsked is what that trial showed of each direction, whatever the search after it did:
	// inconclusive when nobody can say whether the network carried it.
	AtAsked [2]modtypes.Verdict
	// Held is the trial in which both directions kept to their limits together, or nil.
	Held *Trial
	// Shared is that one direction carried more once the other was lowered. The two rates are
	// then one of several pairs that the path carries.
	Shared bool
	// Nothing is the directions that carry nothing at any rate. There is no Held then.
	Nothing [2]bool
	// Doubt is why no rates were found that hold together, and About the directions that it is about.
	Doubt Doubt
	About [2]bool
	// Doubted is the trial that the Doubt is about.
	Doubted *Trial
	// Trials is how many were run, repeated ones too.
	Trials int
}

// Passed is whether both directions kept to their limits at the rates entered.
func (o *Outcome) Passed() bool { return o.Doubt == "" && o.Held != nil && o.Held == o.Asked }

// Runner runs one trial at both ends.
type Runner func(ctx context.Context, trial refsession.Trial) (*Trial, error)

// Run tries both rates at once. A direction that loses too much is lowered while the other keeps
// its load, the upward one first. The result counts only from a trial in which both held.
//
// Which one is lowered first makes no difference where each has a capacity of its own: what
// arrives in one then does not depend on the other's rate. Where they share one, Shared says so.
func Run(ctx context.Context, test Test, run Runner) (*Outcome, error) {
	s := &search{test: test, run: run, rate: [2]float64{test.Asked[Up].Mbps, test.Asked[Down].Mbps}}
	if err := s.try(ctx); err != nil {
		return nil, err
	}
	s.out.Asked, s.out.AtAsked = s.last.trial, s.last.verdict
	for range rounds {
		for _, way := range [2]Direction{Up, Down} {
			if s.over() {
				return &s.out, nil
			}
			if s.last.held[way] {
				continue
			}
			if err := s.lower(ctx, way); err != nil {
				return nil, err
			}
		}
	}
	if !s.over() {
		s.out.Doubt, s.out.About, s.out.Doubted = Unsteady, [2]bool{true, true}, s.last.trial
	}
	return &s.out, nil
}

type search struct {
	test Test
	run  Runner
	out  Outcome

	number uint32
	rate   [2]float64
	last   judged
}

// judged is a trial, which directions kept to their limits in it, and the verdict on each.
type judged struct {
	trial   *Trial
	held    [2]bool
	verdict [2]modtypes.Verdict
}

// over is whether there is nothing more to try.
func (s *search) over() bool {
	switch {
	case s.out.Doubt != "":
		s.out.Doubted = s.last.trial
	case s.last.held[Up] && s.last.held[Down]:
		s.out.Held = s.last.trial
	}
	return s.out.Doubt != "" || s.out.Held != nil || s.out.Nothing[Up] || s.out.Nothing[Down]
}

// try runs a trial at the rates of now, and again while it shows nothing about the network. The
// outcome has a Doubt after the last of them.
func (s *search) try(ctx context.Context) error {
	for range 1 + Repeats {
		if s.out.Trials == cmp.Or(s.test.Trials, MaxTrials) {
			s.out.Doubt, s.out.About = NotEnoughTime, [2]bool{true, true}
			return nil
		}
		s.number++
		trial, err := s.run(ctx, refsession.Trial{Number: s.number, UpMbps: s.rate[Up], DownMbps: s.rate[Down]})
		if err != nil {
			return err
		}
		s.out.Trials++
		s.judge(trial)
		if s.out.Doubt == "" {
			return nil
		}
	}
	return nil
}

// judge takes trial as the latest. The outcome's Doubt is this trial's, or none.
func (s *search) judge(trial *Trial) {
	s.last = judged{trial: trial}
	s.out.Doubt, s.out.About = "", [2]bool{}
	for way := range trial.Ways {
		held, doubt := trial.Ways[way].holds(s.test.Asked[way].LossPct)
		s.last.held[way] = held
		switch {
		case held:
			s.last.verdict[way] = modtypes.VerdictPass
		case doubt == "":
			s.last.verdict[way] = modtypes.VerdictFail
		default:
			s.last.verdict[way] = modtypes.VerdictInconclusive
		}
		if doubt == "" || s.out.Doubt != "" && s.out.Doubt != doubt {
			continue
		}
		s.out.Doubt, s.out.About[way] = doubt, true
	}
}

// lower finds the highest rate that way carries while the other direction keeps its own. The
// latest trial is then the one at that rate.
func (s *search) lower(ctx context.Context, way Direction) error {
	before, best := s.last, judged{}
	r := span{high: s.rate[way], step: s.test.step(way)}
	for r.open() {
		s.rate[way] = r.next(s.last.trial.Ways[way].DeliveredMbps(s.test.FrameSize))
		if err := s.try(ctx); err != nil {
			return err
		}
		if s.out.Doubt != "" {
			return nil
		}
		if r.tell(s.rate[way], s.last.held[way]); s.last.held[way] {
			best = s.last
		}
	}
	if best.trial == nil {
		s.out.Nothing[way] = true
		return nil
	}
	s.last, s.rate[way] = best, r.low
	other := way.other()
	gained := best.trial.Ways[other].DeliveredMbps(s.test.FrameSize) -
		before.trial.Ways[other].DeliveredMbps(s.test.FrameSize)
	if gained > sharedShare*s.rate[other] {
		s.out.Shared = true
	}
	return nil
}

// span is where the rate sought lies: low held, and high did not.
type span struct {
	low, high, step float64
	// guessed is how often the rate that arrived was tried, and close whether it held just now.
	guessed int
	close   bool
}

func (r *span) open() bool {
	const rounding = 1e-6
	return r.high-r.low > r.step*(1+rounding)
}

// next is the rate to try after a trial in which delivered arrived. That is about what the path
// carries, so most searches end after two trials: there, and one step higher.
func (r *span) next(delivered float64) float64 {
	if r.close {
		r.close = false
		return r.low + r.step
	}
	if guess := min(delivered*(1-resolution), r.high-r.step); r.low == 0 && r.guessed < guesses && guess >= r.step {
		r.guessed++
		r.close = true
		return guess
	}
	const half = 2
	return (r.low + r.high) / half
}

// tell takes in whether rate held.
func (r *span) tell(rate float64, held bool) {
	if held {
		r.low = rate
		return
	}
	r.high, r.close = rate, false
}
