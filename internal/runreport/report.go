// SPDX-License-Identifier: BUSL-1.1

// Package runreport turns a stored run into the report a customer is given.
//
// The report never says more than the run's record: a verdict is the recorded
// one, a figure this computer limited is called a lower bound, a limit that was
// not judged is not called met, and what a test does not show is quoted from
// docs/TEST_METHODS.md.
package runreport

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

var (
	// ErrNotReportable means the run measured nothing a report can show, such as
	// a reflector's.
	ErrNotReportable = errors.New("the run holds no test results")

	// ErrOtherVersion means the record's results are not in the form this
	// version writes. Reading them as if they were could print a missing figure
	// as 0.
	ErrOtherVersion = errors.New(
		"another version of Stem recorded this run, and this version cannot print its results; run the test again")

	// ErrTooLarge means the run holds more than a report can sensibly print.
	ErrTooLarge = errors.New("the run is too large for a report")

	// ErrInconsistent means the record calls a run or a test a pass that its own
	// tests, frame sizes or limits do not bear out.
	ErrInconsistent = errors.New("the run is recorded as a pass that its own results do not bear out")
)

// maxResultBytes bounds the work of a report. A test takes one to two kilobytes
// a frame size, so this is several hundred of them.
const maxResultBytes = 1 << 20

// Job is what the person making the report typed in. Stem checks none of it.
type Job struct {
	Customer   string
	Site       string
	Circuit    string
	Technician string
}

// Options are the choices made when a report is asked for.
type Options struct {
	Language Language
	Paper    report.Paper
	Job      Job
	// Fingerprint is that of the key the report will be signed with.
	Fingerprint string
}

// The statuses of a run and its tests that a report treats apart.
const (
	statusCompleted = "completed"
	statusPassed    = "passed"
	statusStopped   = "stopped"
	statusCancelled = "cancelled"
	statusSkipped   = "skipped"
)

// run is the part of a stored result a report reads.
type run struct {
	Error   string    `json:"error"`
	Message string    `json:"message"`
	Why     *i18n.Why `json:"why"`
	Steps   []step    `json:"steps"`
}

type step struct {
	TestType string                    `json:"testType"`
	Status   string                    `json:"status"`
	Config   map[string]map[string]any `json:"config"`
	Error    string                    `json:"error"`
	Failure  *i18n.Failure             `json:"failure"`
	Hint     string                    `json:"hint"`
	Result   *stepResult               `json:"result"`
}

type stepResult struct {
	Verdict  modtypes.Verdict  `json:"verdict"`
	Error    string            `json:"error"`
	Message  string            `json:"message"`
	Why      *i18n.Why         `json:"why"`
	Criteria modtypes.Criteria `json:"criteria"`
	Data     json.RawMessage   `json:"data"`
	// LinkFell is that the link became slower during the step: its figures are of two
	// links, and none of them can be judged.
	LinkFell        bool                   `json:"linkFell"`
	FarEndUnchecked bool                   `json:"farEndUnchecked"`
	DeviceProven    bool                   `json:"deviceProven"`
	PacketPath      *packetpath.PacketPath `json:"packetPath"`
	VLAN            *modtypes.TagResult    `json:"vlan"`
	DSCP            *modtypes.DSCPResult   `json:"dscp"`
}

// Build lays out the report of a stored run.
func Build(record runstore.Record, options Options) (report.Document, error) {
	if len(record.Result) > maxResultBytes {
		return report.Document{}, ErrTooLarge
	}
	var stored run
	if len(record.Result) > 0 {
		if err := json.Unmarshal(record.Result, &stored); err != nil {
			return report.Document{}, fmt.Errorf("decode the run's result: %w", err)
		}
	}
	if len(stored.Steps) == 0 {
		return report.Document{}, ErrNotReportable
	}
	if !record.LimitMarks {
		return report.Document{}, ErrOtherVersion
	}
	t, err := newTexts(options.Language)
	if err != nil {
		return report.Document{}, err
	}
	hash, err := recordHash(record)
	if err != nil {
		return report.Document{}, err
	}

	var tests []section
	for _, step := range stored.Steps {
		sections, stepErr := t.step(step)
		if stepErr != nil {
			return report.Document{}, fmt.Errorf("%s: %w", step.TestType, stepErr)
		}
		tests = append(tests, sections...)
	}
	verdict, err := t.runVerdict(record.Run, said{why: stored.Why, text: cmp.Or(stored.Error, stored.Message)}, tests)
	if err != nil {
		return report.Document{}, err
	}

	doc := report.Document{
		Paper:   options.Paper,
		Product: t.say("product"),
		Title:   t.say("title"),
		Creator: "Stem " + t.stored(record.StemVersion),
		Created: record.CompletedAt,
		Verdict: verdict,
		Footer:  t.say("footer"),
		PageLabel: func(page, pages int) string {
			return t.say("page", "page", strconv.Itoa(page), "pages", strconv.Itoa(pages))
		},
	}
	doc.Sections = append(doc.Sections, t.summary(tests))
	if job := t.job(options.Job); len(job.Fields) > 0 {
		doc.Sections = append(doc.Sections, job)
	}
	doc.Sections = append(doc.Sections, t.runDetails(record.Run, stored.Steps))
	for _, test := range tests {
		doc.Sections = append(doc.Sections, test.Section)
	}
	doc.Sections = append(doc.Sections, t.notShown(tests), t.signature(options.Fingerprint, hash))
	t.say("page", "page", "", "pages", "")
	return doc, t.err()
}

// recordHash is the SHA-256 of the run's file in the data directory.
func recordHash(record runstore.Record) (string, error) {
	data, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encode the run: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// section is one test, or one phase of a test, as the report shows it.
type section struct {
	report.Section

	name    string // what the test is called
	figure  string // its main figure, for the summary
	notShow string // what it does not show
	status  string
	verdict modtypes.Verdict // empty when it did not run
}

// maxBannerReasons is how many reasons the banner gives before it points to the
// sections of the rest.
const maxBannerReasons = 5

// runVerdict is the report's banner. It is a pass only if the record says so,
// the run was not cut short and every test in it passed. ended is why a run
// that was cut short ended.
func (t *texts) runVerdict(stored runstore.Run, ended said, tests []section) (*report.Verdict, error) {
	verdict := t.verdict(modtypes.Verdict(stored.Verdict), stored.Status, "")
	if verdict.Outcome == report.Pass {
		if stored.Status != statusCompleted ||
			slices.ContainsFunc(tests, func(s section) bool { return s.verdict != modtypes.VerdictPass }) {
			return nil, ErrInconsistent
		}
		verdict.Reason = t.say("reason.allPassed")
		return verdict, nil
	}
	var reasons []string
	if stored.Status == statusStopped || stored.Status == statusCancelled {
		reasons = append(reasons, t.reasonFor(nil, ended))
	}
	untold := 0
	for _, test := range tests {
		switch {
		case test.verdict == modtypes.VerdictPass || test.status == statusSkipped || test.Verdict.Reason == "":
		case len(reasons) == maxBannerReasons:
			untold++
		default:
			reasons = append(reasons, t.say("reason.test", "test", test.name, "reason", test.Verdict.Reason))
		}
	}
	if untold > 0 {
		reasons = append(reasons, t.say("reason.more", "count", strconv.Itoa(untold)))
	}
	verdict.Reason = strings.Join(reasons, "\n")
	return verdict, nil
}

// verdict draws a recorded verdict. Only a "pass" is a pass, and not of what was
// cut short.
func (t *texts) verdict(stored modtypes.Verdict, status, reason string) *report.Verdict {
	v := &report.Verdict{Outcome: report.Inconclusive, Reason: reason}
	switch {
	case status == statusStopped:
		v.Label = t.say("verdict.stopped")
	case status == statusCancelled:
		v.Label = t.say("verdict.cancelled")
	case status == statusSkipped:
		v.Label = t.say("verdict.notRun")
	case stored == modtypes.VerdictPass:
		v.Outcome, v.Label = report.Pass, t.say("verdict.pass")
	case stored == modtypes.VerdictFail:
		v.Outcome, v.Label = report.Fail, t.say("verdict.fail")
	case stored == modtypes.VerdictError:
		v.Outcome, v.Label = report.Fail, t.say("verdict.error")
	default:
		v.Label = t.say("verdict.inconclusive")
	}
	return v
}

func (t *texts) summary(tests []section) report.Section {
	table := report.Table{Columns: []string{t.say("column.test"), t.say("column.figure"), t.say("column.result")}}
	for _, test := range tests {
		table.Rows = append(table.Rows, report.Row{
			Cells:  []string{test.name, test.figure, test.Verdict.Label},
			Failed: test.Verdict.Outcome == report.Fail,
		})
	}
	return report.Section{Heading: t.say("section.summary"), Tables: []report.Table{table}}
}

func (t *texts) job(job Job) report.Section {
	section := report.Section{Heading: t.say("section.job")}
	for _, field := range []struct{ label, value string }{
		{"job.customer", job.Customer},
		{"job.site", job.Site},
		{"job.circuit", job.Circuit},
		{"job.technician", job.Technician},
	} {
		if value := strings.TrimSpace(field.value); value != "" {
			section.Fields = append(section.Fields, report.Field{Label: t.say(field.label), Value: value})
		}
	}
	section.Paragraphs = []string{t.say("job.note")}
	return section
}

func (t *texts) runDetails(stored runstore.Run, steps []step) report.Section {
	peer := t.say("notRecorded")
	if stored.Peer != "" {
		peer = t.peer(stored, steps)
	}
	section := report.Section{
		Heading:    t.say("section.run"),
		Paragraphs: append(t.pathsDiffer(steps), t.farEnd(steps)...),
		Fields: []report.Field{
			{Label: t.say("run.started"), Value: moment(stored.StartedAt)},
			{Label: t.say("run.ended"), Value: moment(stored.CompletedAt)},
			{Label: t.say("run.account"), Value: t.startedBy(stored)},
			{Label: t.say("run.interface"), Value: t.recorded(stored.Interface)},
			{Label: t.say("run.linkSpeed"), Value: t.linkSpeed(stored.LinkSpeed)},
			{Label: t.say("run.path"), Value: t.packetPaths(steps)},
			{Label: t.say("run.peer"), Value: peer},
		},
	}
	if proven(stored, steps) {
		section.Fields = append(section.Fields, t.certificate(stored))
	}
	section.Fields = append(section.Fields,
		report.Field{Label: t.say("run.version"), Value: t.say("run.versionValue",
			"version", t.recorded(stored.StemVersion), "commit", t.recorded(stored.StemCommit))},
		report.Field{Label: t.say("run.id"), Value: t.stored(stored.ID)},
	)
	return section
}

// peer is where the run was sent, and how sure it is of the reflector there.
func (t *texts) peer(stored runstore.Run, steps []step) string {
	text := "run.peerValue"
	if proven(stored, steps) {
		text = "run.peerPaired"
	}
	return t.say(text, "peer", t.stored(stored.Peer), "port", t.peerPorts(stored, steps))
}

// peerPorts is where the frames went: the two-way test has a port of its own.
func (t *texts) peerPorts(stored runstore.Run, steps []step) string {
	port, twoWay := strconv.Itoa(int(stored.PeerPort)), strconv.Itoa(refsession.TwoWayPort)
	isTwoWay := func(s step) bool { return s.TestType == twoWayTest }
	switch {
	case !slices.ContainsFunc(steps, isTwoWay):
		return port
	case !slices.ContainsFunc(steps, func(s step) bool { return !isTwoWay(s) }):
		return twoWay
	default:
		return t.say("run.peerPorts", "port", port, "twoWay", twoWay)
	}
}

func (t *texts) certificate(stored runstore.Run) report.Field {
	return report.Field{Label: t.say("run.certificate"), Value: t.stored(stored.Fingerprint)}
}

// proven is whether the paired reflector proved itself before every test that measured
// something. The certificate alone only says which one the run asked for.
func proven(stored runstore.Run, steps []step) bool {
	measured := slices.DeleteFunc(slices.Clone(steps), func(s step) bool {
		return s.Result == nil || isNull(s.Result.Data)
	})
	return stored.Fingerprint != "" && len(measured) > 0 &&
		!slices.ContainsFunc(measured, func(s step) bool { return !s.Result.DeviceProven })
}

func moment(at time.Time) string { return at.Format("2006-01-02 15:04:05 UTC-07:00") }

func (t *texts) recorded(value string) string {
	if value == "" {
		return t.say("notRecorded")
	}
	return t.stored(value)
}

// linkSpeed is the speed the run paced against, who gave it and what made the link carry
// less: a figure that somebody typed in is no evidence of what it carries.
func (t *texts) linkSpeed(speed linkspeed.Speed) string {
	text := t.say("run.linkSpeed."+string(speed.Source), "mbps", strconv.FormatFloat(speed.Mbps, 'f', -1, 64))
	if speed.PortMbps > 0 {
		text += "; " + t.say("run.linkPort", "mbps", strconv.FormatFloat(speed.PortMbps, 'f', -1, 64))
	}
	var why []string
	if speed.Limit != "" {
		why = append(why, t.say("run.linkLimit."+string(speed.Limit)))
	}
	if speed.TagBytes > 0 {
		why = append(why, t.say("run.linkTag", "bytes", strconv.Itoa(speed.TagBytes)))
	}
	if len(why) == 0 {
		return text
	}
	return text + ". " + strings.Join(why, " ")
}

// farEnd says of which tests nobody asked how fast the reflector's link is.
func (t *texts) farEnd(steps []step) []string {
	measured, unchecked := 0, 0
	for _, s := range steps {
		if s.Result == nil {
			continue
		}
		measured++
		if s.Result.FarEndUnchecked {
			unchecked++
		}
	}
	switch unchecked {
	case 0:
		return nil
	case measured:
		return []string{t.say("run.farEndUnchecked")}
	default:
		return []string{t.say("run.farEndPartlyUnchecked")}
	}
}

// startedBy is who asked for the run, and the API token it was asked for with.
func (t *texts) startedBy(stored runstore.Run) string {
	account := t.recorded(stored.StartedBy)
	if stored.APIToken == "" {
		return account
	}
	return t.say("run.byToken", "account", account, "token", t.stored(stored.APIToken))
}

// packetPath names the way the frames took through this computer, as the result page does.
func (t *texts) packetPath(path packetpath.PacketPath) string {
	switch path.Path {
	case packetpath.PathXDP:
		if path.XDPAttach == nil {
			return "XDP"
		}
		frames := t.say("path.copy")
		if path.ZeroCopy {
			frames = t.say("path.zeroCopy")
		}
		return "XDP (" + t.say("path."+string(*path.XDPAttach)) + ", " + frames + ")"
	case packetpath.PathAFPacket:
		return "AF_PACKET"
	case packetpath.PathNone:
	}
	return t.say("notRecorded")
}

// pathsDiffer is the note that the tests of a run cannot be compared, if they took
// different paths.
func (t *texts) pathsDiffer(steps []step) []string {
	paths := make([]*packetpath.PacketPath, len(steps))
	for i, step := range steps {
		if step.Result != nil {
			paths[i] = step.Result.PacketPath
		}
	}
	if !packetpath.Differ(paths) {
		return nil
	}
	return []string{t.say("run.pathsDiffer")}
}

func (t *texts) packetPaths(steps []step) string {
	var paths []string
	for _, step := range steps {
		if step.Result == nil || step.Result.PacketPath == nil {
			continue
		}
		name := t.packetPath(*step.Result.PacketPath)
		if !slices.Contains(paths, name) {
			paths = append(paths, name)
		}
	}
	return t.recorded(strings.Join(paths, ", "))
}

func (t *texts) notShown(tests []section) report.Section {
	section := report.Section{Heading: t.say("section.notShown")}
	for _, test := range tests {
		field := report.Field{Label: test.name, Value: test.notShow}
		if !slices.Contains(section.Fields, field) {
			section.Fields = append(section.Fields, field)
		}
	}
	section.Paragraphs = []string{t.common("Traffic"), t.common("Round trips")}
	return section
}

func (t *texts) signature(fingerprint, hash string) report.Section {
	return report.Section{
		Heading:      t.say("section.signature"),
		WithPrevious: true,
		Fields: []report.Field{
			{Label: t.say("signature.by"), Value: t.say("signature.byValue")},
			{Label: t.say("signature.fingerprint"), Value: fingerprint},
			{Label: t.say("signature.record"), Value: hash},
			{Label: t.say("signature.check"), Value: t.say("signature.checkValue")},
		},
		Paragraphs: []string{t.say("signature.note")},
	}
}
