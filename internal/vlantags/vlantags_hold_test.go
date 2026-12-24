// SPDX-License-Identifier: BUSL-1.1

package vlantags_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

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
