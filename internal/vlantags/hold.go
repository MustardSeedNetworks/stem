// SPDX-License-Identifier: BUSL-1.1

package vlantags

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// restart is one of the link that Stem caused itself.
type restart struct {
	back    bool // the link has come up since
	changes int  // Link.Changes when it did, and until then when it went down
	at      time.Time
}

// Restart runs change, which may restart the port's link, and notes it if it did. The drivers
// take the link down before they return.
func (k *Keeper) Restart(iface string, change func()) {
	before, err := k.card.Link(iface)
	change()
	if err != nil {
		return
	}
	// Down for another reason, it has nothing to come back to.
	if !before.Up && !k.awaited(iface) {
		return
	}
	now, err := k.card.Link(iface)
	if err != nil || now.Changes == before.Changes {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.restarts[iface] = restart{changes: now.Changes, at: time.Now()}
}

// awaited reports whether the link is still to come back from a restart.
func (k *Keeper) awaited(iface string) bool {
	last, noted := k.lastRestart(iface)
	return noted && !last.back
}

func (k *Keeper) lastRestart(iface string) (restart, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	last, noted := k.restarts[iface]
	return last, noted
}

// WaitForLink waits until the port's link is back from a restart that Stem caused, and calls
// waits first if it has to. A link that is down for another reason is not waited for.
func (k *Keeper) WaitForLink(ctx context.Context, iface string, waits func()) error {
	last, noted := k.lastRestart(iface)
	if !noted || last.back {
		return nil
	}
	late := last.at.Add(linkReturns)
	if link, err := k.card.Link(iface); err == nil && !link.Up && waits != nil && time.Now().Before(late) {
		waits()
	}
	link, err := k.settle(ctx, iface, late, func() {})
	// It did come back, while nobody waited, and fell for another reason.
	fellAgain := errors.Is(err, ErrLinkDropped) && link.Changes != last.changes
	if err != nil && !fellAgain {
		return err // Whoever waits next finds the same restart.
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case k.restarts[iface] != last: // Restarted once more meanwhile.
	case fellAgain:
		delete(k.restarts, iface)
	default:
		back := time.Now()
		if back.After(late) {
			back = late // Nobody saw when.
		}
		k.restarts[iface] = restart{back: true, changes: link.Changes, at: back}
	}
	return nil
}

// AwaitLink waits until the port's link is up, whoever took it down, for LinkWait at most.
// Every second it tells noLink how many are left, and 0 at the end. A restart that Stem caused
// is [Keeper.WaitForLink]'s.
func (k *Keeper) AwaitLink(ctx context.Context, iface string, noLink func(secondsLeft int)) error {
	if link, err := k.card.Link(iface); err != nil || link.Up || k.awaited(iface) {
		return nil // Whether the link can be tested on is not asked here.
	}
	deadline, told := time.Now().Add(LinkWait), 0
	link, err := k.settle(ctx, iface, deadline, func() {
		if left := int(math.Ceil(time.Until(deadline).Seconds())); left > 0 && left != told {
			told = left
			noLink(left)
		}
	})
	noLink(0)
	if errors.Is(err, ErrLinkDropped) {
		return ErrNoLink
	}
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	// A switch may hold the port now as it does after a restart of Stem's.
	k.restarts[iface] = restart{back: true, changes: link.Changes, at: time.Now()}
	return nil
}

// settle waits until the link is up and has not changed for a moment, and calls each at every look.
func (k *Keeper) settle(ctx context.Context, iface string, deadline time.Time, each func()) (Link, error) {
	last, since := Link{Changes: -1}, time.Now()
	ticker := time.NewTicker(linkPoll)
	defer ticker.Stop()
	for {
		each()
		now, err := k.card.Link(iface)
		if err != nil {
			return now, err
		}
		if now != last {
			last, since = now, time.Now()
		}
		if now.Up && time.Since(since) >= linkSettled {
			return now, nil
		}
		if !now.Up && !time.Now().Before(deadline) {
			return now, ErrLinkDropped
		}
		select {
		case <-ctx.Done():
			return now, fmt.Errorf("wait for the link: %w", context.Cause(ctx))
		case <-ticker.C:
		}
	}
}

// LinkReturns is how much longer a restart of the link that Stem caused may keep the port
// from its network, 0 for not at all. A link that fell again since is not Stem's doing.
func (k *Keeper) LinkReturns(iface string) time.Duration {
	last, noted := k.lastRestart(iface)
	if !noted {
		return 0
	}
	if !last.back {
		return max(time.Until(last.at.Add(linkReturns+linkForwards)), 0)
	}
	if now, err := k.card.Link(iface); err != nil || now.Changes != last.changes {
		return 0
	}
	return max(time.Until(last.at.Add(linkForwards)), 0)
}

// Hold keeps the tags of the ports it is asked for, and the XDP program on them, until it ends,
// so that the steps of a run do not change a card each.
type Hold struct {
	*Keeper

	mu       sync.Mutex
	held     map[string]func()
	programs map[string]modtypes.KeptProgram
	ended    bool // a test that was given up may still ask
}

// Hold begins one.
func (k *Keeper) Hold() *Hold {
	return &Hold{Keeper: k, held: map[string]func(){}, programs: map[string]modtypes.KeptProgram{}}
}

// Program is nil: without a [Hold] each test brings its own.
func (k *Keeper) Program(string, func() modtypes.KeptProgram) modtypes.KeptProgram { return nil }

// DropProgram has nothing to take off.
func (k *Keeper) DropProgram(string) {}

// Program is the one that stays on the port until DropProgram or End.
func (h *Hold) Program(iface string, load func() modtypes.KeptProgram) modtypes.KeptProgram {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return nil
	}
	if h.programs[iface] == nil {
		h.programs[iface] = load()
	}
	return h.programs[iface]
}

// DropProgram takes the program off the port, over which the card may restart its link.
func (h *Hold) DropProgram(iface string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropProgram(iface)
}

func (h *Hold) dropProgram(iface string) {
	if program := h.programs[iface]; program != nil {
		h.Restart(iface, program.Release)
		delete(h.programs, iface)
	}
}

// Keep is [Keeper.Keep], whose release waits for End.
func (h *Hold) Keep(ctx context.Context, iface string) (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return h.Keeper.Keep(ctx, iface)
	}
	if h.held[iface] == nil {
		release, err := h.Keeper.Keep(ctx, iface)
		if err != nil {
			return nil, err
		}
		h.held[iface] = release
	}
	return func() {}, nil
}

// End takes the programs off and lets the cards take tags out again.
func (h *Hold) End() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ended = true
	for iface := range h.programs {
		h.dropProgram(iface)
	}
	for iface, release := range h.held {
		release()
		delete(h.held, iface)
	}
}
