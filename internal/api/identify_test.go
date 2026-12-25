// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

var errNoRoute = errors.New("reach the reflector: no route to host")

// Nothing is sent to a device whose reflector did not prove to be the paired one.
func TestAPairedDeviceProvesItselfBeforeItIsTested(t *testing.T) {
	for name, tt := range map[string]struct {
		state   refsession.State
		err     error
		answer  api.ProbeAnswer
		message string
		device  campaign.State
	}{
		"another reflector": {
			err: refsession.ErrOtherReflector, answer: api.ProbeFailed,
			message: "is not the one you paired with", device: campaign.Failed,
		},
		"its code was replaced": {
			err:    &refsession.RefusedError{Reason: refsession.ReasonCredentials},
			answer: api.ProbeFailed, message: "does not accept this pairing code", device: campaign.Failed,
		},
		"stopped": {answer: api.ProbeFailed, message: "is not running", device: campaign.Failed},
		"on the NetAlly profile": {
			state:  refsession.State{Running: true, Profile: "netally", Filter: "ito", Port: 3842},
			answer: api.ProbeFailed, message: "is on the NetAlly profile", device: campaign.Failed,
		},
		"out of reach": {
			err: errNoRoute, answer: api.ProbeNoAnswer, message: "could not be reached", device: campaign.NoAnswer,
		},
		"the paired one": {
			state: refsession.State{Running: true, LinkMbps: 1e5}, answer: api.ProbeAnswered, device: campaign.Tested,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCampaignBench(t)
			fingerprint := b.s.PairSavedDeviceForTest(t, b.ids[1], tt.state, tt.err)
			found := decoded[api.DeviceProbe](t, probeCall(t, b.s, b.token, b.ids[1], b.iface), http.StatusOK)
			proven := tt.answer == api.ProbeAnswered
			if found.Answer != tt.answer || !strings.Contains(found.Message, tt.message) ||
				(found.Fingerprint == fingerprint) != proven {
				t.Errorf("probe = %+v, want %s %q", found, tt.answer, tt.message)
			}
			if sent := slices.Contains(b.lab.order(), "probe 192.0.2.2"); sent != proven {
				t.Errorf("SECURITY: sent = %v to a reflector that is proven = %v", b.lab.order(), proven)
			}
			got := b.ended(t, b.start(t).ID)
			if d := got.Devices[1]; d.State != tt.device || !strings.Contains(d.Reason, tt.message) {
				t.Errorf("in a campaign = %s %q, want %s", d.State, d.Reason, tt.device)
			}
			if got.Devices[2].State != campaign.Tested {
				t.Errorf("the device after it = %s, want it tested", got.Devices[2].State)
			}
			if sent := slices.Contains(b.lab.order(), "test 192.0.2.2"); sent != proven {
				t.Errorf("SECURITY: the campaign sent %v", b.lab.order())
			}
		})
	}
}

func TestADeviceThatIsNotPairedIsOnlyAnAddress(t *testing.T) {
	b := newCampaignBench(t)
	found := decoded[api.DeviceProbe](t, probeCall(t, b.s, b.token, b.ids[0], b.iface), http.StatusOK)
	if found.Answer != api.ProbeAnswered || found.Fingerprint != "" {
		t.Errorf("probe = %+v, want an answer from nobody in particular", found)
	}
}

// The same holds for a single run, before each of its tests.
func TestARunSendsNothingToAnotherReflector(t *testing.T) {
	for name, tt := range map[string]struct {
		state   refsession.State
		err     error
		verdict string
		message string
	}{
		"the paired one":    {state: refsession.State{Running: true, LinkMbps: 1e5}, verdict: "pass"},
		"another reflector": {err: refsession.ErrOtherReflector, verdict: "error", message: "is not the one you paired with"},
		"stopped":           {verdict: "error", message: "is not running"},
		"NetAlly": {
			state:   refsession.State{Running: true, Profile: "netally", Filter: "ito", Port: 3842},
			verdict: "error", message: "is on the NetAlly profile",
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCampaignBench(t)
			fingerprint := b.s.PairSavedDeviceForTest(t, b.ids[1], tt.state, tt.err)
			record := b.s.RunForTest(t, b.iface, "192.0.2.2", "rfc2544_throughput")
			if record.Verdict != tt.verdict || record.Fingerprint != fingerprint ||
				!strings.Contains(string(record.Result), tt.message) {
				t.Errorf("run = %s %q %s", record.Verdict, record.Fingerprint, record.Result)
			}
			if sent := slices.Contains(b.lab.order(), "test 192.0.2.2"); sent != (tt.verdict == "pass") {
				t.Errorf("SECURITY: sent %v", b.lab.order())
			}
		})
	}
}
