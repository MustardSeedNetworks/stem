// SPDX-License-Identifier: BUSL-1.1

package twoway_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// result is what a test of 100 Mbps each way over p is kept as.
func (p *path) result(t *testing.T) *twoway.RatePair {
	t.Helper()
	test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: seconds}
	return p.test(t, test.Asked).Result(test)
}

func TestAResultSaysWhyItDidNotPass(t *testing.T) {
	each := func(d twoway.Direction, alter func(*twoway.Way)) func(*twoway.Trial) {
		return func(trial *twoway.Trial) { alter(&trial.Ways[d]) }
	}
	unknown := func(w *twoway.Way) { w.Dropped = nil }
	for name, tc := range map[string]struct {
		path    path
		verdict modtypes.Verdict
		reason  string
	}{
		"both carried":      {path{up: 100, down: 100}, modtypes.VerdictPass, ""},
		"up lost":           {path{up: 20, down: 100}, modtypes.VerdictFail, "two_way_loss_up"},
		"down lost":         {path{up: 100, down: 20}, modtypes.VerdictFail, "two_way_loss_down"},
		"nothing down":      {path{up: 100}, modtypes.VerdictFail, "two_way_nothing_down"},
		"drops not known":   {path{up: 100, down: 100, alter: each(up, unknown)}, modtypes.VerdictInconclusive, "two_way_drops_unknown_up"},
		"nor with the loss": {path{up: 100, down: 90, alter: each(down, unknown)}, modtypes.VerdictInconclusive, "two_way_drops_unknown_down"},
		"dropped here": {
			path{up: 100, down: 90, alter: each(down, func(w *twoway.Way) { *w.Dropped = w.Lost() })},
			modtypes.VerdictInconclusive, "two_way_receiver_dropped_down",
		},
		"hidden up": {
			path{up: 98, down: 100, queue: [2]float64{10}}, modtypes.VerdictFail, "two_way_slowed_up",
		},
		"too few down": {
			path{up: 100, down: 100, alter: each(down, func(w *twoway.Way) { w.Delay = nil })},
			modtypes.VerdictInconclusive, "two_way_delay_unknown_down",
		},
		"in bursts": {
			path{up: 90, down: 100, alter: each(up, func(w *twoway.Way) { w.Uneven = w.Lost() })},
			modtypes.VerdictInconclusive, "two_way_bursts_up",
		},
		"alone": {
			path{up: 100, down: 100, alter: each(down, func(w *twoway.Way) { w.Overlapped = false })},
			modtypes.VerdictInconclusive, "two_way_alone_down",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := tc.path.result(t).Judge()
			if got.Verdict != tc.verdict || string(got.Reason.Code) != tc.reason {
				t.Errorf("%s because of %q, want %s because of %q", got.Verdict, got.Reason.Code, tc.verdict, tc.reason)
			}
		})
	}
}

// The reason names what the sender managed in the trial that spoiled the result, not in the first.
func TestASenderThatFellShortIsNamedWithItsRate(t *testing.T) {
	p := path{up: 80, down: 100}
	p.alter = func(trial *twoway.Trial) {
		if w := &trial.Ways[up]; w.Mbps < 100 {
			w.NotSent, w.Sent = w.Sent/2, w.Sent/2
			w.Received = w.Sent
		}
	}
	why := p.result(t).NotFound
	if why == nil {
		t.Fatal("no reason for the missing rates")
	}
	sent, _ := why.Values["sent"].(float64)
	target, _ := why.Values["target"].(float64)
	if why.Code != "two_way_sent_less_up" || math.Abs(target-80) > 1 || math.Abs(sent-40) > 1 {
		t.Errorf("%+v, want 40 of 80 Mbps", why)
	}
}

// Loss of what a slow computer did send is at the rate it sent, and the result shows both.
func TestALossIsNamedAtTheRateThatWasSent(t *testing.T) {
	p := path{up: 40, down: 100}
	p.alter = func(trial *twoway.Trial) {
		if w := &trial.Ways[up]; w.Mbps > 60 {
			all := w.Sent
			w.Sent = uint64(framesAt(60, int(w.Seconds)))
			w.NotSent = all - w.Sent
		}
	}
	r := p.result(t)
	got := r.Judge()
	at, _ := got.Reason.Values["mbps"].(float64)
	if got.Verdict != modtypes.VerdictFail || got.Reason.Code != "two_way_loss_up" || math.Abs(at-60) > 0.1 {
		t.Errorf("%+v, want a loss at 60 Mbps", got)
	}
	if asked := r.Up.Asked; asked.Mbps != 100 || math.Abs(asked.SentMbps-60) > 0.1 || asked.NotSent == 0 {
		t.Errorf("%+v, want 60 Mbps sent of 100", asked)
	}
}

// A path that clearly lost too much at the rates entered has failed, whatever kept the search
// after it from an end. The result then says both.
func TestAFailureStaysOneWhenTheSearchAfterItHasNoEnd(t *testing.T) {
	last := 100.0
	unsteady := &path{up: 90, down: 90}
	unsteady.before = func(trial refsession.Trial) {
		if trial.DownMbps != last {
			last = trial.DownMbps
			unsteady.up *= 0.9
		} else if trial.UpMbps < unsteady.up {
			unsteady.down *= 0.9
		}
	}
	lower := func(alter func(*twoway.Way)) func(*twoway.Trial) {
		return func(trial *twoway.Trial) {
			if w := &trial.Ways[up]; w.Mbps < 100 {
				alter(w)
			}
		}
	}
	short := func(w *twoway.Way) { w.Sent, w.NotSent, w.Received = w.Sent/2, w.Sent/2, w.Sent/2 }
	unknown := func(w *twoway.Way) { w.Dropped = nil }
	for name, tc := range map[string]struct {
		path    *path
		longest time.Duration
		why     string
	}{
		"unsteady":                    {unsteady, 0, "two_way_unsteady"},
		"no time":                     {&path{up: 63, down: 100}, 46 * time.Second, "two_way_no_time"},
		"a sender falls short lower":  {&path{up: 80, down: 100, alter: lower(short)}, 0, "two_way_sent_less_up"},
		"drops not known lower":       {&path{up: 80, down: 100, alter: lower(unknown)}, 0, "two_way_drops_unknown_up"},
		"the other way in doubt":      {&path{up: 80, down: 100, alter: downUnknown}, 0, "two_way_drops_unknown_down"},
		"no time to repeat the first": {&path{up: 80, down: 100, alter: downUnknown}, 23 * time.Second, "two_way_no_time"},
	} {
		t.Run(name, func(t *testing.T) {
			test := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: seconds, Longest: tc.longest}
			out, err := twoway.Run(t.Context(), test, tc.path.run)
			if err != nil {
				t.Fatal(err)
			}
			r := out.Result(test)
			if got := r.Judge(); got.Verdict != modtypes.VerdictFail || got.Reason.Code != "two_way_loss_up" {
				t.Errorf("%+v, want a failure because of the loss up", got)
			}
			if r.NotFound == nil || string(r.NotFound.Code) != tc.why || r.Up.Held != nil {
				t.Errorf("the rates are missing because of %+v, want %q", r.NotFound, tc.why)
			}
		})
	}
}

func downUnknown(trial *twoway.Trial) { trial.Ways[down].Dropped = nil }

// A loss that a computer may have caused is above the limit too, and is no failure.
func TestADoubtAtTheRatesEnteredHasNoVerdict(t *testing.T) {
	p := path{up: 100, down: 90}
	p.alter = func(trial *twoway.Trial) { *trial.Ways[down].Dropped = trial.Ways[down].Lost() }
	r := p.result(t)
	if got := r.Judge(); got.Verdict != modtypes.VerdictInconclusive || r.Down.Asked.LossPct <= r.Down.MaxLossPct ||
		r.Down.Loss != modtypes.Unjudged(modtypes.ComputerBehind) || r.Up.Loss.State != modtypes.Met {
		t.Errorf("%+v of %+v, want no verdict, though up held", got, r)
	}
	got := (&twoway.RatePair{}).Judge()
	if got.Verdict == modtypes.VerdictPass || got.Verdict == modtypes.VerdictFail {
		t.Errorf("a result with nothing in it is judged %+v", got)
	}
}

// "Not known" is null for whoever reads the record, and never 0.
func TestDropsThatNobodyKnowsAreKeptAsNull(t *testing.T) {
	p := path{up: 100, down: 100, alter: func(trial *twoway.Trial) { trial.Ways[up].Dropped = nil }}
	kept, err := json.Marshal(p.result(t))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(kept); strings.Count(text, `"receiverDropped":null`) != 1 ||
		strings.Count(text, `"receiverDropped":0`) != 1 || strings.Contains(text, `"held"`) {
		t.Errorf("%s, want null up, 0 down, and no rates that held", text)
	}
}

// A measurement of a link that became slower meanwhile is held against nothing.
func TestAResultWhoseMarksWereTakenDoesNotFail(t *testing.T) {
	for _, p := range []path{{up: 20, down: 100}, {down: 100}, {up: 100, down: 100}, {up: 98, down: 98, queue: [2]float64{10, 10}}} {
		r := p.result(t)
		if r.Up.Nothing != (p.up == 0) {
			t.Fatalf("%v up: Nothing is %t", p.up, r.Up.Nothing)
		}
		modtypes.TakeMarks(r, modtypes.LinkSlower)
		if got := r.Judge(); got.Verdict == modtypes.VerdictPass || got.Verdict == modtypes.VerdictFail {
			t.Errorf("%v up and %v down: %+v, want neither a pass nor a failure", p.up, p.down, got)
		}
	}
}

func TestTheMarkSaysWhyALossWasNotJudged(t *testing.T) {
	for want, alter := range map[modtypes.MarkReason]func(*twoway.Way){
		modtypes.Unmeasured:     func(w *twoway.Way) { w.Dropped = nil },
		modtypes.SentTooLittle:  func(w *twoway.Way) { w.Sent, w.NotSent, w.Received = w.Sent/2, w.Sent/2, w.Sent/2 },
		modtypes.ComputerBehind: func(w *twoway.Way) { w.Received, *w.Dropped = w.Sent/2, w.Sent },
	} {
		p := path{up: 100, down: 100, alter: func(trial *twoway.Trial) { alter(&trial.Ways[up]) }}
		if r := p.result(t); r.Up.Loss != modtypes.Unjudged(want) || r.Down.Loss.State != modtypes.Met {
			t.Errorf("%+v up and %+v down, want up not judged because of %s", r.Up.Loss, r.Down.Loss, want)
		}
	}
}
