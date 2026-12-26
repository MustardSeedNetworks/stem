// SPDX-License-Identifier: BUSL-1.1

package twoway_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// result is what a test of 100 Mbps each way over p is kept as.
func (p *path) result(t *testing.T) *twoway.Result {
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
	got := p.result(t).Judge()
	sent, _ := got.Reason.Values["sent"].(float64)
	target, _ := got.Reason.Values["target"].(float64)
	if got.Reason.Code != "two_way_sent_less_up" || math.Abs(target-80) > 1 || math.Abs(sent-40) > 1 {
		t.Errorf("%+v, want 40 of 80 Mbps", got.Reason)
	}
}

// Loss of what a slow computer did send is at the rate it sent, and the result shows both.
func TestALossIsNamedAtTheRateThatWasSent(t *testing.T) {
	p := path{up: 40, down: 100}
	p.alter = func(trial *twoway.Trial) {
		if w := &trial.Ways[up]; w.Mbps > 60 {
			all := w.Sent
			w.Sent = uint64(framesAt(60))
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

func TestATestWithoutTimeOrRestHasNoVerdict(t *testing.T) {
	few := twoway.Test{Asked: rates(100, 100), FrameSize: frameSize, Seconds: seconds, Trials: 2}
	p := path{up: 63, down: 100}
	out, err := twoway.Run(t.Context(), few, p.run)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Result(few).
		Judge(); got.Verdict != modtypes.VerdictInconclusive ||
		!got.Reason.Is(i18n.TwoWayNoTime) {
		t.Errorf("%+v, want %s", got, i18n.TwoWayNoTime)
	}
	last := 100.0
	p = path{up: 90, down: 90}
	p.alter = func(trial *twoway.Trial) {
		if now := trial.Ways[down].Mbps; now != last {
			last, p.down = now, p.down*0.99
			trial.Ways[up].Received = 0
		}
	}
	if got := p.result(t).Judge(); got.Verdict != modtypes.VerdictInconclusive || !got.Reason.Is(i18n.TwoWayUnsteady) {
		t.Errorf("%+v, want %s", got, i18n.TwoWayUnsteady)
	}
	if got := (&twoway.Result{}).Judge(); got.Verdict == modtypes.VerdictPass || got.Verdict == modtypes.VerdictFail {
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
