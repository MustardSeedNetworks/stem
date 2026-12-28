// SPDX-License-Identifier: BUSL-1.1

package twoway_test

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

const (
	frameSize = 1518
	seconds   = 10
	up, down  = twoway.Up, twoway.Down
)

// path is a made-up one. What does not fit waits until its queue is full, and is lost then.
type path struct {
	up, down float64
	// queue is how many seconds of what a direction carries may wait.
	queue [2]float64
	// burst is how many seconds of a trial's measured part have passed before a direction holds
	// back what is too much for it.
	burst float64
	// jumps is by how much each delay is longer in the second half of the measured part, in ms.
	jumps func(refsession.Trial) float64
	// both is what the two directions carry together, or 0 for no such limit. Each loses the
	// same share of what is above it.
	both float64
	// loses is a share lost at any rate.
	loses [2]float64
	// before changes the path for a trial, and alter the trial before it is judged.
	before func(refsession.Trial)
	alter  func(*twoway.Trial)
	trials []refsession.Trial
}

func framesAt(mbps float64, seconds int) float64 {
	return mbps * 1e6 / 8 / frameSize * float64(seconds)
}

func (p *path) run(_ context.Context, asked refsession.Trial) (*twoway.Trial, error) {
	p.trials = append(p.trials, asked)
	if p.before != nil {
		p.before(asked)
	}
	rates := [2]float64{asked.UpMbps, asked.DownMbps}
	arrives := [2]float64{min(rates[up], p.up), min(rates[down], p.down)}
	if sum := arrives[up] + arrives[down]; p.both > 0 && sum > p.both {
		arrives[up], arrives[down] = arrives[up]*p.both/sum, arrives[down]*p.both/sum
	}
	jump := 0.0
	if p.jumps != nil {
		jump = p.jumps(asked)
	}
	trial := &twoway.Trial{Number: asked.Number}
	for d := range trial.Ways {
		w := &trial.Ways[d]
		*w = twoway.Way{
			Mbps: rates[d], Sent: uint64(framesAt(rates[d], asked.Seconds)), Seconds: float64(asked.Seconds),
			Received: uint64(framesAt(arrives[d], asked.Seconds) * (1 - p.loses[d])),
			Dropped:  new(uint64), Overlapped: true,
		}
		waits := func(float64) float64 { return 0 }
		if p.queue[d] > 0 && arrives[d] > 0 {
			waits = p.waits(rates[d]/arrives[d]-1, p.queue[d])
			delivered := w.Seconds + waits(w.Seconds) - waits(0) + (rates[d]/arrives[d]-1)*min(p.burst, w.Seconds)
			w.Received = min(w.Sent, uint64(framesAt(arrives[d], asked.Seconds)*delivered/w.Seconds)+1)
		}
		w.Delay = grown(w.Seconds, func(at float64) float64 {
			if at > w.Seconds/2 {
				return 1000*waits(at) + jump
			}
			return 1000 * waits(at)
		})
	}
	if p.alter != nil {
		p.alter(trial)
	}
	return trial, nil
}

// waits is how long what is too much waits in a queue that long, at a time in the measured part.
// It begins to fill in the warm-up, or once the burst is over.
func (p *path) waits(tooMuch, queue float64) func(at float64) float64 {
	before := refsession.TwoWayWarmup.Seconds()
	if p.burst > 0 {
		before = -p.burst
	}
	return func(at float64) float64 { return min(queue, tooMuch*max(0, before+at)) }
}

// grown is what a trial of seconds shows of a delay, in ms.
func grown(seconds float64, delay func(at float64) float64) *refsession.DelayGrowth {
	parts := make([]dataplane.DelayPart, 20)
	for i := range parts {
		at := (float64(i) + 0.5) * seconds / float64(len(parts))
		parts[i] = dataplane.DelayPart{Frames: 1, MeanMs: delay(at)}
	}
	return twoway.DelayOf(parts)
}

func (p *path) test(t *testing.T, asked [2]twoway.Asked) *twoway.Outcome {
	t.Helper()
	out, err := twoway.Run(t.Context(), twoway.Test{Asked: asked, FrameSize: frameSize, Seconds: seconds}, p.run)
	if err != nil {
		t.Fatal(err)
	}
	if out.Held != nil && out.Held.Ways[up].Seconds < twoway.ConfirmSeconds {
		t.Errorf("the result rests on %v s", out.Held.Ways[up].Seconds)
	}
	if out.Trials != len(p.trials) {
		t.Errorf("it counts %d trials of %d", out.Trials, len(p.trials))
	}
	for i, trial := range p.trials {
		if trial.Seconds != seconds && trial.Seconds != twoway.ConfirmSeconds {
			t.Errorf("trial %d takes %d s", i+1, trial.Seconds)
		}
		if trial.Number != uint32(i+1) || trial.UpMbps > asked[up].Mbps || trial.DownMbps > asked[down].Mbps {
			t.Errorf("trial %d is %+v: a number of its own, and no rate above the one entered", i+1, trial)
		}
	}
	return out
}

func rates(upMbps, downMbps float64) [2]twoway.Asked {
	return [2]twoway.Asked{{Mbps: upMbps}, {Mbps: downMbps}}
}

func TestTheSearchFindsWhatEachDirectionCarries(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		path     path
		asked    [2]twoway.Asked
		up, down float64
		most     int
	}{
		"both at once":              {path{up: 100, down: 20}, rates(100, 20), 100, 20, 2},
		"up is slower":              {path{up: 20, down: 100}, rates(100, 100), 20, 100, 4},
		"down is slower":            {path{up: 100, down: 20}, rates(100, 100), 100, 20, 4},
		"both are slower":           {path{up: 63.7, down: 7.31}, rates(1000, 500), 63.7, 7.31, 8},
		"just too much":             {path{up: 99.95, down: 100}, rates(100, 100), 99.9, 100, 4},
		"loses at every rate":       {path{up: 100, down: 100, loses: [2]float64{0.01}}, rates(100, 100), 0, 0, 30},
		"loses as much as it may":   {path{up: 90, down: 50, loses: [2]float64{0.01, 0}}, [2]twoway.Asked{{100, 1.5}, {50, 0}}, 90.4, 50, 14},
		"loses down, not too much":  {path{up: 90, down: 50, loses: [2]float64{0, 0.004}}, [2]twoway.Asked{{90, 0}, {50, 0.5}}, 90, 50, 2},
		"nothing arrives down here": {path{up: 90}, rates(90, 50), 0, 0, 30},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := tc.path.test(t, tc.asked)
			if out.Doubt != "" || out.Shared || out.Trials > tc.most {
				t.Errorf("%+v, want a result within %d trials", out, tc.most)
			}
			if tc.up == 0 {
				if out.Held != nil || out.Passed() || out.Nothing[up] == out.Nothing[down] {
					t.Errorf("%+v, want one direction that carries nothing", out)
				}
				return
			}
			holdsAbout(t, out, tc.up, tc.down)
			if passed := rates(
				tc.up,
				tc.down,
			) == rates(
				tc.asked[up].Mbps,
				tc.asked[down].Mbps,
			); out.Passed() != passed {
				t.Errorf("passed: %v, want %v", out.Passed(), passed)
			}
		})
	}
}

// holdsAbout is that both directions held together, at these rates.
func holdsAbout(t *testing.T, out *twoway.Outcome, upMbps, downMbps float64) {
	t.Helper()
	if out.Held == nil {
		t.Fatalf("no trial held: %+v", out)
	}
	for d, want := range [2]float64{upMbps, downMbps} {
		if got := out.Held.Ways[d].Mbps; math.Abs(got-want) > 0.0025*out.Asked.Ways[d].Mbps {
			t.Errorf("direction %d: %.3f Mbps, want %.3f", d, got, want)
		}
	}
}

// With one capacity for both, the pair found depends on which was lowered first.
func TestAPathThatSharesItsCapacitySaysSo(t *testing.T) {
	p := path{up: 100, down: 100, both: 120}
	out := p.test(t, rates(100, 100))
	if !out.Shared || out.Held == nil || out.Passed() {
		t.Fatalf("%+v, want a pair of rates that says it is one of several", out)
	}
	if sum := out.Held.Ways[up].Mbps + out.Held.Ways[down].Mbps; sum > 120 || sum < 119 {
		t.Errorf("both together %.2f Mbps, want just under 120", sum)
	}
}

// A queue delivers every frame of a rate that is too high, only later and later.
func TestAQueueHidesNoRateThatIsTooHigh(t *testing.T) {
	for name, tc := range map[string]struct {
		asked, queue float64
		slowed       bool // Otherwise it loses frames too.
		most         int
	}{
		"half as much again":       {150, 10, false, 7}, // The queue is full before the longer trial ends.
		"2 % too much":             {102, 10, true, 6},
		"full before the measured": {102, 0.02, false, 8},
		"full in the middle":       {110, 0.5, false, 18},
	} {
		for _, d := range []twoway.Direction{up, down} {
			t.Run(name, func(t *testing.T) {
				p := path{up: 100, down: 100}
				p.queue[d] = tc.queue
				asked := rates(100, 100)
				asked[d].Mbps = tc.asked
				test := twoway.Test{Asked: asked, FrameSize: frameSize, Seconds: seconds}
				out := p.test(t, asked)
				if out.Held == nil || out.Passed() || out.SlowedAtAsked[d] != tc.slowed || out.Trials > tc.most {
					t.Fatalf("%+v, want slowed %v and a lower rate within %d trials", out, tc.slowed, tc.most)
				}
				most := 100 * (1 + out.Result(test).NoticedPct/100)
				if got := out.Held.Ways[d].Mbps; got > most || got < 100-2*tc.asked/1000 {
					t.Errorf("direction %d: %.3f Mbps, want 100 to %.3f", d, got, most)
				}
				failsBecause(t, out.Result(test), d, tc.slowed)
			})
		}
	}
}

// failsBecause is that the rate entered failed for d, which lost frames or only slowed them.
func failsBecause(t *testing.T, result *twoway.RatePair, d twoway.Direction, slowed bool) {
	t.Helper()
	reason := [2]string{"two_way_loss_up", "two_way_loss_down"}[d]
	if slowed {
		reason = [2]string{"two_way_slowed_up", "two_way_slowed_down"}[d]
	}
	if got := result.Judge(); got.Verdict != modtypes.VerdictFail || string(got.Reason.Code) != reason {
		t.Errorf("%+v, want a failure because of %s", got, reason)
	}
}

// Something else on the path may fill a queue for a moment, so the trial after decides.
func TestADelayThatGrowsOnceIsMeasuredAgain(t *testing.T) {
	for grows, decides := range map[uint32]uint32{1: 2, 2: 3, 3: 3} { // The second is a long one already.
		passes := grows < 3
		p := path{up: 100, down: 100, alter: func(trial *twoway.Trial) {
			if trial.Number <= grows {
				trial.Ways[down].Delay.GrowthMs = 100
			}
		}}
		out := p.test(t, rates(100, 100))
		if out.Passed() != passes || out.SlowedAtAsked[down] == passes || out.Asked.Number != decides {
			t.Errorf("grown %d times: %+v, want passed %v by trial %d", grows, out, passes, decides)
		}
	}
}

// Two ordinary clocks drift apart by 0.2 ms in a second, and a trial of 300 s allows for it.
func TestClocksThatDriftDoNotSlowAPath(t *testing.T) {
	for growth, passes := range map[float64]bool{60: true, -60: true, 319: true, 321: false} {
		run := func(_ context.Context, asked refsession.Trial) (*twoway.Trial, error) {
			trial := &twoway.Trial{Number: asked.Number}
			for d := range trial.Ways {
				trial.Ways[d] = twoway.Way{
					Mbps: 1, Sent: 1e4, Received: 1e4, Seconds: 300, Dropped: new(uint64), Overlapped: true,
					Delay: &refsession.DelayGrowth{GrowthMs: growth},
				}
			}
			return trial, nil
		}
		out, err := twoway.Run(t.Context(), twoway.Test{Asked: rates(1, 1), FrameSize: frameSize, Seconds: 300}, run)
		if err != nil || out.Passed() != passes {
			t.Errorf("%v ms: %+v, %v; want passed %v", growth, out, err, passes)
		}
	}
}

// What a computer may have caused itself is neither the network's loss nor a pass.
func TestATrialThatShowsNothingIsRepeatedThenDoubted(t *testing.T) {
	some := func(n uint64) *uint64 { return &n }
	for name, tc := range map[string]struct {
		alter func(*twoway.Way)
		loses float64
		want  twoway.Doubt
	}{
		"sent 1.1 % too little":          {func(w *twoway.Way) { w.NotSent = w.Sent * 12 / 1000 }, 0, twoway.SentTooLittle},
		"sent too little, within limits": {func(w *twoway.Way) { w.NotSent = w.Sent }, 0, twoway.SentTooLittle},
		"sent too little, in bursts": {
			func(w *twoway.Way) { w.NotSent, w.Uneven = w.Sent, w.Lost() }, 0.01, twoway.SentTooLittle,
		},
		"sent nothing":                   {func(w *twoway.Way) { *w = twoway.Way{Dropped: some(0)} }, 0, twoway.SentTooLittle},
		"own drops not known":            {func(w *twoway.Way) { w.Dropped = nil }, 0, twoway.DropsUnknown},
		"own drops not known, and loss":  {func(w *twoway.Way) { w.Dropped = nil }, 0.01, twoway.DropsUnknown},
		"the receiver may have lost all": {func(w *twoway.Way) { w.Dropped = some(w.Lost()) }, 0.01, twoway.ReceiverDropped},
		"bursts may have cost it all":    {func(w *twoway.Way) { w.Uneven = w.Lost() }, 0.01, twoway.SentUnevenly},
		"too few to compare":             {func(w *twoway.Way) { w.Delay = nil }, 0, twoway.DelayUnknown},
		"later and later, sent too little": {
			func(w *twoway.Way) { w.NotSent, w.Delay.GrowthMs = w.Sent, 1000 }, 0, twoway.SentTooLittle,
		},
		"measured without the other": {func(w *twoway.Way) { w.Overlapped = false }, 0, twoway.NotTogether},
	} {
		for _, d := range []twoway.Direction{up, down} {
			t.Run(name, func(t *testing.T) {
				p := path{up: 100, down: 100, alter: func(trial *twoway.Trial) { tc.alter(&trial.Ways[d]) }}
				p.loses[d] = tc.loses
				out := p.test(t, rates(100, 100))
				if out.Doubt != tc.want || !out.About[d] || out.About[1-d] || out.Held != nil || out.Passed() {
					t.Errorf("direction %d: %+v, want no result for %q", d, out, tc.want)
				}
				if out.Trials != 1+twoway.Repeats {
					t.Errorf("%d trials, want the first and %d repeats", out.Trials, twoway.Repeats)
				}
			})
		}
	}
}

// Three of four trials are spoiled, and both directions need many: the test has to end.
func TestASearchThatTakesTooLongHasNoResult(t *testing.T) {
	p := path{up: 60, down: 60, loses: [2]float64{0.01, 0.01}}
	p.alter = func(trial *twoway.Trial) {
		if trial.Number%(1+twoway.Repeats) != 0 {
			trial.Ways[up].Dropped = nil
		}
	}
	out := p.test(t, [2]twoway.Asked{{Mbps: 100, LossPct: 1.5}, {Mbps: 100, LossPct: 1.5}})
	if out.Doubt != twoway.NotEnoughTime || out.Trials != twoway.MaxTrials || out.Held != nil {
		t.Errorf("%+v, want no result after %d trials", out, twoway.MaxTrials)
	}
}

func TestASpoiledTrialDoesNotSpoilTheTest(t *testing.T) {
	p := path{up: 100, down: 100}
	p.alter = func(trial *twoway.Trial) {
		if trial.Number <= twoway.Repeats {
			trial.Ways[down].Dropped = nil
		}
	}
	if out := p.test(t, rates(100, 100)); !out.Passed() || out.Trials != 1+twoway.Repeats+1 {
		t.Errorf("%+v, want a pass in the last repeat, and in the longer trial", out)
	}
}

// A network that loses too much of what a slow computer sends does not carry the rate asked for.
// The search goes on to one that the computer keeps.
func TestASlowComputerStillFindsWhatTheNetworkCarries(t *testing.T) {
	const most = 60
	p := path{up: 40, down: 100}
	p.alter = func(trial *twoway.Trial) {
		w := &trial.Ways[up]
		if w.Mbps <= most {
			return
		}
		w.Sent = uint64(framesAt(most, int(w.Seconds)))
		w.NotSent = uint64(framesAt(w.Mbps, int(w.Seconds))) - w.Sent
	}
	out := p.test(t, rates(100, 100))
	holdsAbout(t, out, 40, 100)
	if asked := out.Asked.Ways[up]; asked.NotSent == 0 || asked.Sent == 0 {
		t.Errorf("%+v, want what the computer did not send in the first trial", asked)
	}
}

// What the computers may have cost explains only that much.
func TestLossBeyondTheComputersOwnIsTheNetworks(t *testing.T) {
	p := path{up: 80, down: 100}
	p.alter = func(trial *twoway.Trial) {
		one := uint64(1)
		trial.Ways[up].Dropped, trial.Ways[up].Uneven = &one, 1
	}
	if out := p.test(t, rates(100, 100)); out.Doubt != "" || out.Asked == nil || out.Held == nil ||
		out.Held.Ways[up].Mbps > 80 {
		t.Errorf("%+v, want about 80 Mbps up", out)
	}
}

// The upward direction carries less each time that the downward one was searched, so no trial
// holds both.
func TestAPathThatNeverSettlesHasNoResult(t *testing.T) {
	p := path{up: 90, down: 90}
	last := 100.0
	p.alter = func(trial *twoway.Trial) {
		if now := trial.Ways[down].Mbps; now != last {
			last = now
			p.up, p.down = p.up*0.9, p.down*0.99
			trial.Ways[up].Received = 0
		}
	}
	out := p.test(t, rates(100, 100))
	if out.Doubt != twoway.Unsteady || !out.About[up] || !out.About[down] || out.Held != nil {
		t.Errorf("%+v, want no result for %q", out, twoway.Unsteady)
	}
}

// One direction that stops holding is searched again, from the rate it had.
func TestADirectionThatStopsHoldingIsLoweredAgain(t *testing.T) {
	p := path{up: 80, down: 80}
	p.before = func(trial refsession.Trial) {
		if trial.DownMbps < 100 {
			p.up = 70
		}
	}
	holdsAbout(t, p.test(t, rates(100, 100)), 70, 80)
}

// A search never outlives its session, whose trials take 13 s more than they are measured.
func TestASearchKeepsToTheTimeOfItsSession(t *testing.T) {
	for name, tc := range map[string]struct {
		seconds int
		longest time.Duration
		most    int // Trials that it has time for
	}{
		"all its trials":      {10, 2 * time.Hour, twoway.MaxTrials},
		"fewer long ones":     {120, time.Hour, 27},
		"none, not even one":  {3600, time.Hour, 0},
		"no repeats at 60 s":  {10, 4 * time.Minute, 0},
		"none if they slow":   {60, 7*73*time.Second - 1, 0},
		"just enough repeats": {60, 7 * 73 * time.Second, 7},
	} {
		test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: tc.seconds}
		needs := test.Within(tc.longest)
		if (needs == 0) != (tc.most == 0) || needs > tc.longest {
			t.Errorf("%s: it needs %v of %v", name, needs, tc.longest)
		}
		if needs == 0 {
			continue
		}
		// Three of four trials are spoiled, so it runs out of them.
		p := path{up: 60, down: 60, loses: [2]float64{0.01, 0.01}, alter: func(trial *twoway.Trial) {
			if trial.Number%(1+twoway.Repeats) != 0 {
				trial.Ways[up].Dropped = nil
			}
		}}
		test.Asked = [2]twoway.Asked{{Mbps: 100, LossPct: 1.5}, {Mbps: 100, LossPct: 1.5}}
		out, err := twoway.Run(t.Context(), test, p.run)
		if err != nil || out.Doubt != twoway.NotEnoughTime || out.Trials != tc.most {
			t.Errorf("%s: %+v, %v; want %q after %d trials", name, out, err, twoway.NotEnoughTime, tc.most)
		}
		took := time.Duration(0)
		for _, trial := range p.trials {
			took += time.Duration(trial.Seconds+13) * time.Second
		}
		if took > needs {
			t.Errorf("%s: its trials take %v of %v", name, took, needs)
		}
	}
}

// What a short trial shows is tried once more for longer, whether or not it is the rate entered.
func TestAResultRestsOnALongTrial(t *testing.T) {
	p := path{up: 100, down: 63}
	out := p.test(t, rates(100, 100))
	holdsAbout(t, out, 100, 63)
	long := 0
	for _, trial := range p.trials {
		if trial.Seconds == twoway.ConfirmSeconds {
			long++
		}
	}
	if long != 1 || out.Held.Number != uint32(out.Trials) {
		t.Errorf("%d long trials, and trial %d of %d held; want one, the last", long, out.Held.Number, out.Trials)
	}
	entered := path{up: 100, down: 100}
	if got := entered.test(t, rates(100, 100)); !got.Passed() || got.Trials != 2 {
		t.Errorf("%+v, want a pass in the second trial", got)
	}
	again := path{up: 100, down: 100}
	test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: twoway.ConfirmSeconds}
	if got, err := twoway.Run(t.Context(), test, again.run); err != nil || !got.Passed() || got.Trials != 1 {
		t.Errorf("%+v, %v; want a trial as long to be enough", got, err)
	}
}

// A path that first lets a burst through holds back what is too much only later: a short trial
// says too little of it.
func TestABurstThatPassesHidesNoRateThatIsTooHigh(t *testing.T) {
	const short, carries, asked = 5, 100, 101
	p := path{up: carries, down: 200, queue: [2]float64{up: 100}, burst: short / 2.0}
	test := twoway.Test{Asked: rates(asked, 100), FrameSize: frameSize, Seconds: short}
	out, err := twoway.Run(t.Context(), test, p.run)
	if err != nil {
		t.Fatal(err)
	}
	if p.trials[0].Seconds != short || p.trials[1].Seconds != twoway.ConfirmSeconds || p.trials[1].UpMbps != asked {
		t.Fatalf("%+v: the short trial shows it, so this path proves nothing", p.trials[:2])
	}
	if out.Passed() || !out.SlowedAtAsked[up] || out.Asked.Ways[up].Seconds != twoway.ConfirmSeconds {
		t.Errorf("%+v, want the long trial to fail the rate entered", out)
	}
	if out.Held == nil {
		t.Fatalf("%+v, want a lower rate", out)
	}
	if got := out.Held.Ways[up].Mbps; got > carries*(1+out.Result(test).NoticedPct/100) || got < carries-1 {
		t.Errorf("%.3f Mbps, want about %d", got, carries)
	}
}

// A change of the route makes every later frame late by as much, without too much load. A short
// trial cannot tell that from a queue, however often it is run, so a longer one decides.
func TestADelayThatJumpsDoesNotSlowAPath(t *testing.T) {
	for _, short := range []int{1, 5, 10} {
		for name, jumps := range map[string]func(refsession.Trial) bool{
			"once":                 func(trial refsession.Trial) bool { return trial.Number == 1 },
			"in every short trial": func(trial refsession.Trial) bool { return trial.Seconds == short },
			"in every trial":       func(refsession.Trial) bool { return true },
		} {
			for _, loss := range []float64{0, 1} {
				p := path{up: 200, down: 200, jumps: func(trial refsession.Trial) float64 {
					return map[bool]float64{true: 60}[jumps(trial)]
				}}
				asked := [2]twoway.Asked{{Mbps: 100, LossPct: loss}, {Mbps: 100, LossPct: loss}}
				out, err := twoway.Run(
					t.Context(),
					twoway.Test{Asked: asked, FrameSize: frameSize, Seconds: short},
					p.run,
				)
				if err != nil || !out.Passed() || out.Trials != 2 || out.Repeated != 1 {
					t.Errorf(
						"%s of %d s, %v %% loss allowed: %+v, %v; want a pass on the repeat",
						name,
						short,
						loss,
						out,
						err,
					)
				}
			}
		}
	}
}

// Other traffic makes the delay wander, on a path with room to spare. Short trials often take
// that for a queue; the test must not fail for it.
func TestADelayThatWandersDoesNotSlowAPath(t *testing.T) {
	const short, tests = 5, 1000
	for _, tc := range []struct {
		deviation, correlated float64 // ms and s
		most                  int     // Tests that fail. With two trials of 5 s it is 15 to 100, and with one of 60 s after that up to 20.
	}{{30, 1, 0}, {30, 10, 0}, {60, 1, 0}, {60, 10, 4}} {
		random := rand.New(rand.NewPCG(uint64(tc.deviation), uint64(tc.correlated)))
		repeated, failed := 0, 0
		for range tests {
			p := path{up: 200, down: 200, alter: func(trial *twoway.Trial) {
				for d := range trial.Ways {
					trial.Ways[d].Delay = wandering(random, trial.Ways[d].Seconds, tc.deviation, tc.correlated)
				}
			}}
			test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: short}
			out, err := twoway.Run(t.Context(), test, p.run)
			if err != nil {
				t.Fatal(err)
			}
			repeated += out.Repeated
			if !out.Passed() {
				failed++
			}
		}
		if repeated == 0 || failed > tc.most {
			t.Errorf("%v ms over %v s: %d repeats and %d of %d failed; want some, and at most %d",
				tc.deviation, tc.correlated, repeated, failed, tests, tc.most)
		}
	}
}

// wandering is a delay that strays by deviation ms, and is another one after correlated seconds.
func wandering(random *rand.Rand, seconds, deviation, correlated float64) *refsession.DelayGrowth {
	const parts, looks = 20, 50
	keeps := math.Exp(-seconds / (parts * looks) / correlated)
	strays, now := math.Sqrt(1-keeps*keeps), random.NormFloat64()
	delays := make([]dataplane.DelayPart, parts)
	for i := range delays {
		for range looks {
			now = keeps*now + strays*random.NormFloat64()
			delays[i].MeanMs += deviation * now / looks
		}
		delays[i].Frames = 1
	}
	return twoway.DelayOf(delays)
}

// The rate above a limit is one that its trial notices on a path that carries no more than the
// limit, however long the trials are: one that cannot fail would prove nothing.
func TestTheRateAboveALimitIsOneThatATrialNotices(t *testing.T) {
	for _, long := range []int{5, 60, 120, 300} {
		p := path{up: 100, down: 100, queue: [2]float64{up: 100}}
		test := twoway.Test{Asked: rates(110, 100), FrameSize: frameSize, Seconds: long}
		out, err := twoway.Run(t.Context(), test, p.run)
		last := len(p.trials) - 1
		if err != nil || out.Held == nil || last < 4 {
			t.Fatalf("%d s: %+v, %v; want a result after five trials or more", long, out, err)
		}
		// The rates entered, again, just below the limit, and twice above it.
		notices, above := out.Result(test).NoticedPct, 100*(p.trials[last].UpMbps/100-1)
		if p.trials[last-1].UpMbps != p.trials[last].UpMbps || above < 1.4*notices || above > 1.6*notices {
			t.Errorf("%d s: %.3f %% above the limit, want 1.5 times %.3f %%", long, above, notices)
		}
	}
}

// slowerThan is a path that carries 100 Mbps up, and whose first three trials put the limit
// offPct below that.
func slowerThan(offPct float64) *path {
	return &path{up: 100, down: 100, queue: [2]float64{up: 100}, alter: func(trial *twoway.Trial) {
		if w := &trial.Ways[up]; trial.Number <= 3 {
			w.Delay = &refsession.DelayGrowth{GrowthMs: 1000 * w.Seconds * (w.Mbps/100*(1+offPct/100) - 1)}
		}
	}}
}

// A limit that is a little too low does not make the result less exact.
func TestALimitThatIsALittleTooLowCostsNothing(t *testing.T) {
	for _, off := range []float64{0, 0.05, 0.1, 0.15, 0.2, 0.3} {
		p := slowerThan(off)
		test := twoway.Test{Asked: rates(110, 100), FrameSize: frameSize, Seconds: seconds}
		out := p.test(t, test.Asked)
		if out.Held == nil {
			t.Fatalf("%v %%: %+v, want a result", off, out)
		}
		const exact = 0.12 // Mbps: 0.1 % of the rate entered, and two trials never deliver quite the same
		most := 100 * (1 + out.Result(test).NoticedPct/100)
		if got := out.Held.Ways[up].Mbps; got < 100-exact || got > most {
			t.Errorf(
				"%v %% too low: %.3f Mbps after %d trials, want %.3f to %.3f",
				off,
				got,
				out.Trials,
				100-exact,
				most,
			)
		}
	}
}

// slowsIn makes the directions slow that slows has a bit for, in each of the first trials.
func slowsIn(slows []int) func(*twoway.Trial) {
	return func(trial *twoway.Trial) {
		for d := range trial.Ways {
			if n := int(trial.Number); n <= len(slows) && slows[n-1]&(1<<d) != 0 {
				trial.Ways[d].Delay.GrowthMs = 1000
			}
		}
	}
}

// Each direction has to slow twice in a row itself: what the other does says nothing about it.
func TestTheDirectionsSlowInTurnsWithoutAFailure(t *testing.T) {
	const both = 1<<up | 1<<down
	for name, tc := range map[string]struct {
		seconds int
		slows   []int // The directions that slow, for each trial. None does after them.
		verdict modtypes.Verdict
		trials  int
	}{
		"up, then down":              {60, []int{1 << up, 1 << down}, modtypes.VerdictPass, 3},
		"short, then up, then down":  {10, []int{both, 1 << up, 1 << down}, modtypes.VerdictPass, 4},
		"up, and down once, then up": {60, []int{1 << up, both, 1 << up}, modtypes.VerdictFail, 0},
		"down twice after up":        {60, []int{1 << up, 1 << down, 1 << down}, modtypes.VerdictFail, 0},
		"up twice, and down once":    {60, []int{1 << up, both}, modtypes.VerdictFail, 0},
		"short, then the same":       {10, []int{1 << up, 1 << up, both}, modtypes.VerdictFail, 0},
		"in turns without end":       {60, []int{1, 2, 1, 2, 1, 2, 1, 2}, modtypes.VerdictInconclusive, 4},
	} {
		p := path{up: 200, down: 200, alter: slowsIn(tc.slows)}
		test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: tc.seconds}
		out, err := twoway.Run(t.Context(), test, p.run)
		if err != nil {
			t.Fatal(err)
		}
		got := out.Result(test).Judge()
		if got.Verdict != tc.verdict || tc.trials > 0 && out.Trials != tc.trials {
			t.Errorf("%s: %+v after %d trials, want %q after %d", name, got, out.Trials, tc.verdict, tc.trials)
		}
	}
}

// However the directions slow in the first trials, the search ends soon, with rates, a failure or a
// doubt.
func TestASearchEndsHoweverTheDirectionsSlow(t *testing.T) {
	const first, most = 5, 11 // trials
	for slows := range 1 << (2 * first) {
		pattern := make([]int, first)
		for i := range pattern {
			pattern[i] = slows >> (2 * i) & 3
		}
		for _, seconds := range []int{10, 60} {
			p := path{up: 200, down: 200, alter: slowsIn(pattern)}
			test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: seconds}
			out, err := twoway.Run(t.Context(), test, p.run)
			if err != nil || out.Trials > most {
				t.Fatalf("%d s, %v: %+v, %v; want an end after %d trials or fewer", seconds, pattern, out, err, most)
			}
			failed := out.AtAsked[up] == modtypes.VerdictFail || out.AtAsked[down] == modtypes.VerdictFail
			if !failed && out.Held == nil && out.Doubt == "" {
				t.Errorf("%d s, %v: neither a failure nor a doubt: %+v", seconds, pattern, out)
			}
		}
	}
}

// The one that slowed only once is neither failed nor lowered.
func TestADirectionThatIsLeftOpenKeepsItsRate(t *testing.T) {
	for _, slow := range []twoway.Direction{up, down} {
		other := 1 - slow
		p := path{up: 200, down: 200, alter: func(trial *twoway.Trial) {
			if trial.Number == 2 {
				trial.Ways[other].Delay.GrowthMs = 1000
			}
		}}
		carries := [2]float64{100, 100}
		carries[slow] = 63
		*[2]*float64{&p.up, &p.down}[slow], p.queue[slow] = 63, 1000
		test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: 60}
		out, err := twoway.Run(t.Context(), test, p.run)
		if err != nil || out.AtAsked[slow] != modtypes.VerdictFail ||
			out.AtAsked[other] != modtypes.VerdictInconclusive {
			t.Fatalf("%+v, %v; want only direction %d to fail", out, err, slow)
		}
		holdsAbout(t, out, carries[up], carries[down])
		failsBecause(t, out.Result(test), slow, true)
	}
}

// The same while its own rate is sought: the other one is lowered, and then that rate is tried again.
func TestARateThatIsLeftOpenIsTriedAgain(t *testing.T) {
	for _, slow := range []twoway.Direction{up, down} {
		other := 1 - slow
		p := path{up: 200, down: 200, alter: func(trial *twoway.Trial) {
			if trial.Number == 3 || trial.Number == 4 {
				trial.Ways[other].Delay.GrowthMs = 1000
			}
			if trial.Number == 4 {
				trial.Ways[slow].Delay.GrowthMs = 1000
			}
		}}
		*[2]*float64{&p.up, &p.down}[slow], p.queue[slow] = 63, 1000
		test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: 60}
		out, err := twoway.Run(t.Context(), test, p.run)
		if err != nil || out.Held == nil || len(p.trials) < 5 {
			t.Fatalf("%+v, %v; want a result after five trials or more", out, err)
		}
		before, after := p.trials[3], p.trials[4]
		open := [2]float64{before.UpMbps, before.DownMbps}
		next := [2]float64{after.UpMbps, after.DownMbps}
		if next[slow] != open[slow] || next[other] >= open[other] {
			t.Errorf("%v Mbps after %v, where only direction %d failed", next, open, other)
		}
	}
}

// One trial in which the frames only came later and later fails nothing when none after it could
// decide, whatever kept them from it.
func TestADirectionThatSlowedOnceIsLeftOpen(t *testing.T) {
	const short, long = 23 * time.Second, 74 * time.Second
	for name, tc := range map[string]struct {
		seconds int
		longest time.Duration
		// slows and spoiled are the first trials in which up slows, and down cannot tell its drops.
		slows, spoiled uint32
		trials         int
		doubt          twoway.Doubt
	}{
		"the first, no time":                {60, long, 1, 99, 1, twoway.NotEnoughTime},
		"the first long one, no time":       {10, short + long, 1, 99, 2, twoway.NotEnoughTime},
		"the first, no clear one after it":  {60, 0, 1, 2, 5, twoway.DropsUnknown},
		"no clear one at all":               {60, 0, 1, 1, 4, twoway.DropsUnknown},
		"confirming, no time":               {10, short + long, 2, 99, 2, twoway.NotEnoughTime},
		"confirming, no clear one after it": {10, 0, 2, 3, 6, twoway.DropsUnknown},
	} {
		p := path{up: 100, down: 100, alter: func(trial *twoway.Trial) {
			if trial.Number >= tc.slows {
				trial.Ways[up].Delay.GrowthMs = 1000
			}
			if trial.Number >= tc.spoiled {
				trial.Ways[down].Dropped = nil
			}
		}}
		test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: tc.seconds, Longest: tc.longest}
		out, err := twoway.Run(t.Context(), test, p.run)
		if err != nil || out.Doubt != tc.doubt || out.Trials != tc.trials {
			t.Errorf("%s: %+v, %v; want %q after %d trials", name, out, err, tc.doubt, tc.trials)
			continue
		}
		result := out.Result(test)
		if got := result.Judge(); got.Verdict != modtypes.VerdictInconclusive || result.Up.Slowed ||
			result.Up.Loss.State != modtypes.Met {
			t.Errorf("%s: %+v of %+v, want no verdict", name, got, result)
		}
	}
}

// The rate above the limit holds, and then the time is over: nobody knows how much more the path
// carries, so no rate is the result. The one that held is named as what it is.
func TestNoRateStandsWhenTheTimeEndsAboveALimit(t *testing.T) {
	const short, long = 23 * time.Second, 73 * time.Second
	p := slowerThan(1)
	test := twoway.Test{Asked: rates(110, 100), FrameSize: frameSize, Seconds: seconds, Longest: short + 4*long}
	out, err := twoway.Run(t.Context(), test, p.run)
	if err != nil || len(p.trials) != 5 || p.trials[4].UpMbps <= p.trials[3].UpMbps {
		t.Fatalf("%+v, %v after %+v; want the rate above the limit last", out, err, p.trials)
	}
	result := out.Result(test)
	if out.Doubt != twoway.NotEnoughTime || result.Up.Held != nil || result.NotFound == nil {
		t.Errorf("%+v, want no result, and that the time was over", result)
	}
	if got := result.Up.Unconfirmed; got == nil || got.Seconds != twoway.ConfirmSeconds ||
		got.Mbps != p.trials[4].UpMbps {
		t.Errorf("%+v, want the rate that held last", got)
	}
}

// The queue is long only after the first trial, so a rate that a short trial held is known to be
// too high when the trials become longer.
func TestAShortTrialIsConfirmedAfterLongOnesToo(t *testing.T) {
	p := path{up: 90, down: 100}
	p.before = func(trial refsession.Trial) {
		if trial.Number > 1 {
			p.queue[up] = 100
		}
	}
	holdsAbout(t, p.test(t, rates(100, 100)), 90, 100)
}

// What a jump makes of the rate that a path delivers does not push the result down.
func TestALimitThatWasWrongIsDropped(t *testing.T) {
	for _, short := range []int{1, 5, 10} {
		p := path{up: 100, down: 100, queue: [2]float64{up: 10}, jumps: func(trial refsession.Trial) float64 {
			return map[bool]float64{true: 50}[trial.Seconds == short]
		}}
		out, err := twoway.Run(
			t.Context(),
			twoway.Test{Asked: rates(104, 80), FrameSize: frameSize, Seconds: short},
			p.run,
		)
		if err != nil {
			t.Fatal(err)
		}
		holdsAbout(t, out, 100, 80)
		took := time.Duration(0)
		for _, trial := range p.trials {
			took += time.Duration(trial.Seconds+13) * time.Second
		}
		if took > time.Hour || out.Trials > twoway.MaxTrials {
			t.Errorf("%d s: %d trials take %v", short, out.Trials, took)
		}
	}
}

// Rates that only short trials held are no result, and are named as what they are.
func TestRatesThatNobodyConfirmedAreNoResult(t *testing.T) {
	short := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: seconds}
	spoiled := func(trial *twoway.Trial) {
		if trial.Ways[up].Seconds >= twoway.ConfirmSeconds {
			trial.Ways[up].Dropped = nil
		}
	}
	higher := func(trial *twoway.Trial) {
		if trial.Number > 2 { // The second held a little less than the path carries.
			trial.Ways[up].Dropped = nil
		}
	}
	later := func(trial *twoway.Trial) {
		if trial.Ways[up].Seconds >= twoway.ConfirmSeconds {
			trial.Ways[up].Delay.GrowthMs = 1000
		}
	}
	for name, tc := range map[string]struct {
		up      float64
		alter   func(*twoway.Trial)
		longest time.Duration
		doubt   twoway.Doubt
	}{
		"the rate entered, no time":        {100, nil, 80 * time.Second, twoway.NotEnoughTime},
		"the rate entered, no repeat":      {100, later, 100 * time.Second, twoway.NotEnoughTime},
		"the rate entered, long ones fail": {100, spoiled, 0, twoway.DropsUnknown},
		"a lower rate, no time":            {63, nil, 140 * time.Second, twoway.NotEnoughTime},
		"a lower rate, long ones fail":     {63, spoiled, 0, twoway.DropsUnknown},
		"a lower rate, higher ones fail":   {63, higher, 0, twoway.DropsUnknown},
	} {
		p := path{up: tc.up, down: 100, alter: tc.alter}
		short.Longest = tc.longest
		out, err := twoway.Run(t.Context(), short, p.run)
		if err != nil || out.Held != nil || out.Doubt != tc.doubt || out.Unconfirmed == nil {
			t.Errorf("%s: %+v, %v; want unconfirmed rates for %q", name, out, err, tc.doubt)
			continue
		}
		result := out.Result(short)
		if got := result.Up.Unconfirmed; got == nil || got.Seconds != seconds || math.Abs(got.Mbps-tc.up) > 0.3 {
			t.Errorf("%s: %+v, want about %v Mbps in %d s", name, got, tc.up, seconds)
		}
		want := modtypes.VerdictInconclusive
		if tc.up < 100 {
			want = modtypes.VerdictFail // The rate entered lost frames.
		}
		if got := result.Judge(); got.Verdict != want || result.NotFound == nil || result.NoticedPct != 0 {
			t.Errorf("%s: %+v of %+v, want %q", name, got, result, want)
		}
	}
}

func TestAFailedTrialEndsTheSearch(t *testing.T) {
	broken := errors.New("the link is gone")
	out, err := twoway.Run(t.Context(), twoway.Test{Asked: rates(1, 1), FrameSize: frameSize, Seconds: seconds},
		func(context.Context, refsession.Trial) (*twoway.Trial, error) { return nil, broken })
	if out != nil || !errors.Is(err, broken) {
		t.Errorf("%+v, %v; want the trial's error", out, err)
	}
}

// What one end sent, the other received.
func TestTheTwoEndsCountsAreCrossed(t *testing.T) {
	dropped, grown := uint64(3), refsession.DelayGrowth{GrowthMs: 1.5, UncertainMs: 0.5}
	master := refsession.TrialCounts{Sent: 10, NotSent: 1, Uneven: 2, Seconds: 5, Received: 19, Dropped: &dropped}
	far := refsession.TrialCounts{Sent: 20, Seconds: 6, Received: 8, Duplicates: 4, Foreign: 5, Overlapped: true}
	want := twoway.Trial{Number: 7, Ways: [2]twoway.Way{
		{
			Mbps:       1,
			Sent:       10,
			NotSent:    1,
			Uneven:     2,
			Seconds:    5,
			Received:   8,
			Duplicates: 4,
			Foreign:    5,
			Overlapped: true,
		},
		{Mbps: 2, Sent: 20, Seconds: 6, Received: 19, Dropped: &dropped},
	}}
	master.Delay, want.Ways[down].Delay = &grown, &grown
	got := twoway.Of(refsession.Trial{Number: 7, UpMbps: 1, DownMbps: 2}, master, far)
	if *got != want {
		t.Errorf("got  %+v\nwant %+v", *got, want)
	}
}
