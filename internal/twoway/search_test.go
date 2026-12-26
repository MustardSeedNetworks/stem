// SPDX-License-Identifier: BUSL-1.1

package twoway_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

const (
	frameSize = 1518
	seconds   = 10
	up, down  = twoway.Up, twoway.Down
)

// path is a made-up one. What does not fit is lost.
type path struct {
	up, down float64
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

func framesAt(mbps float64) float64 { return mbps * 1e6 / 8 / frameSize * seconds }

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
	trial := &twoway.Trial{Number: asked.Number}
	for d := range trial.Ways {
		trial.Ways[d] = twoway.Way{
			Mbps: rates[d], Sent: uint64(framesAt(rates[d])), Seconds: seconds,
			Received: uint64(framesAt(arrives[d]) * (1 - p.loses[d])), Dropped: new(uint64), Overlapped: true,
		}
	}
	if p.alter != nil {
		p.alter(trial)
	}
	return trial, nil
}

func (p *path) test(t *testing.T, asked [2]twoway.Asked) *twoway.Outcome {
	t.Helper()
	out, err := twoway.Run(t.Context(), twoway.Test{Asked: asked, FrameSize: frameSize, Seconds: seconds}, p.run)
	if err != nil {
		t.Fatal(err)
	}
	if out.Trials != len(p.trials) {
		t.Errorf("it counts %d trials of %d", out.Trials, len(p.trials))
	}
	for i, trial := range p.trials {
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
		"both at once":              {path{up: 100, down: 20}, rates(100, 20), 100, 20, 1},
		"up is slower":              {path{up: 20, down: 100}, rates(100, 100), 20, 100, 4},
		"down is slower":            {path{up: 100, down: 20}, rates(100, 100), 100, 20, 4},
		"both are slower":           {path{up: 63.7, down: 7.31}, rates(1000, 500), 63.7, 7.31, 8},
		"just too much":             {path{up: 99.95, down: 100}, rates(100, 100), 99.9, 100, 3},
		"loses at every rate":       {path{up: 100, down: 100, loses: [2]float64{0.01}}, rates(100, 100), 0, 0, 30},
		"loses as much as it may":   {path{up: 90, down: 50, loses: [2]float64{0.01, 0}}, [2]twoway.Asked{{100, 1.5}, {50, 0}}, 90.4, 50, 14},
		"loses down, not too much":  {path{up: 90, down: 50, loses: [2]float64{0, 0.004}}, [2]twoway.Asked{{90, 0}, {50, 0.5}}, 90, 50, 1},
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
		"measured without the other":     {func(w *twoway.Way) { w.Overlapped = false }, 0, twoway.NotTogether},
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
	if out := p.test(t, rates(100, 100)); !out.Passed() || out.Trials != 1+twoway.Repeats {
		t.Errorf("%+v, want a pass in the last repeat", out)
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
		w.Sent = uint64(framesAt(most))
		w.NotSent = uint64(framesAt(w.Mbps)) - w.Sent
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

// A search never outlives its session.
func TestASearchKeepsToTheTimeOfItsSession(t *testing.T) {
	for name, tc := range map[string]struct {
		seconds, trials int
		longest         time.Duration
	}{
		"all its trials":     {10, twoway.MaxTrials, time.Hour},
		"fewer long ones":    {120, 25, time.Hour},
		"none, not even one": {3600, 0, time.Hour},
		"no repeats":         {10, 0, time.Minute},
	} {
		test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: tc.seconds}
		needs := test.Within(tc.longest)
		if (needs == 0) != (tc.trials == 0) || needs > tc.longest {
			t.Errorf("%s: it needs %v of %v", name, needs, tc.longest)
		}
		if needs == 0 {
			continue
		}
		if test.Trials != tc.trials {
			t.Errorf("%s: %d trials, want %d", name, test.Trials, tc.trials)
		}
		p := path{up: 100, down: 100, alter: func(trial *twoway.Trial) { trial.Ways[up].Dropped = nil }}
		p.loses = [2]float64{}
		if out, err := twoway.Run(t.Context(), test, p.run); err != nil || out.Trials > test.Trials {
			t.Errorf("%s: %+v, %v; want no more than %d trials", name, out, err, test.Trials)
		}
	}
	few := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: seconds, Trials: 2}
	p := path{up: 63, down: 100}
	if out, err := twoway.Run(t.Context(), few, p.run); err != nil || out.Doubt != twoway.NotEnoughTime ||
		out.Trials != few.Trials {
		t.Errorf("%+v, %v; want %q after two trials", out, err, twoway.NotEnoughTime)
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
	dropped := uint64(3)
	master := refsession.TrialCounts{Sent: 10, NotSent: 1, Uneven: 2, Seconds: 5, Received: 19, Dropped: &dropped}
	far := refsession.TrialCounts{Sent: 20, Seconds: 6, Received: 8, Duplicates: 4, Foreign: 5, Overlapped: true}
	got := twoway.Of(refsession.Trial{Number: 7, UpMbps: 1, DownMbps: 2}, master, far)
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
	if *got != want {
		t.Errorf("got  %+v\nwant %+v", *got, want)
	}
}
