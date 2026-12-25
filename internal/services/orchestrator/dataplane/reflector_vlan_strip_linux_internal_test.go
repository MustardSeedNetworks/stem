//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/reflector/config"
	reflectordp "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// stubbornCard takes VLAN tags out of the frames and does not let itself be stopped.
type stubbornCard struct{}

func (stubbornCard) Virtual(string) (bool, error) { return false, nil }
func (stubbornCard) Strips(string) (bool, error)  { return true, nil }
func (stubbornCard) SetStrips(string, bool) error { return errors.New("operation not supported") }
func (stubbornCard) Link(string) (vlantags.Link, error) {
	return vlantags.Link{Up: true}, nil
}
func (stubbornCard) StripsServiceTags(string) (bool, error) { return false, nil }
func (stubbornCard) Address(string) (string, error)         { return reflectorMAC, nil }

// takenForReal is a virtual interface that the keeper takes for a card.
type takenForReal struct{ vlantags.Card }

func (takenForReal) Virtual(string) (bool, error)           { return false, nil }
func (takenForReal) StripsServiceTags(string) (bool, error) { return false, nil }

func strips(t *testing.T) bool {
	t.Helper()
	on, err := vlantags.SystemCard().Strips(vethReflector)
	if err != nil {
		t.Fatal(err)
	}
	return on
}

// The card's tag stripping is off only while an XDP program answers its frames: AF_PACKET
// gets the tags either way (D-STEM-176). A veth pair strips nothing itself, so this proves
// the setting, not what a physical card does with it.
func TestReflectorStopsTheCardTakingTagsOut(t *testing.T) {
	requireRoot(t)
	for name, tc := range map[string]struct {
		xdp, strips bool
	}{"AF_PACKET": {false, true}, "XDP": {true, false}} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			if !strips(t) {
				t.Fatal("the veth end does not strip tags to begin with, so nothing is shown")
			}
			keeper := vlantags.NewWith(t.TempDir(), securedir.Options{}, takenForReal{vlantags.SystemCard()})
			reflector := startReflectorKeepingTags(t, tc.xdp, keeper)
			if attached := xdpAttached(t, vethReflector); attached != tc.xdp {
				t.Fatalf("XDP program attached: %v, want %v", attached, tc.xdp)
			}
			if got := strips(t); got != tc.strips {
				t.Errorf("while it runs the card strips tags: %v, want %v", got, tc.strips)
			}
			reflector.Stop()
			if !strips(t) {
				t.Error("the card's setting was not restored")
			}
		})
	}
}

// deadLinkCard loses its link over the change for good.
type deadLinkCard struct {
	stubbornCard

	changed chan struct{}
	strips  *atomic.Bool
}

func (c deadLinkCard) Strips(string) (bool, error) { return c.strips.Load(), nil }
func (c deadLinkCard) SetStrips(_ string, strips bool) error {
	if c.strips.Swap(strips) && !strips {
		close(c.changed)
	}
	return nil
}

func (c deadLinkCard) Link(string) (vlantags.Link, error) {
	if c.strips.Load() {
		return vlantags.Link{Up: true}, nil
	}
	return vlantags.Link{Changes: 1}, nil
}

// The wait for a card's link takes up to 10 s. The status page and a stop must not take
// part in it.
func TestNobodyWaitsForTheCardsLink(t *testing.T) {
	requireRoot(t)
	addVethPair(t, 1)
	card := deadLinkCard{changed: make(chan struct{}), strips: &atomic.Bool{}}
	card.strips.Store(true)
	reflector, err := reflectordp.New(&config.Config{
		Interface: vethReflector, SignatureFilter: "all",
		Filtering:  config.FilterConfig{Port: reflectorPort},
		Reflection: config.ReflectConfig{Mode: "all"},
		Tags:       vlantags.NewWith(t.TempDir(), securedir.Options{}, card),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reflector.Close)
	started := make(chan error, 1)
	go func() { started <- reflector.Start() }()
	<-card.changed

	const soon = 2 * time.Second
	begin := time.Now()
	reflector.GetStats()
	reflector.PacketPath()
	if took := time.Since(begin); took > soon {
		t.Errorf("the status took %v", took)
	}
	reflector.Stop()
	if err = <-started; err == nil {
		t.Error("the start that was stopped reports no error")
	}
	if took := time.Since(begin); took > soon {
		t.Errorf("the stop took %v", took)
	}
	if !card.strips.Load() || reflector.IsRunning() {
		t.Errorf("after the stop: strips %v, running %v", card.strips.Load(), reflector.IsRunning())
	}
}

// Neither a card that refuses nor a missing keeper may cost the answers their tags.
func TestReflectorUsesAFPacketWhereTheCardKeepsTakingTagsOut(t *testing.T) {
	requireRoot(t)
	for name, keeper := range map[string]*vlantags.Keeper{
		"the card refuses":         vlantags.NewWith(t.TempDir(), securedir.Options{}, stubbornCard{}),
		"nothing changes the card": nil,
	} {
		t.Run(name, func(t *testing.T) {
			addVethPair(t, 1)
			reflector := startReflectorKeepingTags(t, true, keeper)
			path, _ := reflector.PacketPath()
			if path.Path != packetpath.PathAFPacket || path.FallbackReason == nil ||
				*path.FallbackReason != packetpath.ReasonVLANStripping {
				t.Errorf("path %+v, want AF_PACKET for the tags", path)
			}
			answers, _ := openPacketSocket(t, vethMaster)
			if got := answeredTag(t, vethMaster, "8100a064", answers); got != "8100a064" {
				t.Errorf("the answer has tag %q", got)
			}
		})
	}
}
