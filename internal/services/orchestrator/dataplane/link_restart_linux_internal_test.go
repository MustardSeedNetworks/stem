//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// restartingCard takes the test master's link down over one of the changes that it is told
// of, as igb does when an XDP program comes or goes.
type restartingCard struct {
	*vlantags.Keeper

	t       *testing.T
	changes int
	falls   int           // the change over which the link goes down, counted from 1
	returns time.Duration // 0 for never
	quietly bool          // the link falls beside the changes, not over one
	slower  error         // what the wait finds once the link is back
}

func (c *restartingCard) WaitForLink(ctx context.Context, port string, waits func()) error {
	if err := c.Keeper.WaitForLink(ctx, port, waits); err != nil || c.changes < c.falls {
		return err
	}
	return c.slower
}

func (c *restartingCard) Restart(port string, change func()) {
	c.changes++
	fall := func() {
		if c.changes != c.falls {
			return
		}
		ip(c.t, "link", "set", vethReflector, "down")
		if c.returns > 0 {
			time.AfterFunc(c.returns, func() { ip(c.t, "link", "set", vethReflector, "up") })
		}
	}
	if c.quietly {
		c.Keeper.Restart(port, change)
		fall()
		return
	}
	c.Keeper.Restart(port, func() {
		change()
		fall()
	})
}

// A test opens its packet path in two steps: it takes the settings, and it opens the path.
const (
	takesSettings = iota + 1
	opensPath
	nextTakesSettings
)

// The peer's hardware address is known all along here, so only the wait keeps the frames
// from going out on a dead link and reading as loss.
func TestNoFrameIsSentWhileStemRestartsTheLink(t *testing.T) {
	requireRoot(t)
	for name, falls := range map[string]int{"as the path opens": opensPath, "before the test": takesSettings} {
		t.Run(name, func(t *testing.T) {
			master, _ := newReflectedLink(t, 1, false)
			card := &restartingCard{
				Keeper: vlantags.New(t.TempDir(), securedir.Options{}), t: t, falls: falls, returns: 2 * time.Second,
			}
			cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
			cfg.VLAN.Card = card
			start := time.Now()
			if err := master.Configure(&cfg); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took < card.returns {
				t.Errorf("ready after %v, before the link was back", took)
			}
			r, err := master.RunProbeTest(&ProbeConfig{FrameSize: 128, Count: 5, IntervalMs: 10})
			if err != nil {
				t.Fatal(err)
			}
			if r.FramesSent != 5 || r.FramesReceived != 5 {
				t.Errorf("sent %d, received %d, want 5 of 5", r.FramesSent, r.FramesReceived)
			}
			// The next execution of the run does not wait again.
			start = time.Now()
			if err = master.Configure(&cfg); err != nil || time.Since(start) > time.Second {
				t.Errorf("the next one: %v after %v", err, time.Since(start))
			}
			master.Close()
			ip(t, "link", "del", vethMaster)
		})
	}
}

func TestALinkThatStaysDownIsNoSilentPeer(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	card := &restartingCard{Keeper: vlantags.New(t.TempDir(), securedir.Options{}), t: t, falls: opensPath}
	cfg.VLAN.Card = card
	if err := master.Configure(&cfg); !errors.Is(err, vlantags.ErrLinkDropped) {
		t.Errorf("error %v, want %v", err, vlantags.ErrLinkDropped)
	}
}

// The link may come back slower than what the test paces against.
func TestNothingIsSentIfTheLinkIsNotAsItWas(t *testing.T) {
	requireRoot(t)
	master, reflector := newReflectedLink(t, 1, false)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	slower := errors.New("the link is slower")
	cfg.VLAN.Card = &restartingCard{
		Keeper: vlantags.New(t.TempDir(), securedir.Options{}), t: t, falls: opensPath, returns: time.Second,
		slower: slower,
	}
	if err := master.Configure(&cfg); !errors.Is(err, slower) {
		t.Errorf("error %v, want %v", err, slower)
	}
	if got := reflector.GetStats().PacketsReflected; got != 0 {
		t.Errorf("the reflector answered %d frames", got)
	}
}

// Somebody pulled the cable.
func TestALinkThatFallsByItselfIsNotWaitedFor(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	cfg.VLAN.Card = &restartingCard{
		Keeper: vlantags.New(t.TempDir(), securedir.Options{}), t: t, falls: nextTakesSettings, quietly: true,
	}
	if err := master.Configure(&cfg); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := master.Configure(&cfg); errors.Is(err, vlantags.ErrLinkDropped) || time.Since(start) > 5*time.Second {
		t.Errorf("error %v after %v", err, time.Since(start))
	}
}

func TestAClosedContextIsNotSetUpAgain(t *testing.T) {
	master, err := NewContext("lo")
	if err != nil {
		t.Fatal(err)
	}
	master.Close()
	if err = master.Configure(&Config{Interface: "lo"}); err == nil {
		t.Error("a closed context was set up")
	}
}
