// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"context"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	// Repeats is how often a trial is repeated that shows nothing about the network, and how often
	// one is that a direction only slowed in.
	Repeats = 3
	// MaxTrials is far more than a search needs.
	MaxTrials = 60
	// ConfirmSeconds is how long the trial is at least that a result rests on. A shorter one can
	// miss a rate that is a little too high, so the rates that it finds are tried once more.
	ConfirmSeconds = 60

	// resolution is how close the search comes to the rate, as a share of the one entered.
	resolution = 0.001
	// rounding keeps two rates that are one step apart from counting as more.
	rounding = 1e-6
	// minFrames is the fewest frames of a trial that say anything about its loss.
	minFrames = 10
	// sharedShare is how much more has to arrive in one direction, as a share of its rate, once
	// the other was lowered, before the two count as sharing something.
	sharedShare = 0.01
	// rounds is how often both directions may be searched before the path counts as unsteady.
	rounds = 3
	// guesses is how often the rate that the path seems to carry is tried before the search halves its range.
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
	// Seconds is how long each trial of the search is measured.
	Seconds int
	// Longest is how much time there is for all trials, or 0 for no limit.
	Longest time.Duration
}

// LongestTrial is how long the longest trial of t is measured, in seconds.
func (t *Test) LongestTrial() int { return max(t.Seconds, ConfirmSeconds) }

// trialSetup is what a trial takes beside its own time: its messages to and fro.
const trialSetup = time.Second

// takes is how long a trial is under way that is measured for seconds.
func takes(seconds int) time.Duration {
	return refsession.TwoWay{Seconds: seconds}.TrialTakes() + trialSetup
}

// Within gives t the time of a session of at most longest, and returns how long a session it
// needs. That is 0 when there is no time for a trial and all its repeats, the first of which may
// be a shorter one.
func (t *Test) Within(longest time.Duration) time.Duration {
	one := takes(t.LongestTrial())
	if longest < (1+Repeats+Repeats)*one {
		return 0
	}
	t.Longest = min(longest, MaxTrials*one)
	return t.Longest
}

// Outcome is what a test found.
type Outcome struct {
	// Asked is the trial at the rates entered, the latest one when they were confirmed.
	Asked *Trial
	// AtAsked is what that trial showed of each direction, whatever the search after it did:
	// inconclusive when nobody can say whether the network carried it.
	AtAsked [2]modtypes.Verdict
	// SlowedAtAsked is the directions whose loss that trial showed within its limit and whose
	// frames came later and later. It fails them only when AtAsked says so.
	SlowedAtAsked [2]bool
	// Held is the trial of at least ConfirmSeconds in which both directions kept to their limits
	// together, or nil.
	Held *Trial
	// Unconfirmed is the latest trial in which both held, when there is no Held and none has shown
	// that its rates are too high: a shorter one, or one after which higher rates had to be tried.
	Unconfirmed *Trial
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
	// Repeated is how many of them were run again because a direction only came later and later.
	Repeated int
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
	s := &search{
		test: test, run: run, seconds: test.Seconds, rate: [2]float64{test.Asked[Up].Mbps, test.Asked[Down].Mbps},
	}
	if err := s.try(ctx); err != nil {
		return nil, err
	}
	s.noteAsked()
	if err := s.settle(ctx); err != nil {
		return nil, err
	}
	if s.held() && s.last.seconds < ConfirmSeconds {
		if err := s.confirm(ctx); err != nil {
			return nil, err
		}
	}
	switch {
	case s.held():
		s.out.Held = s.last.trial
	case s.out.Doubt != "":
		s.out.Doubted = s.last.trial
	}
	return &s.out, nil
}

type search struct {
	test Test
	run  Runner
	out  Outcome

	number uint32
	// seconds is how long the trials of now are measured, and spent is what all have taken at most.
	seconds int
	spent   time.Duration
	rate    [2]float64
	last    judged
}

// judged is a trial, which directions kept to their limits in it, and the verdict on each.
type judged struct {
	trial *Trial
	// seconds is how long it was to be measured.
	seconds int
	held    [2]bool
	verdict [2]modtypes.Verdict
	// slowed is a direction that lost little enough and came later and later.
	slowed [2]bool
	// repeats is the trial before it, when that one was slowed and this one had to decide.
	repeats *judged
}

// pair is the trial when both directions kept to their limits in it, or nil.
func (j *judged) pair() *Trial {
	if j.held[Up] && j.held[Down] {
		return j.trial
	}
	return nil
}

// held is whether both directions kept to their limits in the latest trial.
func (s *search) held() bool { return s.out.Doubt == "" && s.last.held[Up] && s.last.held[Down] }

// over is whether there is nothing more to try with trials of this length.
func (s *search) over() bool {
	return s.held() || s.out.Doubt != "" || s.out.Nothing[Up] || s.out.Nothing[Down]
}

func (s *search) noteAsked() {
	s.out.Asked, s.out.AtAsked, s.out.SlowedAtAsked = s.last.trial, s.last.verdict, s.last.slowed
}

// settle lowers the directions that did not hold until both do together.
func (s *search) settle(ctx context.Context) error {
	for range rounds {
		for _, way := range [2]Direction{Up, Down} {
			if s.over() {
				return nil
			}
			if s.last.held[way] || s.last.open(way) {
				continue
			}
			if err := s.lower(ctx, way); err != nil {
				return err
			}
		}
	}
	if !s.over() {
		s.out.Doubt, s.out.About = Unsteady, [2]bool{true, true}
	}
	return nil
}

// confirm tries the rates that held for ConfirmSeconds. When they were too high after all, the
// search goes on from what that trial showed, with trials as long.
func (s *search) confirm(ctx context.Context) error {
	short := s.last.trial
	s.seconds = max(s.seconds, ConfirmSeconds)
	if err := s.try(ctx); err != nil {
		return err
	}
	// Without the time for its repeats the longer trial decides nothing.
	if short == s.out.Asked && s.out.Doubt != NotEnoughTime {
		s.noteAsked()
	}
	if s.out.Doubt != "" {
		s.out.Unconfirmed = short
		return nil
	}
	return s.settle(ctx)
}

// try runs a trial at the rates of now, and again while it shows nothing about the network. The
// outcome has a Doubt after the last of them. A direction that only came later and later may have
// met something else on the path for a moment, so that trial is run again, for ConfirmSeconds or
// longer, and it fails only when it slowed in two of those in a row. That decides for the pair:
// what the other direction does can't take it back. The trials after them are as long.
func (s *search) try(ctx context.Context) error {
	left, slowed, earlier := 1+Repeats, 0, s.number
	var before *judged
	for left > 0 {
		s.spent += takes(s.seconds)
		if s.out.Trials == MaxTrials || s.test.Longest > 0 && s.spent > s.test.Longest {
			s.out.Doubt, s.out.About = NotEnoughTime, [2]bool{true, true}
			break
		}
		s.number++
		trial, err := s.run(ctx, refsession.Trial{
			Number: s.number, UpMbps: s.rate[Up], DownMbps: s.rate[Down], Seconds: s.seconds,
		})
		if err != nil {
			return err
		}
		s.out.Trials++
		s.judge(trial)
		s.last.seconds, s.last.repeats = s.seconds, before
		switch {
		case s.out.Doubt != "":
			left--
		case s.last.slowedAgain(Up) || s.last.slowedAgain(Down) || !s.last.slowed[Up] && !s.last.slowed[Down]:
			s.last.leaveOpen(false)
			return nil
		case slowed == Repeats: // The two directions took turns.
			s.out.Doubt, s.out.About = Unsteady, [2]bool{true, true}
			left = 0
		default:
			slowed++
			before, s.seconds = new(s.last), max(s.seconds, ConfirmSeconds)
			s.out.Repeated++
		}
	}
	if s.number > earlier { // Otherwise the latest trial is of rates that are decided.
		s.last.leaveOpen(true)
	}
	return nil
}

// slowedAgain is whether way only slowed, as in the trial before, which was long enough.
func (j *judged) slowedAgain(way Direction) bool {
	return j.slowed[way] && j.repeats != nil && j.repeats.seconds >= ConfirmSeconds && j.repeats.slowed[way]
}

// leaveOpen takes back the verdict on a direction that only slowed, when no trial after this one
// decides: on one that did not slow again, or on every one.
func (j *judged) leaveOpen(every bool) {
	for _, way := range [2]Direction{Up, Down} {
		if j.slowed[way] && (every || !j.slowedAgain(way)) {
			j.verdict[way] = modtypes.VerdictInconclusive
		}
	}
}

// open is whether way only slowed, and nobody knows whether it would again.
func (j *judged) open(way Direction) bool {
	return j.slowed[way] && j.verdict[way] == modtypes.VerdictInconclusive
}

// judge takes trial as the latest. The outcome's Doubt is this trial's, or none.
func (s *search) judge(trial *Trial) {
	s.last = judged{trial: trial}
	s.out.Doubt, s.out.About = "", [2]bool{}
	for way := range trial.Ways {
		held, doubt := trial.Ways[way].holds(s.test.Asked[way].LossPct)
		s.last.held[way] = held
		s.last.slowed[way] = !held && doubt == "" && trial.Ways[way].LossPct() <= s.test.Asked[way].LossPct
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

// step is the least that a direction's rate is changed by.
func (s *search) step(way Direction) float64 {
	const bitsPerByte, perMega = 8, 1e6
	fewest := float64(minFrames*s.test.FrameSize) * bitsPerByte / float64(s.seconds) / perMega
	return max(s.test.Asked[way].Mbps*resolution, fewest)
}

// lower finds the highest rate that way carries while the other direction keeps its own. The
// latest trial is then the one at that rate.
func (s *search) lower(ctx context.Context, way Direction) error {
	before, best := s.last, judged{}
	r, limit := span{high: s.rate[way]}, s.limit(way)
	for {
		if limit > 0 { // A short trial could not tell whether it is right.
			s.seconds = max(s.seconds, ConfirmSeconds)
		}
		r.step = s.step(way)
		if !r.open() {
			break
		}
		if s.rate[way] = s.nextRate(&r, limit, way, best.trial); s.rate[way] == 0 {
			break
		}
		if err := s.try(ctx); err != nil {
			return err
		}
		if s.out.Doubt != "" {
			s.out.Unconfirmed = best.pair()
			return nil
		}
		if s.last.open(way) { // The other direction failed, so that one is lowered before this rate is tried again.
			return nil
		}
		held := s.last.held[way]
		if r.tell(s.rate[way], held); held {
			best = s.last
		}
		if !held || s.rate[way] > limit { // One that holds above the limit shows that it was wrong.
			limit = s.limit(way)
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

// nextRate is the rate to try for way: just below a limit, then clearly above it, and without one
// where r says. It is 0 when the rate above the limit has failed too.
func (s *search) nextRate(r *span, limit float64, way Direction, best *Trial) float64 {
	const near = 1.1 // steps, as two trials never deliver quite the same
	switch {
	case limit <= r.step:
		return r.next(s.last.trial.Ways[way].carriedMbps(s.test.FrameSize))
	case best == nil || limit-r.low > r.step*near:
		return min(limit, r.high) - r.step
	}
	const clearly = 1.5 / 100 // of what a trial does not notice, which is in percent
	above := limit * (1 + clearly*best.Ways[way].unseenPct())
	if above > r.high-r.step {
		return 0
	}
	return max(above, r.low+r.step)
}

// limit is the most that way carries by the latest trial and the one that it repeated, or 0 when
// they say nothing about it: what a path delivers while a queue on it grows is all that it can.
// Where loss is allowed, a higher rate may keep to its limits.
func (s *search) limit(way Direction) float64 {
	if !s.last.slowed[way] || s.test.Asked[way].LossPct > 0 {
		return 0
	}
	most := s.last.trial.Ways[way].mostMbps(s.test.FrameSize)
	if first := s.last.repeats; first != nil && first.slowed[way] {
		most = max(most, first.trial.Ways[way].mostMbps(s.test.FrameSize))
	}
	return most
}

// span is where the rate sought lies: low held, and high did not.
type span struct {
	low, high, step float64
	// guessed is how often the rate that the path seems to carry was tried.
	guessed int
	// stride is how far above low the next rate is once a guess held, and 0 before and after that.
	stride float64
}

func (r *span) open() bool {
	return r.high-r.low > r.step*(1+rounding)
}

// next is the rate to try after a trial that showed about how much the path carries, so most searches end after two trials: there, and one step higher.
func (r *span) next(carried float64) float64 {
	const half, double = 2, 2
	middle := (r.low + r.high) / half
	if r.stride > 0 {
		rate := min(r.low+r.stride, middle)
		r.stride *= double
		return rate
	}
	if guess := min(carried*(1-resolution), r.high-r.step); r.low == 0 && r.guessed < guesses && guess >= r.step {
		r.guessed++
		r.stride = r.step
		return guess
	}
	return middle
}

// tell takes in whether rate held.
func (r *span) tell(rate float64, held bool) {
	if held {
		r.low = rate
		return
	}
	r.high, r.stride = rate, 0
}
