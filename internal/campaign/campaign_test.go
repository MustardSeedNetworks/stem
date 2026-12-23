// SPDX-License-Identifier: BUSL-1.1

package campaign_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func open(t *testing.T, dir string) (*campaign.Store, error) {
	t.Helper()
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	return campaign.Open(filepath.Join(dir, campaign.DirName), trust)
}

func sample(id string, startAt time.Time, states ...campaign.State) campaign.Campaign {
	c := campaign.Campaign{
		ID: id, Status: campaign.Running, StartAt: startAt, StartedAt: startAt, DeviceCount: len(states),
		Tests: json.RawMessage(`[{"testType":"udp_probe"}]`),
	}
	for i, state := range states {
		d := campaign.Device{
			DeviceID: strconv.Itoa(i), Address: "192.0.2.1", Identity: campaign.AddressOnly, State: state,
		}
		switch state {
		case campaign.Tested:
			d.Verdict, d.RunID = modtypes.VerdictPass, "stem-0a-1"
		case campaign.NoAnswer, campaign.Failed:
			d.Verdict = modtypes.VerdictError
		case campaign.Waiting, campaign.Probing, campaign.Testing, campaign.Stopped, campaign.NotRun:
		}
		c.Devices = append(c.Devices, d)
	}
	return c
}

func TestWhatACampaignComesTo(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		before []campaign.State
		after  []campaign.State
		want   modtypes.Verdict
	}{
		"all passed": {
			[]campaign.State{campaign.Tested, campaign.Tested},
			[]campaign.State{campaign.Tested, campaign.Tested},
			modtypes.VerdictPass,
		},
		"one silent": {
			[]campaign.State{campaign.Tested, campaign.NoAnswer},
			[]campaign.State{campaign.Tested, campaign.NoAnswer},
			modtypes.VerdictError,
		},
		"cut off while testing": {
			[]campaign.State{campaign.Tested, campaign.Testing, campaign.Waiting},
			[]campaign.State{campaign.Tested, campaign.Stopped, campaign.NotRun},
			modtypes.VerdictInconclusive,
		},
		"cut off between two devices": {
			[]campaign.State{campaign.Tested, campaign.Waiting},
			[]campaign.State{campaign.Tested, campaign.NotRun},
			modtypes.VerdictInconclusive,
		},
		"cut off while asking again": {
			[]campaign.State{campaign.Probing, campaign.NoAnswer},
			[]campaign.State{campaign.Stopped, campaign.NoAnswer},
			modtypes.VerdictError,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := sample("c", time.Now(), tt.before...)
			c.End(campaign.Cancelled, "why", time.Now())
			for i, d := range c.Devices {
				if d.State != tt.after[i] || d.Verdict == "" {
					t.Errorf("device %d = %s %q, want %s and a verdict", i, d.State, d.Verdict, tt.after[i])
				}
			}
			if c.Verdict != tt.want {
				t.Errorf("verdict = %s, want %s", c.Verdict, tt.want)
			}
		})
	}
}

func TestACampaignSurvivesAReopen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := sample("DONE", time.Now().UTC(), campaign.Tested)
	c.End(campaign.Completed, "", time.Now().UTC())
	if err = s.Put(c); err != nil {
		t.Fatal(err)
	}
	again, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, getErr := again.Get("DONE"); getErr != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("after a reopen: %+v, %v; want %+v", got, getErr, c)
	}
}

// Stem was cut off: the campaign it was running is ended when it is next read,
// on disk too, and does not go on.
func TestACampaignCutOffIsInterrupted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Put(sample("CUT", time.Now(), campaign.Tested, campaign.Testing, campaign.Waiting)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if s, err = open(t, dir); err != nil {
			t.Fatal(err)
		}
		c, getErr := s.Get("CUT")
		if getErr != nil {
			t.Fatal(getErr)
		}
		if c.Status != campaign.Interrupted || !c.EndedAt.IsZero() || c.Reason == "" ||
			c.Devices[0].State != campaign.Tested || c.Devices[1].State != campaign.Stopped ||
			c.Devices[2].State != campaign.NotRun || c.Verdict == modtypes.VerdictPass {
			t.Errorf("after a restart: %+v", c)
		}
	}
}

func TestTheOldestCampaignMakesRoom(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	for i := range campaign.Limit + 1 {
		if err = s.Put(
			sample(fmt.Sprint("C", i), begin.Add(time.Duration(i)*time.Second), campaign.Tested),
		); err != nil {
			t.Fatal(err)
		}
	}
	list := s.List()
	if len(list) != campaign.Limit || list[0].ID != fmt.Sprint("C", campaign.Limit) {
		t.Errorf("%d campaigns, newest %s", len(list), list[0].ID)
	}
	if _, err = s.Get("C0"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("the oldest: %v, want ErrNotFound", err)
	}
	files, err := os.ReadDir(filepath.Join(dir, campaign.DirName))
	if err != nil || len(files) != campaign.Limit {
		t.Errorf("%d files, %v; want %d", len(files), err, campaign.Limit)
	}
}

// One damaged file costs that campaign and no other.
func TestADamagedCampaignIsReported(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"GOOD", "BAD"} {
		if err = s.Put(sample(id, time.Now(), campaign.Tested)); err != nil {
			t.Fatal(err)
		}
	}
	bad := filepath.Join(dir, campaign.DirName, "BAD.json")
	if err = os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = open(t, dir)
	if err == nil {
		t.Error("the damaged file was not reported")
	}
	if list := s.List(); len(list) != 1 || list[0].ID != "GOOD" {
		t.Errorf("list = %+v, want the good one", list)
	}
}

func TestAnIDCannotLeaveTheDirectory(t *testing.T) {
	t.Parallel()
	s, err := open(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "../devices", "a/b", "a.b"} {
		if err = s.Put(sample(id, time.Now())); err == nil {
			t.Errorf("SECURITY: a campaign was stored as %q", id)
		}
	}
}
