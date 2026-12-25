// SPDX-License-Identifier: BUSL-1.1

package report_test

import (
	"slices"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// The words a customer sees, read back out of the finished PDF: each device's
// result in the summary and over its own section, and the campaign's over all.
func TestTheWordsOfACampaignInTheFinishedPDF(t *testing.T) {
	t.Parallel()
	device := func(name string, state campaign.State, verdict modtypes.Verdict) campaign.DeviceResult {
		d := campaign.DeviceResult{Name: name, Address: "192.0.2.10", Port: 3842, State: state, Verdict: verdict}
		if state == campaign.Tested {
			d.RunID = "deleted"
		}
		return d
	}
	linesOf := func(t *testing.T, devices ...campaign.DeviceResult) []string {
		t.Helper()
		c := campaign.Campaign{ID: "C1", StartAt: time.Now(), Devices: devices}
		c.End(campaign.Completed, i18n.Cause{}, time.Now())
		doc, err := runreport.BuildCampaign(c, func(string) (runstore.Record, error) {
			return runstore.Record{}, runstore.ErrNotFound
		}, runreport.Options{Language: runreport.English, Fingerprint: "AA"})
		if err != nil {
			t.Fatal(err)
		}
		return slices.Concat(pageLines(t, doc)...)
	}
	// after is the line that follows line.
	after := func(t *testing.T, lines []string, line string) string {
		t.Helper()
		at := slices.Index(lines, line)
		if at < 0 || at+1 == len(lines) {
			t.Fatalf("no line follows %q in %q", line, lines)
		}
		return lines[at+1]
	}

	passed := linesOf(t, device("Oslo", campaign.Tested, modtypes.VerdictPass))
	if got := after(t, passed, "Networktestreportforseveraldevices"); got != "PASS" {
		t.Errorf("under the title: %q, want PASS", got)
	}
	if got := after(t, passed, "Device1"); got != "PASS" {
		t.Errorf("under Device 1: %q, want PASS", got)
	}
	if !slices.Contains(passed, "1.Oslo192.0.2.10:3842PASS") {
		t.Errorf("the summary does not say that Oslo passed: %q", passed)
	}

	mixed := linesOf(t,
		device("Oslo", campaign.Tested, modtypes.VerdictPass),
		device("PASS", campaign.Tested, modtypes.VerdictFail),
		device("Bergen", campaign.Tested, modtypes.VerdictInconclusive),
		device("Bod", campaign.Tested, modtypes.VerdictError),
		device("Voss", campaign.NoAnswer, modtypes.VerdictError),
		device("Molde", campaign.Failed, modtypes.VerdictError),
		device("Hamar", campaign.Testing, ""),
		device("Lom", campaign.Waiting, ""),
	)
	if got := after(t, mixed, "Networktestreportforseveraldevices"); got != "NOTPASSED" {
		t.Errorf("under the title: %q, want NOT PASSED", got)
	}
	for i, want := range []struct{ name, says string }{
		{"Oslo", "PASS"},
		{"PASS", "FAIL"},
		{"Bergen", "INCONCLUSIVE"},
		{"Bod", "ERROR"},
		{"Voss", "NOANSWER"},
		{"Molde", "NOTTESTED"},
		{"Hamar", "INTERRUPTED"},
		{"Lom", "NOTRUN"},
	} {
		number := string(rune('1' + i))
		if got := after(t, mixed, "Device"+number); got != want.says {
			t.Errorf("under Device %s: %q, want %q", number, got, want.says)
		}
		if row := number + "." + want.name + "192.0.2.10:3842" + want.says; !slices.Contains(mixed, row) {
			t.Errorf("the summary has no line %q", row)
		}
	}
}
