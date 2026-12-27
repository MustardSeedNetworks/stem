// SPDX-License-Identifier: BUSL-1.1

package linkspeed_test

import (
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

func TestAnEntryLowersASpeedButNeverRaisesIt(t *testing.T) {
	reported := func(mbps float64) linkspeed.Speed {
		return linkspeed.Speed{Mbps: mbps, Source: linkspeed.Reported}
	}
	entered := func(mbps, port float64) linkspeed.Speed {
		return linkspeed.Speed{Mbps: mbps, Source: linkspeed.Entered, PortMbps: port}
	}
	for _, tc := range []struct {
		name     string
		reported float64
		entry    linkspeed.Entry
		want     linkspeed.Speed
	}{
		{"nobody knows", 0, linkspeed.Entry{}, linkspeed.Speed{}},
		{"the driver says", 1000, linkspeed.Entry{}, reported(1000)},
		{"the operator says", 0, linkspeed.Entry{Mbps: 2500}, entered(2500, 0)},
		{"a path slower than the link", 10000, linkspeed.Entry{Mbps: 1000, Reported: 10000}, entered(1000, 10000)},
		{"an entry above the link", 1000, linkspeed.Entry{Mbps: 10000, Reported: 1000}, reported(1000)},
		{"the driver says more later", 10000, linkspeed.Entry{Mbps: 1000}, reported(10000)},
		{"the driver says less later", 100, linkspeed.Entry{Mbps: 1000}, reported(100)},
		{"the link becomes faster", 10000, linkspeed.Entry{Mbps: 500, Reported: 1000}, reported(10000)},
		{"the driver stops saying after a lower entry", 0, linkspeed.Entry{Mbps: 500, Reported: 1000}, linkspeed.Speed{}},
	} {
		if got := linkspeed.Of(linkspeed.Link{Mbps: tc.reported}, tc.entry); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
		down := linkspeed.Link{Mbps: tc.reported, Down: true}
		if got := linkspeed.Of(down, tc.entry); got != (linkspeed.Speed{}) {
			t.Errorf("%s, and the link is down: %+v", tc.name, got)
		}
	}
}

// An entry is about one card: another one that comes up under the same name starts
// afresh, whether its driver says how fast it is or not.
func TestAnEntryEndsWithItsCard(t *testing.T) {
	const old, other = "02:00:00:00:00:01", "02:00:00:00:00:02"
	for _, mbps := range []float64{0, 1000} {
		entry := linkspeed.Entry{Mbps: 100, Reported: mbps, Card: old}
		if got := linkspeed.Of(linkspeed.Link{Mbps: mbps, Card: old}, entry); got.Mbps != 100 {
			t.Errorf("the same card, reported at %g: %+v", mbps, got)
		}
		got := linkspeed.Of(linkspeed.Link{Mbps: mbps, Card: other}, entry)
		if got.Mbps != mbps || got.Source == linkspeed.Entered {
			t.Errorf("another card, reported at %g: %+v", mbps, got)
		}
	}
}

// Half of a half duplex port's speed counts, and the port still reports all of it.
func TestALowerEntryShowsWhatThePortReports(t *testing.T) {
	link := linkspeed.Link{Mbps: 50, Limit: linkspeed.HalfDuplex}
	if got := linkspeed.Of(link, linkspeed.Entry{Mbps: 10, Reported: 50}); got.Mbps != 10 || got.PortMbps != 100 {
		t.Errorf("%+v, want 10 Mbps on a port of 100", got)
	}
}

func newStore(t *testing.T) (*linkspeed.Store, string) {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return linkspeed.NewStore(dir, trust), dir
}

func TestEnteredSpeedsAreKeptByInterface(t *testing.T) {
	store, _ := newStore(t)
	for iface, mbps := range map[string]float64{"eth0": 1000, "eth1": 25000} {
		if err := store.Enter(iface, linkspeed.Entry{Mbps: mbps}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Enter("eth0", linkspeed.Entry{}); err != nil {
		t.Fatal(err)
	}
	all, err := store.All()
	if err != nil || len(all) != 1 || all["eth1"].Mbps != 25000 {
		t.Errorf("speeds = %v, %v; want eth1 alone", all, err)
	}
	for _, mbps := range []float64{-1, 0.5, 800_001, math.NaN(), math.Inf(1)} {
		if err = store.Enter("eth1", linkspeed.Entry{Mbps: mbps}); !errors.Is(err, linkspeed.ErrOutOfRange) {
			t.Errorf("%g Mbps: %v, want it refused", mbps, err)
		}
	}
}

// An entry stands for a path slower than the link, so a file that cannot be read is no
// empty one. Entering a speed starts a new file.
func TestARefusedFileIsReplacedByAnEntry(t *testing.T) {
	files := storedfiletest.Refused(t, []byte(`{"format":1,"speeds":{"eth0":{"mbps":50}}}`))
	files["no such speed"] = []byte(`{"format":1,"speeds":{"eth0":{"mbps":-5}}}`)
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			store, dir := newStore(t)
			path := filepath.Join(dir, linkspeed.FileName)
			storedfiletest.Put(t, path, content)
			if all, err := store.All(); !storedfile.Refused(err) {
				t.Errorf("read as %v, %v", all, err)
			}
			storedfiletest.Unchanged(t, path, content)
			if err := store.Enter("eth1", linkspeed.Entry{Mbps: 100}); err != nil {
				t.Fatal(err)
			}
			storedfiletest.SetAside(t, path, content)
			if all, err := store.All(); err != nil || len(all) != 1 || all["eth1"].Mbps != 100 {
				t.Errorf("after an entry: %v, %v", all, err)
			}
		})
	}
}

// What a frame takes on the wire counts its VLAN tags.
func TestTagsLeaveLessForTheFrames(t *testing.T) {
	speed := linkspeed.Speed{Mbps: 1000}
	if got := speed.MbpsFor(64); got != 1000 {
		t.Errorf("without a tag: %g Mbps", got)
	}
	speed.TagBytes = 4
	for frame, want := range map[float64]float64{64: 1000 * 84.0 / 88, 1518: 1000 * 1538.0 / 1542} {
		if got := speed.MbpsFor(frame); math.Abs(got-want) > 1e-9 {
			t.Errorf("%g-byte frames with a tag: %g Mbps, want %g", frame, got, want)
		}
	}
}
