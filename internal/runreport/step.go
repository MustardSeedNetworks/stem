// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"bytes"
	"cmp"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// phase is one test as docs/TEST_METHODS.md describes it. Most test types are
// one; Y.1564 and MEF service activation are a configuration test and then a
// performance test.
type phase struct {
	testType string
	settings []setting
	// part names the phase's half of a stored result that holds two.
	part string
	show func(p *page, rows []row) error
}

// row is one measurement of a step: one frame size, one mix, or all there is.
type row struct {
	size string // "1518 bytes" or "IMIX", or empty when the step has one row
	data json.RawMessage
}

// sizeRow is a measurement as a step that ran several frame sizes stores it.
type sizeRow struct {
	FrameSize    uint32           `json:"frameSize"`
	Mix          string           `json:"mix"`
	AvgFrameSize float64          `json:"avgFrameSize"`
	Note         string           `json:"note"`
	Verdict      modtypes.Verdict `json:"verdict"`
	Reason       string           `json:"reason"`
	Data         json.RawMessage  `json:"data"`
}

// page is the section of a phase while it is being written.
type page struct {
	*texts

	section  section
	criteria modtypes.Criteria
	// judged is false when the step ended in an error: nothing was judged then,
	// whatever its figures say.
	judged bool
	// verdict and reason are what the phase's own measurements conclude, for a
	// step whose stored verdict covers two phases.
	verdict modtypes.Verdict
	reason  string
	misses  []miss
}

// step is the sections of one test of the run.
func (t *texts) step(stored step) ([]section, error) {
	phases := phasesOf(stored.TestType)
	if len(phases) == 0 {
		return nil, ErrOtherVersion
	}
	var sections []section
	previous := modtypes.VerdictPass
	for _, phase := range phases {
		p := &page{texts: t, verdict: modtypes.VerdictPass}
		p.section = section{
			name: t.say("test." + phase.testType), status: stored.Status,
			notShow: t.say("notShown", "what", lowerFirst(t.method(phase.testType, "Not"))),
			figure:  t.say("figure.none"),
		}
		p.section.Heading = p.section.name
		p.describe(phase, stored)
		if err := p.fill(phase, stored, previous); err != nil {
			return nil, err
		}
		previous = p.section.verdict
		sections = append(sections, p.section)
	}
	return sections, nil
}

func lowerFirst(text string) string {
	if text == "" {
		return ""
	}
	return strings.ToLower(text[:1]) + text[1:]
}

func (p *page) describe(phase phase, stored step) {
	p.field("field.method", p.method(phase.testType, "Sends"))
	p.field("field.verdict", p.method(phase.testType, "Verdict"))
	p.field("field.standard", p.method(phase.testType, "Standard"))
	for _, setting := range phase.settings {
		if value, ok := setting.value(p.texts, stored.Config); ok {
			p.field("setting."+cmp.Or(setting.label, setting.name), value)
		}
	}
}

func (p *page) field(label, value string) {
	p.section.Fields = append(p.section.Fields, report.Field{Label: p.say(label), Value: value})
}

func (p *page) note(text string) { p.section.Paragraphs = append(p.section.Paragraphs, text) }

func (p *page) table(title string, rows []report.Row, columns ...string) {
	table := report.Table{Title: title, Rows: rows}
	for _, column := range columns {
		table.Columns = append(table.Columns, p.say("column."+column))
	}
	p.section.Tables = append(p.section.Tables, table)
}

// fill writes the phase's measurements and its verdict.
func (p *page) fill(phase phase, stored step, previous modtypes.Verdict) error {
	if stored.Result == nil {
		return p.conclude("", stored.Error)
	}
	result := stored.Result
	reason := result.Error
	if reason == "" {
		reason = result.Message
	}
	p.criteria = result.Criteria
	p.judged = result.Verdict != modtypes.VerdictError

	rows, err := rowsOf(p.texts, result.Data)
	if err != nil {
		return err
	}
	if phase.part != "" {
		if rows, err = partRows(rows, phase.part); err != nil {
			return err
		}
		if len(rows) == 0 && previous != modtypes.VerdictPass {
			p.section.Verdict = p.texts.verdict("", statusSkipped, p.say("reason.phaseNotRun"))
			return nil
		}
	}
	if len(rows) == 0 {
		return p.conclude(result.Verdict, reason)
	}
	if err = phase.show(p, rows); err != nil {
		return err
	}
	if phase.part == "" {
		return p.conclude(result.Verdict, reason)
	}
	return p.conclude(p.verdict, p.reason)
}

// conclude gives the section its verdict. The reason is the limits that were
// missed when they are known, and otherwise what the run recorded.
func (p *page) conclude(verdict modtypes.Verdict, reason string) error {
	p.section.verdict = verdict
	text := ""
	if verdict != modtypes.VerdictPass {
		if text = p.missed(); verdict != modtypes.VerdictFail || text == "" {
			text = p.recordedReason(reason)
		}
	}
	p.section.Verdict = p.texts.verdict(verdict, p.section.status, text)
	return nil
}

// noCriteria is the reason recorded for every test that has no limits, common
// enough to have a text of its own in each language.
const noCriteria = "measured, with no acceptance criteria to judge it against"

// recordedReason is a reason as the run recorded it. Stem records them in
// English, so another language says that it is quoting.
func (p *page) recordedReason(reason string) string {
	if reason == "" {
		return p.say("reason.none")
	}
	if _, after, sized := strings.Cut(reason, ": "); reason == noCriteria || sized && after == noCriteria {
		return p.say("reason.noCriteria")
	}
	return p.say("reason.recorded", "reason", sentence(reason))
}

// judge adds a measurement's own judgement to those of its phase.
func (p *page) judge(size string, measured modtypes.Judged) {
	judgement := measured.Judge()
	overall := modtypes.OverallVerdict(p.verdict, judgement.Verdict)
	if overall != p.verdict {
		p.verdict, p.reason = overall, judgement.Reason
		if size != "" {
			p.reason = size + ": " + judgement.Reason
		}
	}
}

// rowsOf is a step's measurements, one for each frame size if it ran several.
func rowsOf(t *texts, data json.RawMessage) ([]row, error) {
	if isNull(data) {
		return nil, nil
	}
	var sizes []sizeRow
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&sizes); err != nil || len(sizes) == 0 || sizes[0].Verdict == "" {
		return []row{{data: data}}, nil
	}
	rows := make([]row, 0, len(sizes))
	for _, size := range sizes {
		if isNull(size.Data) {
			continue
		}
		name := t.bytes(size.FrameSize)
		if size.Mix != "" {
			name = t.say("mix", "name", size.Mix, "mean", t.figure(size.AvgFrameSize, 0, nearest))
		}
		rows = append(rows, row{size: name, data: size.Data})
	}
	return rows, nil
}

func isNull(data json.RawMessage) bool {
	return len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

// partRows is one phase's half of each measurement that has it. A half that
// sent nothing after a failed first half was never run.
func partRows(rows []row, part string) ([]row, error) {
	var parts []row
	for _, whole := range rows {
		var halves map[string]json.RawMessage
		if err := json.Unmarshal(whole.data, &halves); err != nil {
			return nil, ErrOtherVersion
		}
		half, ok := halves[part]
		if !ok {
			return nil, ErrOtherVersion
		}
		var sent struct{ FramesTx *uint64 }
		if isNull(half) || json.Unmarshal(half, &sent) == nil && sent.FramesTx != nil && *sent.FramesTx == 0 {
			continue
		}
		parts = append(parts, row{size: whole.size, data: half})
	}
	return parts, nil
}

// decode reads a stored measurement into the type this version writes for it,
// and refuses one that does not match it field for field: a field that is
// missing would otherwise read as 0, and print as a perfect result.
func decode[T any](data json.RawMessage) (T, error) {
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return value, ErrOtherVersion
	}
	again, err := json.Marshal(value)
	if err != nil {
		return value, err
	}
	var before, after any
	if err = json.Unmarshal(data, &before); err != nil {
		return value, err
	}
	if err = json.Unmarshal(again, &after); err != nil {
		return value, err
	}
	if !reflect.DeepEqual(before, after) {
		return value, ErrOtherVersion
	}
	return value, nil
}

// setting is a value of the test's configuration, by its name there.
type setting struct {
	block string
	name  string
	label string // of its texts, when it is not name
	unit  string
	// fallback is what 0 stands for: the test's default, which the record does
	// not hold. Without it 0 is a value like any other.
	fallback bool
}

func (s setting) value(t *texts, config map[string]map[string]any) (string, bool) {
	block, ok := config[s.block]
	if !ok {
		return t.say("notRecorded"), true
	}
	value, ok := block[s.name].(float64)
	if !ok {
		return "", false
	}
	if value == 0 && s.fallback {
		return t.say("setting.default"), true
	}
	if s.name == "frameSize" || s.name == "mss" {
		return t.unit(strconv.FormatFloat(value, 'f', -1, 64), s.unit), true
	}
	_, fraction, _ := strings.Cut(strconv.FormatFloat(value, 'f', -1, 64), ".")
	return t.unit(t.fixed(value, len(fraction)), s.unit), true
}
