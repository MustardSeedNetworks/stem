// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func readyReflector() refsession.State { return refsession.State{Running: true, LinkMbps: 1e5} }

func (b *campaignBench) request(t *testing.T, method, id, body string) {
	t.Helper()
	if w := deviceCall(t, b.s, b.token, method, devicesPath+"/"+id, body); w.Code >= http.StatusBadRequest {
		t.Fatalf("%s %s: status %d: %s", method, id, w.Code, w.Body)
	}
}

func assertIdentity(t *testing.T, d campaign.DeviceResult, identity, fingerprint string) {
	t.Helper()
	if d.Identity != identity || d.Fingerprint != fingerprint {
		t.Errorf("%s is known by %s %q, want %s %q", d.Name, d.Identity, d.Fingerprint, identity, fingerprint)
	}
}

// A campaign keeps to the reflector that a device was paired with when it was planned,
// whatever has become of the saved devices since.
func TestAPlannedCampaignKeepsToThePairedReflector(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(t *testing.T, b *campaignBench)
		sent   bool
	}{
		"nothing changed": {change: func(*testing.T, *campaignBench) {}, sent: true},
		"removed": {change: func(t *testing.T, b *campaignBench) {
			b.request(t, http.MethodDelete, b.ids[1], "")
		}},
		"unpaired": {change: func(t *testing.T, b *campaignBench) { b.s.ForgetPairingForTest(t, b.ids[1]) }},
		"paired with another reflector": {change: func(t *testing.T, b *campaignBench) {
			b.s.PairSavedDeviceForTest(t, b.ids[1], readyReflector(), nil)
		}},
		"moved to another address": {change: func(t *testing.T, b *campaignBench) {
			b.request(t, http.MethodPut, b.ids[1], `{"name":"Bergen","address":"192.0.2.9","port":3842}`)
		}},
		"renamed": {change: func(t *testing.T, b *campaignBench) {
			b.request(t, http.MethodPut, b.ids[1], `{"name":"Bergen 2","address":"192.0.2.2","port":3842}`)
		}, sent: true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCampaignBench(t)
			fingerprint := b.s.PairSavedDeviceForTest(t, b.ids[1], readyReflector(), nil)
			at := time.Now().Add(time.Hour).UTC()
			c := b.schedule(t, at)
			assertIdentity(t, c.Devices[0], campaign.AddressOnly, "")
			assertIdentity(t, c.Devices[1], campaign.Certificate, fingerprint)
			tt.change(t, b)
			b.s.StartDueCampaignsForTest(at)
			got := b.ended(t, c.ID)
			bergen := got.Devices[1]
			if sent := slices.Contains(b.lab.order(), "test 192.0.2.2"); sent != tt.sent {
				t.Errorf("SECURITY: sent %v", b.lab.order())
			}
			if !tt.sent {
				assertNotRun(t, b, got)
				return
			}
			assertCampaign(t, got, campaign.Completed, modtypes.VerdictPass,
				"tested pass 1, tested pass 1, tested pass 1")
			record, err := b.s.RunsForTest().Get(bergen.RunID)
			if err != nil || record.Fingerprint != fingerprint || record.DeviceID != b.ids[1] {
				t.Errorf("SECURITY: the run is of device %q with %q, %v", record.DeviceID, record.Fingerprint, err)
			}
		})
	}
}

func assertNotRun(t *testing.T, b *campaignBench, got campaign.Campaign) {
	t.Helper()
	assertCampaign(t, got, campaign.Completed, modtypes.VerdictInconclusive,
		"tested pass 1, not_run inconclusive 1, tested pass 1")
	if d := got.Devices[1]; !strings.Contains(d.Reason, "after the campaign was planned") || d.RunID != "" {
		t.Errorf("not run for %q, with run %q", d.Reason, d.RunID)
	}
	b.assertProbes(t, got)
	if order := b.lab.order(); slices.Contains(order, "probe 192.0.2.2") || slices.Contains(order, "test 192.0.2.2") {
		t.Errorf("SECURITY: sent %v", order)
	}
}

// Another device at the planned address is never tested in the name of the planned one,
// nor without the proof that it is owed when it is paired.
func TestACampaignNeverTestsAnotherDeviceAtThePlannedAddress(t *testing.T) {
	for name, leave := range map[string]func(*testing.T, *campaignBench){
		"removed": func(t *testing.T, b *campaignBench) { b.request(t, http.MethodDelete, b.ids[1], "") },
		"moved": func(t *testing.T, b *campaignBench) {
			b.request(t, http.MethodPut, b.ids[1], `{"name":"Bergen","address":"192.0.2.9","port":3842}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCampaignBench(t)
			at := time.Now().Add(time.Hour).UTC()
			c := b.schedule(t, at)
			leave(t, b)
			other := decoded[device.Device](t, deviceCall(t, b.s, b.token, http.MethodPost, devicesPath,
				`{"name":"Hamar","address":"192.0.2.2","port":3842}`), http.StatusCreated)
			b.s.PairSavedDeviceForTest(t, other.ID, refsession.State{}, refsession.ErrOtherReflector)
			b.s.StartDueCampaignsForTest(at)
			assertNotRun(t, b, b.ended(t, c.ID))
		})
	}
}

// Paired since the campaign was planned, the device has to prove itself all the same.
func TestADevicePairedAfterThePlanProvesItself(t *testing.T) {
	b := newCampaignBench(t)
	at := time.Now().Add(time.Hour).UTC()
	c := b.schedule(t, at)
	fingerprint := b.s.PairSavedDeviceForTest(t, b.ids[1], refsession.State{}, refsession.ErrOtherReflector)
	b.s.StartDueCampaignsForTest(at)
	got := b.ended(t, c.ID)
	b.assertProbes(t, got)
	d := got.Devices[1]
	if d.State != campaign.Failed || d.Identity != campaign.Certificate || d.Fingerprint != fingerprint ||
		slices.Contains(b.lab.order(), "probe 192.0.2.2") {
		t.Errorf("SECURITY: %+v after %v", d, b.lab.order())
	}
}

// A reflector that allows less than the plan sends is not tested, and that is no pass.
// The daemon's own line rate in these tests is 10 Gb/s.
func TestADeviceWhoseReflectorAllowsLessIsNotRun(t *testing.T) {
	for name, tt := range map[string]struct {
		state  refsession.State
		reason string
	}{
		"a slower link":      {refsession.State{Running: true, LinkMbps: 100}, "100 Mbps link"},
		"a rate limit":       {refsession.State{Running: true, LinkMbps: 1e5, MaxMbps: 50}, "allows 50 Mbps"},
		"a link not known":   {refsession.State{Running: true}, "does not know how fast its link is. On the reflector, enter the link speed beside the interface"},
		"as fast as this is": {readyReflector(), ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCampaignBench(t)
			b.s.UseLineRateForTest(1e10)
			b.s.PairSavedDeviceForTest(t, b.ids[1], tt.state, nil)
			c := decoded[campaign.Campaign](t, deviceCall(
				t, b.s, b.token, http.MethodPost, campaignsPath, b.body(t, b.ids, throughputRun)), http.StatusCreated)
			got := b.ended(t, c.ID)
			want, state := modtypes.VerdictPass, campaign.Tested
			if tt.reason != "" {
				want, state = modtypes.VerdictInconclusive, campaign.NotRun
			}
			b.assertProbes(t, got)
			d := got.Devices[1]
			if got.Status != campaign.Completed || got.Verdict != want || d.State != state ||
				!strings.Contains(d.Reason, tt.reason) {
				t.Errorf("campaign %s %s, device %s %q", got.Status, got.Verdict, d.State, d.Reason)
			}
			if slices.Contains(b.lab.order(), "test 192.0.2.2") != (tt.reason == "") {
				t.Errorf("sent %v", b.lab.order())
			}
			if err := b.s.Shutdown(); err != nil {
				t.Fatal(err)
			}
			if after := restart(t, b).get(t, c.ID); !reflect.DeepEqual(after.Devices, got.Devices) {
				t.Errorf("after a restart = %+v, want %+v", after.Devices, got.Devices)
			}
		})
	}
}
