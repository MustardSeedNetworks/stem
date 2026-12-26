// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// ErrNotEnded means the campaign is still to come or still running.
var ErrNotEnded = errors.New("the campaign has not ended")

// maxCampaignBytes bounds the results that one report prints, over all devices.
// Beyond it a device keeps its verdict and loses its figures.
const maxCampaignBytes = 4 * maxResultBytes

// deviceReport is what the report of a campaign says of one device. Headings
// call it by its number: its name is typed text, and could be a verdict, so it
// is printed under the verdict and never above it.
type deviceReport struct {
	campaign.DeviceResult

	number string

	about report.Section
	tests []section
}

// BuildCampaign lays out the report of a campaign that has ended. run reads the
// stored run of a device. One that has been deleted, or that this version
// cannot print, costs that device its figures and not the report: what the
// device came to is in the campaign's own record.
func BuildCampaign(
	c campaign.Campaign, run func(id string) (runstore.Record, error), options Options,
) (report.Document, error) {
	if c.Status == campaign.Scheduled || c.Status == campaign.Running {
		return report.Document{}, ErrNotEnded
	}
	t, err := newTexts(options.Language)
	if err != nil {
		return report.Document{}, err
	}
	devices := make([]deviceReport, len(c.Devices))
	room := maxCampaignBytes
	var tests []section
	for i, device := range c.Devices {
		if devices[i], err = t.device(i+1, device, run, &room); err != nil {
			return report.Document{}, fmt.Errorf("%s: %w", device.Name, err)
		}
		tests = append(tests, devices[i].tests...)
	}
	verdict, err := t.campaignVerdict(c)
	if err != nil {
		return report.Document{}, err
	}
	signature, err := t.campaignSignature(c, options.Fingerprint)
	if err != nil {
		return report.Document{}, err
	}

	created := c.EndedAt
	if created.IsZero() {
		created = c.StartAt
	}
	doc := report.Document{
		Paper:   options.Paper,
		Product: t.say("product"),
		Title:   t.say("campaign.title"),
		Creator: "Stem " + c.StemVersion,
		Created: created,
		Verdict: verdict,
		Footer:  t.say("campaign.footer"),
		PageLabel: func(page, pages int) string {
			return t.say("page", "page", strconv.Itoa(page), "pages", strconv.Itoa(pages))
		},
		Sections: []report.Section{t.campaignSummary(devices)},
	}
	if job := t.job(options.Job); len(job.Fields) > 0 {
		doc.Sections = append(doc.Sections, job)
	}
	doc.Sections = append(doc.Sections, t.campaignDetails(c))
	for _, device := range devices {
		doc.Sections = append(doc.Sections, device.about)
		for _, test := range device.tests {
			doc.Sections = append(doc.Sections, test.Section)
		}
	}
	doc.Sections = append(doc.Sections, t.notShown(tests), signature)
	t.say("page", "page", "", "pages", "")
	return doc, t.err()
}

// campaignVerdict is the report's banner: a pass only if the campaign is
// recorded as one, got to its end, and tested and passed every device.
func (t *texts) campaignVerdict(c campaign.Campaign) (*report.Verdict, error) {
	passed := 0
	for _, d := range c.Devices {
		if d.State == campaign.Tested && d.Verdict == modtypes.VerdictPass {
			passed++
		}
	}
	if c.Verdict == modtypes.VerdictPass {
		if c.Status != campaign.Completed || passed != len(c.Devices) || passed == 0 {
			return nil, ErrInconsistent
		}
		return t.verdict(c.Verdict, statusCompleted, t.say("campaign.allPassed")), nil
	}
	reason := t.say("campaign.passed", "passed", strconv.Itoa(passed), "devices", strconv.Itoa(len(c.Devices)))
	if c.Reason != "" {
		reason = t.reasonFor(c.Failure, said{why: c.Why, text: c.Reason}) + "\n" + reason
	}
	verdict := t.verdict(c.Verdict, statusCompleted, reason)
	switch c.Status {
	case campaign.Cancelled:
		verdict.Outcome, verdict.Label = report.Inconclusive, t.say("verdict.cancelled")
	case campaign.Interrupted:
		verdict.Outcome, verdict.Label = report.Inconclusive, t.say("campaign.state.interrupted")
	case campaign.Missed:
		verdict.Outcome, verdict.Label = report.Inconclusive, t.say("verdict.notRun")
	case campaign.Completed, campaign.Running, campaign.Scheduled:
		// A device without a result is no error of the campaign's.
		if c.Verdict == modtypes.VerdictError {
			verdict.Label = t.say("campaign.notPassed")
		}
	}
	return verdict, nil
}

// device is what the campaign recorded of one device, and its tests as its
// stored run has them.
func (t *texts) device(
	number int, d campaign.DeviceResult, run func(id string) (runstore.Record, error), room *int,
) (deviceReport, error) {
	entry := deviceReport{DeviceResult: d, number: strconv.Itoa(number)}
	entry.about = report.Section{
		Heading: t.say("campaign.device", "number", entry.number),
		Verdict: t.deviceVerdict(d),
		Fields: []report.Field{
			{Label: t.say("campaign.name"), Value: t.stored(d.Name)},
			{Label: t.say("campaign.column.address"), Value: t.stored(d.Address) + ":" + strconv.Itoa(int(d.Port))},
		},
	}
	if d.Probes > 0 {
		entry.field(t.say("campaign.probes"), strconv.Itoa(d.Probes))
	}
	if !d.StartedAt.IsZero() {
		entry.field(t.say("run.started"), moment(d.StartedAt))
	}
	if !d.EndedAt.IsZero() {
		entry.field(t.say("run.ended"), moment(d.EndedAt))
	}
	if d.RunID == "" {
		return entry, nil
	}
	entry.field(t.say("run.id"), t.stored(d.RunID))
	record, err := run(d.RunID)
	if errors.Is(err, runstore.ErrNotFound) {
		entry.about.Paragraphs = []string{t.say("campaign.runDeleted")}
		return entry, nil
	}
	if err != nil {
		return entry, fmt.Errorf("read the run: %w", err)
	}
	verdictDiffers := d.State == campaign.Tested &&
		modtypes.OverallVerdict(modtypes.Verdict(record.Verdict)) != d.Verdict
	if verdictDiffers || record.Peer != d.Address {
		return entry, ErrInconsistent
	}
	if len(record.Result) > min(maxResultBytes, *room) {
		entry.about.Paragraphs = []string{t.say("campaign.runTooLarge")}
		return entry, nil
	}
	*room -= len(record.Result)
	return entry, t.deviceTests(&entry, record)
}

func (d *deviceReport) field(label, value string) {
	d.about.Fields = append(d.about.Fields, report.Field{Label: label, Value: value})
}

// deviceTests adds the tests of a device's run, or says why they are left out.
func (t *texts) deviceTests(entry *deviceReport, record runstore.Record) error {
	var stored run
	if err := json.Unmarshal(record.Result, &stored); err != nil {
		return fmt.Errorf("decode the run's result: %w", err)
	}
	if record.LinkSpeed.Mbps == 0 {
		entry.about.Paragraphs = []string{t.say("campaign.runOtherVersion")}
		return nil
	}
	hash, err := recordHash(record)
	if err != nil {
		return err
	}
	if proven(record.Run, stored.Steps) {
		entry.about.Fields = append(entry.about.Fields, t.certificate(record.Run))
	}
	entry.field(t.say("run.linkSpeed"), t.linkSpeed(record.LinkSpeed))
	entry.field(t.say("run.path"), t.packetPaths(stored.Steps))
	entry.field(t.say("signature.record"), hash)
	var tests []section
	for _, step := range stored.Steps {
		sections, stepErr := t.step(step)
		if errors.Is(stepErr, ErrOtherVersion) {
			entry.about.Paragraphs = []string{t.say("campaign.runOtherVersion")}
			return nil
		}
		if stepErr != nil {
			return fmt.Errorf("%s: %w", step.TestType, stepErr)
		}
		tests = append(tests, sections...)
	}
	for i := range tests {
		tests[i].Heading = t.say("campaign.test", "number", entry.number, "test", tests[i].name)
	}
	// The device and its tests have to say the same, in either direction.
	allPassed := !slices.ContainsFunc(tests, func(s section) bool { return s.Verdict.Outcome != report.Pass })
	if entry.State == campaign.Tested && allPassed != (entry.Verdict == modtypes.VerdictPass) {
		return ErrInconsistent
	}
	entry.about.Paragraphs = append(t.pathsDiffer(stored.Steps), t.farEnd(stored.Steps)...)
	entry.tests = tests
	return nil
}

// deviceVerdict draws what a device came to. Only a device that was tested and
// passed is a pass.
func (t *texts) deviceVerdict(d campaign.DeviceResult) *report.Verdict {
	reason := ""
	if d.Verdict != modtypes.VerdictPass {
		reason = t.reasonFor(d.Failure, said{why: d.Why, text: d.Reason})
		if d.State == campaign.NotRun && d.Failure != nil {
			reason = t.nextStep(*d.Failure, reason)
		}
		if _, known := t.methods.tests[d.FailedTest]; known && (d.Failure != nil || d.Why != nil) {
			reason = t.say("reason.test", "test", t.say("test."+d.FailedTest), "reason", reason)
		}
	}
	verdict := t.verdict(d.Verdict, statusCompleted, reason)
	if d.State == campaign.Tested {
		return verdict
	}
	if verdict.Outcome == report.Pass {
		verdict.Outcome = report.Inconclusive
	}
	verdict.Label = t.say("campaign.state." + string(d.State))
	return verdict
}

func (t *texts) campaignSummary(devices []deviceReport) report.Section {
	table := report.Table{Columns: []string{
		t.say("campaign.column.device"), t.say("campaign.column.address"), t.say("column.result"),
	}}
	for _, d := range devices {
		table.Rows = append(table.Rows, report.Row{
			Cells: []string{
				d.number + ". " + t.stored(d.Name),
				t.stored(d.Address) + ":" + strconv.Itoa(int(d.Port)),
				d.about.Verdict.Label,
			},
			Failed: d.about.Verdict.Outcome == report.Fail,
		})
	}
	return report.Section{
		Heading:    t.say("section.summary"),
		Tables:     []report.Table{table},
		Paragraphs: []string{t.say("campaign.addressOnly")},
	}
}

func (t *texts) campaignDetails(c campaign.Campaign) report.Section {
	fields := []report.Field{{Label: t.say("campaign.startAt"), Value: moment(c.StartAt)}}
	if !c.StartedAt.IsZero() {
		fields = append(fields, report.Field{Label: t.say("run.started"), Value: moment(c.StartedAt)})
	}
	ended := t.say("notRecorded")
	if !c.EndedAt.IsZero() {
		ended = moment(c.EndedAt)
	}
	startedBy := t.startedBy(runstore.Run{StartedBy: c.StartedBy, APIToken: c.APIToken})
	return report.Section{
		Heading: t.say("campaign.details"),
		Fields: append(fields,
			report.Field{Label: t.say("run.ended"), Value: ended},
			report.Field{Label: t.say("run.account"), Value: startedBy},
			report.Field{Label: t.say("run.interface"), Value: t.recorded(t.stored(c.Interface))},
			report.Field{Label: t.say("run.version"), Value: t.say("run.versionValue",
				"version", t.recorded(t.stored(c.StemVersion)), "commit", t.recorded(t.stored(c.StemCommit)))},
			report.Field{Label: t.say("campaign.id"), Value: t.stored(c.ID)},
		),
		Paragraphs: []string{t.say("campaign.inTurn")},
	}
}

// campaignSignature is a run report's, over the campaign's record. The hash of
// each run it prints stands with its device.
func (t *texts) campaignSignature(c campaign.Campaign, fingerprint string) (report.Section, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return report.Section{}, fmt.Errorf("encode the campaign: %w", err)
	}
	sum := sha256.Sum256(data)
	signature := t.signature(fingerprint, hex.EncodeToString(sum[:]))
	for i := range signature.Fields {
		switch signature.Fields[i].Label {
		case t.say("signature.record"):
			signature.Fields[i].Label = t.say("campaign.record")
		case t.say("signature.by"):
			signature.Fields[i].Value = t.say("campaign.signedBy")
		}
	}
	return signature, nil
}
