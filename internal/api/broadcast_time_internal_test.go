// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
)

// A broadcast test ends with its session, trials that run again included. One that could
// outlast it is refused before anything is sent, also in a campaign saved by an earlier Stem.
func TestABroadcastTestFitsItsSession(t *testing.T) {
	for name, tt := range map[string]struct {
		duration, warmup uint32
		want             string
	}{
		"the default":         {60, 2, ""},
		"the longest":         {180, 2, ""},
		"one second more":     {181, 2, "at most 180 s per trial with a warm-up of 2 s"},
		"no warm-up":          {183, 0, "at most 182 s per trial with a warm-up of 0 s"},
		"the longest warm-up": {1, 181, ""},
		"no room for a trial": {1, 182, "a warm-up of at most 181 s"},
		"far too long":        {math.MaxUint32, 2, "at most 180 s"},
	} {
		t.Run(name, func(t *testing.T) {
			step := RunPlanStep{TestType: certify.TestRFC2889Broadcast, Config: &TestConfig{
				RFC2889: &RFC2889TestConfig{Duration: tt.duration, Warmup: tt.warmup},
			}}
			err := validateTestSettings(step)
			if (err == nil) != (tt.want == "") || err != nil && !strings.Contains(causeOf(err).Reason, tt.want) {
				t.Errorf("refused with %v, want %q", err, tt.want)
			}
			lasts := certify.BroadcastTestTime(convertToModuleConfig("", step.TestType, step.Config))
			if (err == nil) != (lasts <= maxSessionTime) {
				t.Errorf("refused with %v, and the test can take %v", err, lasts)
			}
			step.TestType = "rfc2889_forwarding" // has no session
			if err = validateTestSettings(step); err != nil {
				t.Errorf("the forwarding test is refused: %v", err)
			}
		})
	}

	d := newTwoDevices(t)
	d.s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) {
			return stepExecutor{step: func() { t.Error("a test ran") }}, nil
		}, true
	})
	saved, err := d.s.planCampaign(CampaignRequest{
		DeviceIDs: []string{d.oslo.ID}, Interface: d.iface,
		Tests: []TestStepRequest{{TestType: "rfc2544_throughput"}, {TestType: certify.TestRFC2889Broadcast}},
	}, requester{account: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	saved.Tests.RawMessage = json.RawMessage(
		`[{"testType":"rfc2544_throughput"},{"testType":"rfc2889_broadcast","config":{"rfc2889":{"duration":300,"warmup":2}}}]`,
	)
	_, err = d.s.startCampaign(saved)
	if why := causeOf(err); why.Failure == nil || why.Failure.Code != i18n.BroadcastTooLong {
		t.Errorf("a saved campaign with a longer trial starts: %v", err)
	}
}
