// SPDX-License-Identifier: BUSL-1.1

package vlantags

import (
	"context"
	"sync"
	"time"
)

// restart is a change of the setting, over which the link may have restarted.
type restart struct {
	changes int // Link.Changes before it
	at      time.Time
}

// LinkReturns is how much longer a restart of the link that this keeper caused may keep the
// port from its network, 0 for not at all.
func (k *Keeper) LinkReturns(iface string) time.Duration {
	k.mu.Lock()
	last, changed := k.restarts[iface]
	k.mu.Unlock()
	left := linkForwards - time.Since(last.at)
	if !changed || left <= 0 {
		return 0
	}
	if now, err := k.card.Link(iface); err != nil || now.Changes == last.changes {
		return 0
	}
	return left
}

// noteChange is called when the setting is about to change, and when the link has settled.
func (k *Keeper) noteChange(iface string, before Link) {
	returning := k.LinkReturns(iface) > 0
	k.mu.Lock()
	defer k.mu.Unlock()
	changes := before.Changes
	if returning {
		changes = k.restarts[iface].changes
	}
	k.restarts[iface] = restart{changes: changes, at: time.Now()}
}

// Hold keeps the tags of the ports it is asked for until it ends, so that the steps of a run
// do not change a card's setting each.
type Hold struct {
	*Keeper

	mu   sync.Mutex
	held map[string]func()
}

// Hold begins one.
func (k *Keeper) Hold() *Hold { return &Hold{Keeper: k, held: map[string]func(){}} }

// Keep is [Keeper.Keep], whose release waits for End.
func (h *Hold) Keep(ctx context.Context, iface string) (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held[iface] == nil {
		release, err := h.Keeper.Keep(ctx, iface)
		if err != nil {
			return nil, err
		}
		h.held[iface] = release
	}
	return func() {}, nil
}

// End lets the cards take tags out again.
func (h *Hold) End() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for iface, release := range h.held {
		release()
		delete(h.held, iface)
	}
}
