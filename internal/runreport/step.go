// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"bytes"
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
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
	size    string // "1518 bytes" or "IMIX", or empty when the step has one row
	verdict modtypes.Verdict
	data    json.RawMessage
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

// gap is a frame size the step was asked for and a phase has no measurement of.
type gap struct{ size string }

// page is the section of a phase while it is being written.
type page struct {
	*texts

	section  section
	criteria modtypes.Criteria
	// judged is false when the step ended in an error or its link became slower: nothing
	// was judged then, whatever its figures say.
	judged bool
	// verdict and reason are what the phase's own measurements conclude, for a
	// step whose stored verdict covers two phases.
	verdict modtypes.Verdict
	reason  said
	// failure is what ended the step, by its code, if it has one.
	failure *i18n.Failure
	misses  []miss
	placed  string // the text that says where a miss was, if it is not "miss.at"
	// gaps are the frame sizes the phase has no measurement of. What the others
	// did does not speak for them.
	gaps []gap
	// worst is the worst result the section shows.
	worst outcome
}

// said is why something is no pass.
type said struct {
	why  *i18n.Why // nil when only its text is known
	text string    // as recorded, in English
	size string    // the frame size it is about, as the report writes it
}

// step is the sections of one test of the run. A section says that its phase
// passed only when the record bears it out: the step is recorded as passed, or
// its other phase is what kept it from passing.
func (t *texts) step(stored step) ([]section, error) {
	phases := phasesOf(stored.TestType)
	if len(phases) == 0 {
		return nil, ErrOtherVersion
	}
	rows, gaps := t.measurements(stored)
	verdict, reason := stored.concluded()
	if verdict == modtypes.VerdictPass && (stored.Status != statusPassed || !stored.keptMarks()) {
		return nil, ErrInconsistent
	}
	pages := make([]*page, 0, len(phases))
	previous := modtypes.VerdictPass
	for _, phase := range phases {
		p := &page{
			texts:   t,
			verdict: modtypes.VerdictPass,
			judged:  verdict != modtypes.VerdictError && !stored.linkFell(),
		}
		p.section = section{
			name: t.say("test." + phase.testType), status: stored.Status,
			notShow: t.say("notShown", "what", lowerFirst(t.method(phase.testType, "Not"))),
			figure:  t.say("figure.none"),
		}
		p.section.Heading = p.section.name
		measured := rows
		if phase.part != "" {
			var err error
			if measured, p.gaps, err = partRows(rows, phase.part); err != nil {
				return nil, err
			}
		}
		p.gaps = append(p.gaps, gaps...)
		p.describe(phase, stored)
		if err := p.fill(phase, stored, measured, previous); err != nil {
			return nil, err
		}
		previous = p.section.verdict
		pages = append(pages, p)
	}
	allPassed := !slices.ContainsFunc(pages, func(p *page) bool { return p.section.verdict != modtypes.VerdictPass })
	sections := make([]section, 0, len(pages))
	for _, p := range pages {
		if allPassed && verdict != modtypes.VerdictPass {
			p.conclude(verdict, reason)
		}
		sections = append(sections, p.section)
	}
	return sections, nil
}

// concluded is the verdict the step is recorded with, and why it is not a pass.
// A step with no result has no verdict.
func (s step) concluded() (modtypes.Verdict, said) {
	if s.Result == nil {
		return "", said{text: s.Error}
	}
	if s.Hint != "" { // the operating system's cause, which the result has only in raw form
		return s.Result.Verdict, said{text: s.Error}
	}
	return s.Result.Verdict, said{why: s.Result.Why, text: cmp.Or(s.Result.Error, s.Result.Message, s.Error)}
}

func (s step) linkFell() bool { return s.Result != nil && s.Result.LinkFell }

// keptMarks says that the frames came back with the VLAN tag and the DSCP value that they
// were given, if any.
func (s step) keptMarks() bool {
	if s.Result == nil {
		return true
	}
	tag, dscp := s.Result.VLAN, s.Result.DSCP
	return (tag == nil || tag.Limit.State == modtypes.Met) && (dscp == nil || dscp.Limit.State == modtypes.Met)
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
	if stored.Result != nil && stored.Result.PacketPath != nil {
		p.field("run.path", p.packetPath(*stored.Result.PacketPath))
	}
	if stored.Result != nil && stored.Result.VLAN != nil {
		p.field("field.vlan", p.say("vlan.sent", "tag", p.tag(stored.Result.VLAN.Sent)))
	}
	if stored.Result != nil && stored.Result.DSCP != nil {
		p.field("field.dscp", p.say("dscp.sent", "value", strconv.Itoa(int(stored.Result.DSCP.Sent))))
	}
	if names := p.gapNames(); names != "" && stored.Status != statusSkipped {
		p.field("field.noResult", names)
	}
}

// gapNames names the phase's gaps, except the only measurement of a step that
// ran no frame sizes, which has no name.
func (p *page) gapNames() string {
	var names []string
	for _, gap := range p.gaps {
		if gap.size != "" {
			names = append(names, gap.size)
		}
	}
	return strings.Join(names, ", ")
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
func (p *page) fill(phase phase, stored step, rows []row, previous modtypes.Verdict) error {
	verdict, reason := stored.concluded()
	p.failure = stored.Failure
	if stored.Result != nil {
		p.criteria = stored.Result.Criteria
	}
	if phase.part != "" && len(rows) == 0 && p.judged && previous != modtypes.VerdictPass {
		p.section.Verdict = p.texts.verdict("", statusSkipped, p.say("reason.phaseNotRun"))
		return nil
	}
	if len(rows) > 0 {
		if err := phase.show(p, rows); err != nil {
			return err
		}
	}
	if stored.Result != nil {
		p.marks(*stored.Result)
	}
	// The verdict of a step with two phases does not say which of them it is
	// about, so each is judged on its own measurements. An error is about both:
	// what was left out may belong to either.
	if phase.part != "" && len(rows) > 0 && p.judged {
		verdict, reason = p.verdict, p.reason
		if len(p.gaps) > 0 && stored.Result.Verdict != modtypes.VerdictPass {
			p.concludePartly(verdict, reason, previous)
			return nil
		}
	}
	if verdict == modtypes.VerdictPass && (p.worst != met || len(rows) == 0 || len(p.gaps) > 0) {
		return ErrInconsistent
	}
	p.conclude(verdict, reason)
	return nil
}

// marks writes the tag and the DSCP value of the frames, where the run set them.
func (p *page) marks(result stepResult) {
	if result.VLAN != nil {
		p.vlan(*result.VLAN)
	}
	if result.DSCP != nil {
		p.dscp(*result.DSCP)
	}
}

// concludePartly gives its verdict to a phase that did not run at every frame
// size. Whatever it did at the others, it is not a pass.
func (p *page) concludePartly(verdict modtypes.Verdict, reason said, previous modtypes.Verdict) {
	missing := p.say("reason.sizesNotRun", "sizes", p.gapNames())
	if previous != modtypes.VerdictPass {
		missing += " " + p.say("reason.phaseNotRun")
	}
	if verdict != modtypes.VerdictPass {
		p.conclude(verdict, reason)
		p.section.Verdict.Reason += " " + missing
		return
	}
	p.conclude(modtypes.VerdictInconclusive, said{})
	p.section.Verdict.Reason = missing
}

// conclude gives the section its verdict. The reason is the limits that were
// missed when they are known, and otherwise what the run recorded.
func (p *page) conclude(verdict modtypes.Verdict, reason said) {
	p.section.verdict = verdict
	text := ""
	switch {
	case p.section.status == statusSkipped:
		text = p.say("reason.skipped")
	case p.section.status == statusCancelled:
		text = p.say("reason.cancelled")
	case verdict == modtypes.VerdictPass:
	case verdict == modtypes.VerdictFail && len(p.misses) > 0:
		text = p.missed()
	default:
		text = p.reasonFor(p.failure, reason)
	}
	// Part of a test's figures is not its main figure.
	if verdict == "" || verdict == modtypes.VerdictError || len(p.gaps) > 0 {
		p.section.figure = p.say("figure.none")
	}
	p.section.Verdict = p.texts.verdict(verdict, p.section.status, text)
}

// reasonFor is what failure, or else reason, says in the report's language. Values can come
// from another device, so they are made safe to print. What has no code, or one of a later
// version, keeps the recorded text.
func (t *texts) reasonFor(failure *i18n.Failure, reason said) string {
	if failure != nil {
		if text, err := failure.Text(t.locale); err == nil {
			return t.stored(text.Message)
		}
	}
	if reason.why == nil {
		return t.recordedReason(reason.text)
	}
	why := *reason.why
	if why.Is(i18n.NoCriteria) {
		// That holds at every size.
		why.FrameSize, why.Mix, reason.size = 0, "", ""
	}
	text, err := why.Text(t.locale)
	if err != nil {
		return t.recordedReason(reason.text)
	}
	if reason.size != "" {
		text = reason.size + ": " + text
	}
	return sentence(t.stored(text))
}

// nextStep adds what to do about failure to its text.
func (t *texts) nextStep(failure i18n.Failure, text string) string {
	known, err := failure.Text(t.locale)
	if err != nil {
		return text
	}
	return text + " " + t.stored(known.Hint)
}

// recordedReason is a reason as the run recorded it. Stem records them in
// English, so another language says that it is quoting.
func (t *texts) recordedReason(reason string) string {
	if reason == "" {
		return t.say("reason.none")
	}
	return t.say("reason.recorded", "reason", sentence(t.stored(reason)))
}

// judge adds a measurement's own judgement to those of its phase.
func (p *page) judge(size string, measured modtypes.Judged) {
	judgement := measured.Judge()
	overall := modtypes.OverallVerdict(p.verdict, judgement.Verdict)
	if overall != p.verdict {
		p.verdict, p.reason = overall, said{why: &judgement.Reason, size: size}
	}
}

// measurements is what the step measured, a row for each frame size if it ran
// several, and the sizes it was asked for and has no measurement of: one that
// ended in an error, or whose turn never came.
func (t *texts) measurements(stored step) ([]row, []gap) {
	wanted := t.wantedSizes(stored)
	if stored.Result == nil || isNull(stored.Result.Data) {
		return nil, wanted
	}
	// Only the row of a frame size carries a verdict of its own.
	var sizes []sizeRow
	if json.Unmarshal(stored.Result.Data, &sizes) != nil || len(sizes) == 0 || sizes[0].Verdict == "" {
		return []row{{verdict: stored.Result.Verdict, data: stored.Result.Data}}, nil
	}
	rows := make([]row, 0, len(sizes))
	for _, size := range sizes {
		name := t.bytes(size.FrameSize)
		if size.Mix != "" {
			mix := t.stored(size.Mix)
			wanted = slices.DeleteFunc(wanted, func(g gap) bool { return g.size == mix && !isNull(size.Data) })
			name = t.say("mix", "name", mix, "mean", t.figure(size.AvgFrameSize, 0, nearest))
		}
		if !isNull(size.Data) {
			wanted = slices.DeleteFunc(wanted, func(g gap) bool { return g.size == name })
			rows = append(rows, row{size: name, verdict: size.Verdict, data: size.Data})
		}
	}
	return rows, wanted
}

// wantedSizes is every frame size and mix the step was asked to run.
func (t *texts) wantedSizes(stored step) []gap {
	block, mix, label := "rfc2544", "imix", "IMIX"
	if !strings.HasPrefix(stored.TestType, block) {
		block, mix, label = "y1564", "emix", "EMIX"
	}
	config := stored.Config[block]
	var wanted []gap
	sizes, _ := config["frameSizes"].([]any)
	for _, size := range sizes {
		if bytes, ok := size.(float64); ok {
			wanted = append(wanted, gap{t.bytes(uint32(bytes))})
		}
	}
	if config[mix] != nil {
		wanted = append(wanted, gap{label})
	}
	return wanted
}

func isNull(data json.RawMessage) bool {
	return len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

// partRows is one phase's half of each measurement that has it, and the frame
// sizes of those that do not. A half that did not run is left out. Older
// versions stored it as null.
func partRows(rows []row, part string) ([]row, []gap, error) {
	var parts []row
	var gaps []gap
	for _, whole := range rows {
		var halves map[string]json.RawMessage
		if json.Unmarshal(whole.data, &halves) != nil || len(halves) == 0 {
			return nil, nil, ErrOtherVersion
		}
		half := halves[part]
		delete(halves, partConfig)
		delete(halves, partPerformance)
		if len(halves) > 0 {
			return nil, nil, ErrOtherVersion
		}
		if isNull(half) {
			gaps = append(gaps, gap{whole.size})
			continue
		}
		parts = append(parts, row{size: whole.size, data: half})
	}
	return parts, gaps, nil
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
	var stored, written any
	if err = json.Unmarshal(data, &stored); err != nil {
		return value, err
	}
	if err = json.Unmarshal(again, &written); err != nil {
		return value, err
	}
	dropNulls(stored, written)
	if !reflect.DeepEqual(stored, written) {
		return value, ErrOtherVersion
	}
	return value, nil
}

// dropNulls takes out of stored each null that this version leaves out. Older
// versions stored a part that did not run that way.
func dropNulls(stored, written any) {
	switch stored := stored.(type) {
	case map[string]any:
		written, _ := written.(map[string]any)
		for name, value := range stored {
			if again, kept := written[name]; kept {
				dropNulls(value, again)
			} else if value == nil {
				delete(stored, name)
			}
		}
	case []any:
		written, _ := written.([]any)
		for i := range min(len(stored), len(written)) {
			dropNulls(stored[i], written[i])
		}
	}
}

// setting is a value of the test's configuration, by its name there.
type setting struct {
	block string
	name  string
	label string // of its texts, when it is not name
	unit  string
	// zero is the text for what 0 stands for, such as the test's default, which the
	// record does not hold. Without it 0 is a value like any other.
	zero string
}

func (s setting) value(t *texts, config map[string]map[string]any) (string, bool) {
	block, ok := config[s.block]
	if !ok {
		return t.say("notRecorded"), true
	}
	value, ok := block[s.name].(float64)
	if !ok {
		return t.say(defaultSetting), s.zero != ""
	}
	if value == 0 && s.zero != "" {
		return t.say(s.zero), true
	}
	if s.name == "frameSize" || s.name == "mss" {
		return t.unit(strconv.FormatFloat(value, 'f', -1, 64), s.unit), true
	}
	_, fraction, _ := strings.Cut(strconv.FormatFloat(value, 'f', -1, 64), ".")
	return t.unit(t.fixed(value, len(fraction)), s.unit), true
}
