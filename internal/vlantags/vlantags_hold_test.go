// SPDX-License-Identifier: BUSL-1.1

package vlantags_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

func TestTheStepsOfARunChangeTheCardOnce(t *testing.T) {
	card := &fakeCard{strips: true, address: "02:00:00:00:00:01"}
	changes := 0
	card.onChange = func() { changes++ }
	hold := vlantags.NewWith(dataDir(t), securedir.Options{}, card).Hold()
	for range 3 {
		release, err := hold.Keep(t.Context(), port)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if card.strips || changes != 1 {
		t.Errorf("between two steps: strips %v after %d changes", card.strips, changes)
	}
	hold.End()
	hold.End()
	if !card.strips || changes != 2 {
		t.Errorf("after the run: strips %v after %d changes", card.strips, changes)
	}
}

// keptProgram counts how often it was taken off.
type keptProgram struct{ released int }

func (*keptProgram) Handle() unsafe.Pointer { return nil }
func (p *keptProgram) Release()             { p.released++ }

func TestOneProgramServesTheStepsOfARun(t *testing.T) {
	keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, &fakeCard{})
	var loaded []*keptProgram
	load := func() modtypes.KeptProgram {
		loaded = append(loaded, &keptProgram{})
		return loaded[len(loaded)-1]
	}
	if keeper.Program(port, load) != nil || len(loaded) != 0 {
		t.Error("a test without a run got a program that nobody takes off")
	}
	hold := keeper.Hold()
	hold.DropProgram(port)
	first := hold.Program(port, load)
	if first == nil || hold.Program(port, load) != first || len(loaded) != 1 {
		t.Fatalf("two steps, %d programs", len(loaded))
	}
	hold.DropProgram(port)
	hold.DropProgram(port)
	if loaded[0].released != 1 {
		t.Errorf("released %d times before the TCP test, want once", loaded[0].released)
	}
	if hold.Program(port, load) == first || len(loaded) != 2 {
		t.Fatalf("the step after it: %d programs, want a second", len(loaded))
	}
	hold.End()
	hold.End()
	if loaded[0].released != 1 || loaded[1].released != 1 {
		t.Errorf("released %d and %d times after the run, want once each", loaded[0].released, loaded[1].released)
	}
}

// The next run waits for a link that the end of this one restarted.
func TestTheEndOfARunMayRestartTheLink(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		card := &fakeCard{restarts: 3 * time.Second, link: vlantags.Link{Up: true}}
		keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, card)
		hold := keeper.Hold()
		hold.Program(port, func() modtypes.KeptProgram { return restartingProgram{card} })
		hold.End()
		if keeper.LinkReturns(port) == 0 {
			t.Error("the restart was not noted")
		}
	})
}

type restartingProgram struct{ card *fakeCard }

func (restartingProgram) Handle() unsafe.Pointer { return nil }
func (p restartingProgram) Release()             { _ = p.card.SetStrips(port, false) }

func TestLinkReturnsAfterAChangeThatRestartedIt(t *testing.T) {
	for name, tc := range map[string]struct {
		restarts time.Duration
		returns  bool
	}{
		"the link restarts": {3 * time.Second, true}, "the link stays up": {0, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			card := &fakeCard{
				strips: true, address: "02:00:00:00:00:01", restarts: tc.restarts, link: vlantags.Link{Up: true},
			}
			keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, card)
			want := func(when string, returns bool) {
				t.Helper()
				if left := keeper.LinkReturns(port); (left > 0) != returns {
					t.Errorf("%s, %s: %v left", name, when, left)
				}
			}
			want("before", false)
			release, err := keeper.Keep(t.Context(), port)
			if err != nil {
				t.Fatal(err)
			}
			want("after the change", tc.returns)
			time.Sleep(41 * time.Second)
			want("a switch later", false)
			release()
			want("restored", tc.returns)

			// The next run begins while the link is down from that.
			if _, err = keeper.Keep(t.Context(), port); err != nil {
				t.Fatal(err)
			}
			if link, _ := card.Link(port); !link.Up {
				t.Errorf("%s: the keeper took a link that was down for one that is ready", name)
			}
			want("in the next run", tc.returns)
		})
	}
}

// Only a restart that Stem caused is waited for. "Did not come back" is said of nothing else.
func TestWhichLinkIsWaitedFor(t *testing.T) {
	const second = time.Second
	for name, tc := range map[string]struct {
		down     bool          // before the change
		restarts time.Duration // over the change, 0 for not at all
		pause    time.Duration // before somebody asks
		falls    bool          // and does not return, at the end of that
		took     time.Duration
		want     error
		returns  bool // the network may still be on its way
	}{
		"the link comes back":           {restarts: 3 * second, took: 3250 * time.Millisecond, returns: true},
		"it came back meanwhile":        {restarts: 3 * second, pause: 5 * second, took: 250 * time.Millisecond, returns: true},
		"it came back long ago":         {restarts: 3 * second, pause: time.Hour, took: 250 * time.Millisecond},
		"it does not come back":         {restarts: time.Hour, took: 10 * second, want: vlantags.ErrLinkDropped, returns: true},
		"it came back, then fell":       {restarts: 3 * second, pause: time.Minute, falls: true},
		"no restart":                    {pause: second},
		"no restart, then it fell":      {pause: second, falls: true},
		"it was down before the change": {down: true, restarts: time.Hour},
	} {
		synctest.Test(t, func(t *testing.T) {
			card := &fakeCard{
				restarts: tc.restarts, link: vlantags.Link{Up: !tc.down}, upAt: time.Now().Add(time.Hour),
			}
			keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, card)
			keeper.Restart(port, func() { _ = card.SetStrips(port, false) })
			time.Sleep(tc.pause)
			if tc.falls {
				_, _ = card.Link(port)
				card.upAt, card.link = time.Now().Add(time.Hour), vlantags.Link{Changes: card.link.Changes + 1}
			}
			start, waits := time.Now(), 0
			err := keeper.WaitForLink(t.Context(), port, func() { waits++ })
			if took := time.Since(start); !errors.Is(err, tc.want) || took != tc.took {
				t.Errorf("%s: error %v after %v, want %v after %v", name, err, took, tc.want, tc.took)
			}
			if must := tc.took > second; (waits == 1) != must {
				t.Errorf("%s: %d waits told", name, waits)
			}
			if left := keeper.LinkReturns(port); (left > 0) != tc.returns {
				t.Errorf("%s: the network may take %v", name, left)
			}
		})
	}
}

// A link that falls while a switch may still hold the port has fallen for another reason.
func TestALinkThatFallsAgainIsNotWaitedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		card := &fakeCard{restarts: time.Second, link: vlantags.Link{Up: true}}
		keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, card)
		keeper.Restart(port, func() { _ = card.SetStrips(port, false) })
		if err := keeper.WaitForLink(t.Context(), port, nil); err != nil {
			t.Fatal(err)
		}
		card.upAt, card.link = time.Now().Add(time.Hour), vlantags.Link{Changes: card.link.Changes + 1}
		start := time.Now()
		if err := keeper.WaitForLink(t.Context(), port, nil); err != nil || time.Since(start) != 0 {
			t.Errorf("error %v after %v", err, time.Since(start))
		}
		if left := keeper.LinkReturns(port); left != 0 {
			t.Errorf("%v left", left)
		}
	})
}

func TestTheWaitForTheLinkEndsWithTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		card := &fakeCard{restarts: 5 * time.Second, link: vlantags.Link{Up: true}}
		keeper := vlantags.NewWith(dataDir(t), securedir.Options{}, card)
		keeper.Restart(port, func() { _ = card.SetStrips(port, false) })
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := keeper.WaitForLink(ctx, port, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error %v", err)
		}
		// The next run waits for the rest.
		start := time.Now()
		if err := keeper.WaitForLink(t.Context(), port, nil); err != nil || time.Since(start) != 4250*time.Millisecond {
			t.Errorf("error %v after %v", err, time.Since(start))
		}
	})
}
