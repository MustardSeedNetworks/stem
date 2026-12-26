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
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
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
		Tests: campaign.Plan{RawMessage: json.RawMessage(`[{"testType":"udp_probe"}]`)},
	}
	for i, state := range states {
		d := campaign.DeviceResult{
			DeviceID: strconv.Itoa(i), Name: "Oslo", Address: "192.0.2.1", Port: 3842,
			Identity: campaign.AddressOnly, State: state,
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
			c.End(campaign.Cancelled, i18n.Cause{Reason: "why"}, time.Now())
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
	c.End(campaign.Completed, i18n.Cause{}, time.Now().UTC())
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
		c := sample(fmt.Sprint("C", i), begin.Add(time.Duration(i)*time.Second), campaign.Tested)
		c.End(campaign.Completed, i18n.Cause{}, begin)
		if err = s.Put(c); err != nil {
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

// One refused file costs that campaign and no other.
func TestARefusedCampaignIsCountedAndStays(t *testing.T) {
	t.Parallel()
	source := t.TempDir()
	if written, err := open(t, source); err != nil {
		t.Fatal(err)
	} else if err = written.Put(sample("BAD", time.Now(), campaign.Tested)); err != nil {
		t.Fatal(err)
	}
	for name, content := range storedfiletest.RefusedAt(t, filepath.Join(source, campaign.DirName, "BAD.json")) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			s, err := open(t, dir)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Put(sample("GOOD", time.Now(), campaign.Tested)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, campaign.DirName, "BAD.json")
			storedfiletest.Put(t, path, content)
			if s, err = open(t, dir); err == nil || !strings.Contains(err.Error(), "BAD") {
				t.Errorf("Open = %v, want the campaign named", err)
			}
			if list := s.List(); len(list) != 1 || list[0].ID != "GOOD" || s.Unread() != 1 {
				t.Errorf("list = %+v and %d left out, want the good one and 1", list, s.Unread())
			}
			storedfiletest.Unchanged(t, path, content)
		})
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

// The clock was set back, so every campaign there is starts later than the new
// one. The new one is running and stays.
func TestTheRunningCampaignIsNeverRemoved(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range campaign.Limit {
		c := sample(fmt.Sprint("C", i), time.Now().Add(time.Duration(i+1)*time.Hour), campaign.Tested)
		c.End(campaign.Completed, i18n.Cause{}, time.Now())
		if err = s.Put(c); err != nil {
			t.Fatal(err)
		}
	}
	running := sample("RUNNING", time.Now(), campaign.Testing)
	if err = s.Put(running); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get("RUNNING"); err != nil {
		t.Errorf("the new campaign: %v", err)
	}
	if _, err = s.Get("C0"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("the one stored first: %v, want it removed", err)
	}
	if list := s.List(); len(list) != campaign.Limit || list[0].ID != "RUNNING" {
		t.Errorf("%d campaigns, first %s; want %d, the new one first", len(list), list[0].ID, campaign.Limit)
	}
	if s, err = open(t, dir); err != nil {
		t.Fatal(err)
	}
	if list := s.List(); list[0].ID != "RUNNING" {
		t.Errorf("after a restart %s is first, want the one stored last", list[0].ID)
	}
}

// onDisk stores c as another program could write it and reads it back.
func onDisk(t *testing.T, c campaign.Campaign) (campaign.Campaign, error) {
	t.Helper()
	dir := t.TempDir()
	if _, err := open(t, dir); err != nil {
		t.Fatal(err)
	}
	data, err := storedfile.Encode(storedfile.First(campaign.MaxFileBytes), c)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, campaign.DirName, c.ID+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	s, openErr := open(t, dir)
	read, err := s.Get(c.ID)
	if (openErr == nil) != (err == nil) {
		t.Errorf("Open = %v and Get = %v, want both or neither", openErr, err)
	}
	return read, err
}

// What the devices came to is worked out again when a campaign is read. A file
// that calls itself a pass is not believed.
func TestAStoredPassIsNotBelieved(t *testing.T) {
	t.Parallel()
	ended := func(status campaign.Status, states ...campaign.State) campaign.Campaign {
		c := sample("FORGED", time.Now(), states...)
		c.End(campaign.Cancelled, i18n.Cause{}, time.Now())
		c.Status, c.Verdict = status, modtypes.VerdictPass
		return c
	}
	failed := ended(campaign.Completed, campaign.Tested, campaign.Tested)
	failed.Devices[1].Verdict = modtypes.VerdictFail
	for name, tt := range map[string]struct {
		c    campaign.Campaign
		want modtypes.Verdict
	}{
		"a failed device":  {failed, modtypes.VerdictFail},
		"a silent device":  {ended(campaign.Completed, campaign.Tested, campaign.NoAnswer), modtypes.VerdictError},
		"a device not run": {ended(campaign.Cancelled, campaign.Tested, campaign.Waiting), modtypes.VerdictInconclusive},
		"no device":        {ended(campaign.Completed), modtypes.VerdictInconclusive},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := onDisk(t, tt.c)
			if err != nil {
				t.Fatal(err)
			}
			if got.Verdict != tt.want || got.DeviceCount != len(got.Devices) {
				t.Errorf("SECURITY: read as %s with %d devices, want %s", got.Verdict, got.DeviceCount, tt.want)
			}
		})
	}
}

func TestACampaignThatContradictsItselfIsRefused(t *testing.T) {
	t.Parallel()
	with := func(change func(*campaign.Campaign)) campaign.Campaign {
		c := sample("ODD", time.Now(), campaign.Tested, campaign.Tested)
		c.End(campaign.Completed, i18n.Cause{}, time.Now())
		change(&c)
		return c
	}
	for name, c := range map[string]campaign.Campaign{
		"ended with a waiting device": with(func(c *campaign.Campaign) { c.Devices[1].State = campaign.Waiting }),
		"completed with one not run":  with(func(c *campaign.Campaign) { c.Devices[1].State = campaign.NotRun }),
		"cancelled with every pass":   with(func(c *campaign.Campaign) { c.Status = campaign.Cancelled }),
		"a silent device that passed": with(func(c *campaign.Campaign) { c.Devices[1].State = campaign.NoAnswer }),
		"a tested device unjudged":    with(func(c *campaign.Campaign) { c.Devices[1].Verdict = "" }),
		"an unknown device state":     with(func(c *campaign.Campaign) { c.Devices[1].State = "passed" }),
		"an unknown status":           with(func(c *campaign.Campaign) { c.Status = "done" }),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, err := onDisk(t, c); err == nil {
				t.Errorf("SECURITY: read as %s %s", got.Status, got.Verdict)
			}
		})
	}
}

// What is stored can be read again: a campaign too large for that is refused
// when it is stored, not lost at the next start.
func TestACampaignTooLargeToReadIsNotStored(t *testing.T) {
	t.Parallel()
	s, err := open(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := sample("BIG", time.Now(), campaign.Waiting)
	c.Tests.RawMessage = json.RawMessage(`"` + strings.Repeat("x", campaign.MaxFileBytes) + `"`)
	if err = s.Put(c); err == nil {
		t.Error("a campaign over the limit was stored without an error")
	}
}

// Stem was cut off after the last device and before the end was noted. Every
// device has its result, so nothing was interrupted.
func TestACampaignCutOffAfterItsLastDeviceIsComplete(t *testing.T) {
	t.Parallel()
	began := time.Date(2026, time.December, 1, 3, 0, 0, 0, time.UTC)
	passed := sample("ALL", began, campaign.Tested, campaign.Tested)
	// The first device was the last one done: it answered at the second attempt.
	passed.Devices[0].EndedAt = began.Add(2 * time.Minute)
	passed.Devices[1].EndedAt = began.Add(time.Minute)
	got, err := onDisk(t, passed)
	if !got.EndedAt.Equal(passed.Devices[0].EndedAt) {
		t.Errorf("it ended at %v, want %v, when its last device was done", got.EndedAt, passed.Devices[0].EndedAt)
	}
	if err != nil || got.Status != campaign.Completed || got.Verdict != modtypes.VerdictPass {
		t.Errorf("every device done: %s %s, %v; want completed and a pass", got.Status, got.Verdict, err)
	}
	silent := sample("ASKED", time.Now(), campaign.Tested, campaign.NoAnswer)
	for attempts, want := range map[int]campaign.Status{1: campaign.Interrupted, 2: campaign.Completed} {
		silent.Devices[1].Attempts = attempts
		if got, err = onDisk(t, silent); err != nil || got.Status != want || got.Verdict != modtypes.VerdictError {
			t.Errorf("a silent device asked %d times: %s %s, %v; want %s and no pass",
				attempts, got.Status, got.Verdict, err, want)
		}
	}
}

// Names and addresses in a restored campaign are checked like entered ones: a
// report prints the one, and a campaign yet to start sends to the other.
func TestACampaignWithADeviceNobodyCouldEnterIsRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*campaign.DeviceResult){
		"no name":                 func(d *campaign.DeviceResult) { d.Name = "" },
		"a line break":            func(d *campaign.DeviceResult) { d.Name = "Oslo\nPASS" },
		"text direction override": func(d *campaign.DeviceResult) { d.Name = "Oslo\u202eSSAP" },
		"terminal control":        func(d *campaign.DeviceResult) { d.Name = "Oslo\x1b[2J" },
		"broadcast":               func(d *campaign.DeviceResult) { d.Address = "255.255.255.255" },
		"a host name":             func(d *campaign.DeviceResult) { d.Address = "host.example" },
		"an address with a space": func(d *campaign.DeviceResult) { d.Address = " 192.0.2.1" },
		"no port":                 func(d *campaign.DeviceResult) { d.Port = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := sample("NAMED", time.Now().Add(time.Hour), campaign.Waiting)
			c.Status, c.StartedAt = campaign.Scheduled, time.Time{}
			if _, err := onDisk(t, c); err != nil {
				t.Fatalf("before the change: %v", err)
			}
			change(&c.Devices[0])
			if got, err := onDisk(t, c); err == nil {
				t.Errorf("SECURITY: read with the device %+v", got.Devices[0])
			}
		})
	}
}

// A campaign that has yet to start, or never did, has nothing to show for it.
func TestAPlannedOrMissedCampaignThatContradictsItselfIsRefused(t *testing.T) {
	t.Parallel()
	planned := func(change func(*campaign.Campaign)) campaign.Campaign {
		c := sample("PLAN", time.Now().Add(time.Hour), campaign.Waiting, campaign.Waiting)
		c.Status, c.StartedAt = campaign.Scheduled, time.Time{}
		change(&c)
		return c
	}
	missed := func(change func(*campaign.Campaign)) campaign.Campaign {
		c := planned(func(c *campaign.Campaign) { c.End(campaign.Missed, i18n.CampaignStemWasOff.Cause(), time.Now()) })
		change(&c)
		return c
	}
	same := func(*campaign.Campaign) {}
	for want, c := range map[campaign.Status]campaign.Campaign{
		campaign.Scheduled: planned(same), campaign.Missed: missed(same),
	} {
		if got, err := onDisk(t, c); err != nil || got.Status != want || got.Verdict == modtypes.VerdictPass {
			t.Errorf("%s: read as %s %s, %v", want, got.Status, got.Verdict, err)
		}
	}
	forged := missed(func(c *campaign.Campaign) { c.Verdict = modtypes.VerdictPass })
	if got, err := onDisk(t, forged); err != nil || got.Verdict != modtypes.VerdictInconclusive {
		t.Errorf("SECURITY: a missed campaign that calls itself a pass: %s, %v", got.Verdict, err)
	}
	pass := func(d *campaign.DeviceResult) { d.State, d.Verdict = campaign.Tested, modtypes.VerdictPass }
	for name, c := range map[string]campaign.Campaign{
		"planned with a verdict":    planned(func(c *campaign.Campaign) { c.Verdict = modtypes.VerdictPass }),
		"planned and started":       planned(func(c *campaign.Campaign) { c.StartedAt = time.Now() }),
		"planned for no time":       planned(func(c *campaign.Campaign) { c.StartAt = time.Time{} }),
		"planned with no device":    planned(func(c *campaign.Campaign) { c.Devices = nil }),
		"planned with a tested one": planned(func(c *campaign.Campaign) { pass(&c.Devices[0]) }),
		"missed with a tested one":  missed(func(c *campaign.Campaign) { pass(&c.Devices[0]) }),
		"missed with every pass": missed(func(c *campaign.Campaign) {
			pass(&c.Devices[0])
			pass(&c.Devices[1])
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, err := onDisk(t, c); err == nil {
				t.Errorf("SECURITY: read as %s %s", got.Status, got.Verdict)
			}
		})
	}
}

// Newer campaigns do not push out one that has yet to start.
func TestAPlannedCampaignIsNeverRemoved(t *testing.T) {
	t.Parallel()
	s, err := open(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	planned := sample("PLANNED", time.Now().Add(time.Hour), campaign.Waiting)
	planned.Status, planned.StartedAt = campaign.Scheduled, time.Time{}
	if err = s.Put(planned); err != nil {
		t.Fatal(err)
	}
	for i := range campaign.Limit {
		c := sample(fmt.Sprint("C", i), time.Now(), campaign.Tested)
		c.End(campaign.Completed, i18n.Cause{}, time.Now())
		if err = s.Put(c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.Get("PLANNED"); err != nil {
		t.Errorf("the planned campaign: %v", err)
	}
	if got := len(s.List()); got != campaign.Limit {
		t.Errorf("%d campaigns are kept, want %d", got, campaign.Limit)
	}
}

// A campaign whose file is still there would be back after a restart, so it is not
// called deleted.
func TestADeleteThatFailsKeepsTheCampaign(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := sample("KEPT", time.Now(), campaign.Tested)
	c.End(campaign.Completed, i18n.Cause{}, time.Now())
	if err = s.Put(c); err != nil {
		t.Fatal(err)
	}
	// A directory that is not empty cannot be removed as a file.
	file := filepath.Join(dir, campaign.DirName, "KEPT.json")
	if err = errors.Join(os.Remove(file), os.MkdirAll(filepath.Join(file, "x"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete("KEPT"); err == nil || errors.Is(err, campaign.ErrNotFound) {
		t.Fatalf("Delete = %v, want the storage error", err)
	}
	if _, err = s.Get("KEPT"); err != nil {
		t.Errorf("after a failed delete: %v", err)
	}
}

// A campaign that ends is kept before it is shown, and one that was deleted in
// between does not come back.
func TestAnEndIsKeptBeforeItIsShown(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	c := sample("ENDS", time.Now(), campaign.Tested)
	if err = s.Put(c); err != nil {
		t.Fatal(err)
	}
	c.End(campaign.Completed, i18n.Cause{}, time.Now())
	if err = s.Keep(c); err != nil {
		t.Fatal(err)
	}
	if got, getErr := s.Get("ENDS"); getErr != nil || got.Status != campaign.Running {
		t.Errorf("kept and not shown: %s, %v; want it running", got.Status, getErr)
	}
	reopened, err := open(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, getErr := reopened.Get("ENDS"); getErr != nil || got.Status != campaign.Completed {
		t.Errorf("on disk: %s, %v; want it completed", got.Status, getErr)
	}
	s.Show(c)
	if got, getErr := s.Get("ENDS"); getErr != nil || got.Status != campaign.Completed {
		t.Errorf("shown: %s, %v; want it completed", got.Status, getErr)
	}

	if err = s.Delete("ENDS"); err != nil {
		t.Fatal(err)
	}
	s.Show(c)
	if _, err = s.Get("ENDS"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("deleted, then shown: %v, want it gone", err)
	}
	if err = s.Keep(c); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("deleted, then kept: %v, want ErrNotFound", err)
	}
}
