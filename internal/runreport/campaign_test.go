// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func at(minute int) time.Time {
	return time.Date(2026, 12, 22, 22, minute, 0, 0, time.FixedZone("", -7*60*60))
}

// runs are the stored runs the campaigns below name: passing, and one that this
// version cannot print.
func runs(t *testing.T) func(string) (runstore.Record, error) {
	t.Helper()
	passed := y1564Run(t, y1564Config())
	other := passed
	other.ID = "run-other"
	other.Result = json.RawMessage(strings.ReplaceAll(string(passed.Result), "y1564_config", "y1731_delay"))
	return func(id string) (runstore.Record, error) {
		switch id {
		case passed.ID:
			return passed, nil
		case other.ID:
			return other, nil
		default:
			return runstore.Record{}, runstore.ErrNotFound
		}
	}
}

func campaignOf(status campaign.Status, why i18n.Cause, devices ...campaign.DeviceResult) campaign.Campaign {
	c := campaign.Campaign{
		ID: "CAMPAIGN1", StartAt: at(0), StartedAt: at(0), Interface: "enp3s0", DeviceCount: len(devices),
		StartedBy: "admin", StemVersion: "0.56.0", StemCommit: "0000000",
		Tests: campaign.Plan{RawMessage: json.RawMessage(`[{"testType":"y1564_config"}]`)}, Devices: devices,
	}
	c.End(status, why, at(30))
	return c
}

func deviceIn(state campaign.State, name string) campaign.DeviceResult {
	d := campaign.DeviceResult{
		DeviceID: name, Name: name, Address: "192.0.2.20", Port: 3842, Identity: campaign.AddressOnly, State: state,
	}
	switch state {
	case campaign.Tested:
		d.Verdict, d.RunID, d.Attempts, d.StartedAt, d.EndedAt = modtypes.VerdictPass, "run-1", 1, at(1), at(5)
	case campaign.NoAnswer:
		d.Verdict, d.Reason, d.Attempts, d.StartedAt, d.EndedAt = modtypes.VerdictError,
			"Nothing answered at the peer's address on the local network.", 2, at(6), at(29)
	case campaign.Failed:
		d.Verdict, d.Reason, d.Attempts, d.StartedAt, d.EndedAt = modtypes.VerdictError,
			"The y1564 test needs a Pro license, and this install does not have one.", 1, at(6), at(7)
	case campaign.Testing:
		d.Attempts, d.StartedAt = 1, at(8)
	case campaign.Waiting, campaign.Probing, campaign.Stopped, campaign.NotRun:
	}
	return d
}

func campaigns() map[string]campaign.Campaign {
	deleted, other := deviceIn(campaign.Tested, "Deleted run"), deviceIn(campaign.Tested, "Other version")
	deleted.RunID, other.RunID = "run-gone", "run-other"
	missed := campaignOf(campaign.Missed, i18n.CampaignStemWasOff.Cause(), deviceIn(campaign.Waiting, "Oslo"))
	missed.StartedAt = time.Time{}
	return map[string]campaign.Campaign{
		"campaign_passed": campaignOf(campaign.Completed, i18n.Cause{},
			deviceIn(campaign.Tested, "Oslo"), deviceIn(campaign.Tested, "Tromsø")),
		"campaign_not_passed": campaignOf(campaign.Completed, i18n.Cause{},
			deviceIn(campaign.Tested, "Oslo"), deviceIn(campaign.NoAnswer, "Bergen"),
			deviceIn(campaign.Failed, "Tromsø"), deleted, other),
		"campaign_cancelled": campaignOf(
			campaign.Cancelled,
			i18n.CampaignCancelled.Cause(),
			deviceIn(
				campaign.Tested,
				"Oslo",
			),
			deviceIn(campaign.Testing, "Bergen"),
			deviceIn(campaign.Waiting, "Tromsø"),
		),
		"campaign_missed": missed,
	}
}

func TestGoldenCampaignReports(t *testing.T) {
	t.Parallel()
	for name, c := range campaigns() {
		for _, language := range []runreport.Language{runreport.English, runreport.Spanish} {
			t.Run(name+"_"+string(language), func(t *testing.T) {
				t.Parallel()
				doc, err := runreport.BuildCampaign(c, runs(t), options(language))
				if err != nil {
					t.Fatal(err)
				}
				if _, err = report.Render(doc); err != nil {
					t.Errorf("the report cannot be printed: %v", err)
				}
				checkGolden(t, name+"."+string(language), written(doc))
			})
		}
	}
}

// Every state a device can end in is in a golden report.
func TestEveryDeviceStateHasAGoldenReport(t *testing.T) {
	t.Parallel()
	var covered []campaign.State
	for _, c := range campaigns() {
		for _, d := range c.Devices {
			covered = append(covered, d.State)
		}
	}
	for _, state := range []campaign.State{
		campaign.Tested, campaign.NoAnswer, campaign.Failed, campaign.Stopped, campaign.NotRun,
	} {
		if !slices.Contains(covered, state) {
			t.Errorf("%s has no golden report", state)
		}
	}
}

// Only a campaign whose every device was tested and passed is drawn as a pass.
func TestACampaignReportIsNeverStrongerThanItsDevices(t *testing.T) {
	t.Parallel()
	for name, c := range campaigns() {
		doc, err := runreport.BuildCampaign(c, runs(t), options(runreport.English))
		if err != nil {
			t.Fatal(err)
		}
		if passed := doc.Verdict.Outcome == report.Pass; passed != (name == "campaign_passed") {
			t.Errorf("%s is drawn as %+v", name, doc.Verdict)
		}
	}
	silent := campaignOf(
		campaign.Completed,
		i18n.Cause{},
		deviceIn(campaign.Tested, "Oslo"),
		deviceIn(campaign.NoAnswer, "Bergen"),
	)
	silent.Verdict = modtypes.VerdictPass
	cut := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
	cut.Status = campaign.Interrupted
	failed := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
	failed.Devices[0].Verdict = modtypes.VerdictFail
	elsewhere := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
	elsewhere.Devices[0].Address = "192.0.2.99"
	empty := campaignOf(campaign.Completed, i18n.Cause{})
	empty.Verdict = modtypes.VerdictPass
	for what, c := range map[string]campaign.Campaign{
		"a pass with a silent device": silent, "a pass that was cut short": cut, "a pass without devices": empty,
		"a device whose run says otherwise": failed, "a run to another address": elsewhere,
	} {
		if _, err := runreport.BuildCampaign(
			c,
			runs(t),
			options(runreport.English),
		); !errors.Is(
			err,
			runreport.ErrInconsistent,
		) {
			t.Errorf("%s: %v, want ErrInconsistent", what, err)
		}
	}
}

// Percentages of an unknown speed say nothing.
func TestADeviceWhoseLinkSpeedIsNotRecordedHasNoFigures(t *testing.T) {
	t.Parallel()
	unknown := func(id string) (runstore.Record, error) {
		record, err := runs(t)(id)
		record.LinkSpeed.Mbps = 0
		return record, err
	}
	c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
	doc, err := runreport.BuildCampaign(c, unknown, options(runreport.English))
	if err != nil {
		t.Fatal(err)
	}
	if text := written(doc); !strings.Contains(text, "cannot print its measurements") ||
		strings.Contains(text, "Link speed:") || strings.Contains(text, "Packet path:") {
		t.Errorf("the report has figures of an unknown link:\n%s", text)
	}
}

func TestACampaignThatHasNotEndedHasNoReport(t *testing.T) {
	t.Parallel()
	for _, status := range []campaign.Status{campaign.Scheduled, campaign.Running} {
		c := campaign.Campaign{Status: status}
		if _, err := runreport.BuildCampaign(
			c,
			runs(t),
			options(runreport.English),
		); !errors.Is(
			err,
			runreport.ErrNotEnded,
		) {
			t.Errorf("%s: %v, want ErrNotEnded", status, err)
		}
	}
}

// inReport is a device's own section and the sections of its tests, and its
// line in the summary.
func inReport(t *testing.T, doc report.Document, number string) (report.Row, []report.Section) {
	t.Helper()
	var sections []report.Section
	for _, section := range doc.Sections {
		if section.Heading == "Device "+number || strings.HasPrefix(section.Heading, "Device "+number+": ") {
			sections = append(sections, section)
		}
	}
	for _, row := range doc.Sections[0].Tables[0].Rows {
		if strings.HasPrefix(row.Cells[0], number+". ") {
			return row, sections
		}
	}
	t.Fatalf("device %s is not in the summary", number)
	return report.Row{}, nil
}

// assertWords checks what the report says of its second device, in the summary,
// over the device and over each of its tests, and that the campaign is a pass
// only with it.
func assertWords(t *testing.T, doc report.Document, says string, tests []string) {
	t.Helper()
	row, sections := inReport(t, doc, "2")
	if result := row.Cells[len(row.Cells)-1]; result != says {
		t.Errorf("the summary says %q, want %q", result, says)
	}
	var labels []string
	for _, section := range sections {
		labels = append(labels, section.Verdict.Label)
	}
	if want := append([]string{says}, tests...); !slices.Equal(labels, want) {
		t.Errorf("its sections say %q, want %q", labels, want)
	}
	isPass := says == "PASS"
	if (doc.Verdict.Label == "PASS") != isPass || (doc.Verdict.Outcome == report.Pass) != isPass {
		t.Errorf("the campaign says %+v", doc.Verdict)
	}
}

// The words of every end a device can come to. "PASS" is printed for a device
// that passed and for no other, in the summary, over the device and over the
// campaign.
func TestTheWordsForEveryEndOfADevice(t *testing.T) {
	t.Parallel()
	failing := y1564Config()
	failing.Steps[3].FLRPct, failing.Steps[3].Limits.Loss = 0.5, missed()
	short := y1564Config()
	short.Steps[3].OfferedRateMbps, short.Steps[3].GeneratorLimited = 90, true
	short.Steps[3].Limits = allLimits(sentTooLittle())
	untimed := y1564Config()
	untimed.Steps[3].FramesUntimed, untimed.Steps[3].FramesTimed = 1, 494070
	untimed.Steps[3].Limits.Delay = modtypes.Unjudged(modtypes.Unmeasured)
	untimed.Steps[3].Limits.DelayVariation = modtypes.Unjudged(modtypes.Unmeasured)
	test := func(sizes ...sized) measured {
		return measured{testType: "y1564_config", config: y1564(0), criteria: y1564Criteria(), sizes: sizes}
	}
	passing := size(1518, y1564Config())
	runOf := func(tests ...measured) *runstore.Record { r := record(t, tests...); return &r }

	for name, tt := range map[string]struct {
		run   *runstore.Record
		state campaign.State
		says  string
		tests []string
	}{
		"passed":       {runOf(test(passing)), campaign.Tested, "PASS", []string{"PASS"}},
		"failed":       {runOf(test(size(1518, failing))), campaign.Tested, "FAIL", []string{"FAIL"}},
		"inconclusive": {runOf(test(size(1518, short))), campaign.Tested, "INCONCLUSIVE", []string{"INCONCLUSIVE"}},
		"error":        {runOf(test(size(1518, untimed))), campaign.Tested, "ERROR", []string{"ERROR"}},
		"error on the second frame size": {
			runOf(test(size(512, y1564Config()), size(1518, untimed))), campaign.Tested, "ERROR", []string{"ERROR"},
		},
		"first test passed, second failed": {
			runOf(test(passing), test(size(1518, failing))), campaign.Tested, "FAIL", []string{"PASS", "FAIL"},
		},
		"no answer":   {nil, campaign.NoAnswer, "NO ANSWER", nil},
		"not tested":  {nil, campaign.Failed, "NOT TESTED", nil},
		"interrupted": {nil, campaign.Testing, "INTERRUPTED", nil},
		"not run":     {nil, campaign.Waiting, "NOT RUN", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			device := deviceIn(tt.state, "PASS")
			if tt.run != nil {
				device.Verdict = modtypes.Verdict(tt.run.Verdict)
			}
			c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"), device)
			passed := y1564Run(t, y1564Config())
			c.Devices[0].RunID, c.Devices[1].RunID = "first", ""
			if tt.run != nil {
				c.Devices[1].RunID = "second"
			}
			doc, err := runreport.BuildCampaign(c, func(id string) (runstore.Record, error) {
				if id == "first" {
					return passed, nil
				}
				return *tt.run, nil
			}, options(runreport.English))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = report.Render(doc); err != nil {
				t.Fatal(err)
			}
			assertWords(t, doc, tt.says, tt.tests)
		})
	}
}

// A name is typed text. This one reads as a verdict, so it must stand under one
// and never over it.
func TestADeviceNameIsNeverAboveAVerdict(t *testing.T) {
	t.Parallel()
	const name = "VERDICT: ALL PASS"
	c := campaignOf(
		campaign.Completed,
		i18n.Cause{},
		deviceIn(campaign.Tested, name),
		deviceIn(campaign.NoAnswer, name),
	)
	for _, language := range []runreport.Language{runreport.English, runreport.Spanish} {
		doc, err := runreport.BuildCampaign(c, runs(t), options(language))
		if err != nil {
			t.Fatal(err)
		}
		above := []string{doc.Product, doc.Title, doc.Verdict.Label, doc.Verdict.Reason}
		for _, section := range doc.Sections {
			above = append(above, section.Heading)
			if section.Verdict != nil {
				above = append(above, section.Verdict.Label, section.Verdict.Reason)
			}
		}
		if text := strings.Join(above, "\n"); strings.Contains(text, name) {
			t.Errorf("SECURITY: the %s report prints a device's name above a verdict:\n%s", language, text)
		}
		if !strings.Contains(written(doc), name) {
			t.Errorf("the %s report does not name the device", language)
		}
	}
}

// A device recorded as failed whose every test reads as a pass is refused, as is
// the reverse: one of the two would be wrong on paper.
func TestADeviceAndItsTestsHaveToAgree(t *testing.T) {
	t.Parallel()
	stored := y1564Run(t, y1564Config())
	stored.Verdict = string(modtypes.VerdictError)
	c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
	c.Devices[0].Verdict = modtypes.VerdictError
	c.End(campaign.Completed, i18n.Cause{}, at(30))
	_, err := runreport.BuildCampaign(
		c, func(string) (runstore.Record, error) { return stored, nil }, options(runreport.English))
	if !errors.Is(err, runreport.ErrInconsistent) {
		t.Errorf("BuildCampaign = %v, want ErrInconsistent", err)
	}
}

// A test that broke off at its second frame size keeps the first one's passing
// figures. Nothing in the report may call it a pass.
func TestATestThatBrokeOffIsNotAPass(t *testing.T) {
	t.Parallel()
	stored := y1564Run(t, y1564Config())
	var result struct {
		Status  string           `json:"status"`
		Verdict string           `json:"verdict"`
		Steps   []map[string]any `json:"steps"`
	}
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		t.Fatal(err)
	}
	result.Status, result.Verdict = "error", "error"
	result.Steps[0]["status"], result.Steps[0]["error"] = "failed", "Test execution failed"
	step, ok := result.Steps[0]["result"].(map[string]any)
	if !ok {
		t.Fatal("the fixture's step has no result")
	}
	step["verdict"] = "error"
	var err error
	if stored.Result, err = json.Marshal(result); err != nil {
		t.Fatal(err)
	}
	stored.Status, stored.Verdict = "error", "error"
	c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
	c.Devices[0].Verdict = modtypes.VerdictError
	c.End(campaign.Completed, i18n.Cause{}, at(30))
	doc, err := runreport.BuildCampaign(
		c, func(string) (runstore.Record, error) { return stored, nil }, options(runreport.English))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Verdict.Label != "NOT PASSED" || strings.Contains(written(doc), "[pass]") {
		t.Errorf("the report says PASS:\n%s", written(doc))
	}
}

// A run that is recorded as a pass, and has a frame size it did not run at or
// measured nothing at all, makes no report that calls its device one.
func TestADeviceDoesNotPassOnWhatWasNotMeasured(t *testing.T) {
	t.Parallel()
	missing := y1564Run(t, y1564Config())
	missing.Result = json.RawMessage(
		strings.Replace(string(missing.Result), `"frameSizes":[1518]`, `"frameSizes":[512,1518]`, 1))
	nothing := y1564Run(t, y1564Config())
	var result struct {
		Status  string           `json:"status"`
		Verdict string           `json:"verdict"`
		Steps   []map[string]any `json:"steps"`
	}
	if err := json.Unmarshal(nothing.Result, &result); err != nil {
		t.Fatal(err)
	}
	step, ok := result.Steps[0]["result"].(map[string]any)
	if !ok {
		t.Fatal("the fixture's step has no result")
	}
	delete(step, "data")
	var err error
	if nothing.Result, err = json.Marshal(result); err != nil {
		t.Fatal(err)
	}
	for what, stored := range map[string]runstore.Record{"a size left out": missing, "nothing measured": nothing} {
		c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.Tested, "Oslo"))
		if _, err = runreport.BuildCampaign(
			c, func(string) (runstore.Record, error) { return stored, nil }, options(runreport.English),
		); !errors.Is(err, runreport.ErrInconsistent) {
			t.Errorf("%s: %v, want ErrInconsistent", what, err)
		}
	}
}

// The results of many devices have a limit together. A device beyond it keeps its
// verdict, loses its figures, and the report says so.
func TestAReportHoldsOnlySoManyResults(t *testing.T) {
	t.Parallel()
	padded := func(size int) runstore.Record {
		r := y1564Run(t, y1564Config())
		r.Result = append(r.Result, strings.Repeat(" ", size-len(r.Result))...)
		return r
	}
	const mebibyte = 1 << 20
	full, over := padded(mebibyte), padded(mebibyte+1)
	names := []string{"1", "2", "3", "4", "5", "over"}
	devices := make([]campaign.DeviceResult, len(names))
	for i, name := range names {
		devices[i] = deviceIn(campaign.Tested, name)
		devices[i].RunID = name
	}
	doc, err := runreport.BuildCampaign(campaignOf(campaign.Completed, i18n.Cause{}, devices...),
		func(id string) (runstore.Record, error) {
			if id == "over" {
				return over, nil
			}
			return full, nil
		}, options(runreport.English))
	if err != nil {
		t.Fatal(err)
	}
	for i := range names {
		_, sections := inReport(t, doc, strconv.Itoa(i+1))
		left := strings.Contains(strings.Join(sections[0].Paragraphs, ""), "do not fit")
		if want := i >= 4; left != want || (len(sections) == 1) != want {
			t.Errorf(
				"device %d: %d sections, told that it does not fit: %v; want that %v",
				i+1,
				len(sections),
				left,
				want,
			)
		}
		if sections[0].Verdict.Label != "PASS" {
			t.Errorf("device %d says %s, want its recorded verdict", i+1, sections[0].Verdict.Label)
		}
	}
}

// A name in a script the fonts lack is printed as its codes. The report is made.
func TestADeviceNameTheFontsLack(t *testing.T) {
	t.Parallel()
	c := campaignOf(campaign.Completed, i18n.Cause{}, deviceIn(campaign.NoAnswer, "東京"))
	doc, err := runreport.BuildCampaign(c, runs(t), options(runreport.English))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = report.Render(doc); err != nil {
		t.Errorf("the report cannot be printed: %v", err)
	}
	if text := written(
		doc,
	); !strings.Contains(text, `\u{6771}\u{4EAC}`) &&
		!strings.Contains(text, `\u{6771}\u{4eac}`) {
		t.Errorf("the report does not name the device:\n%s", text)
	}
}
