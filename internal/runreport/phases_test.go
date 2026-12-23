// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// phaseEnd is how one phase of a test came out at one frame size.
type phaseEnd string

const (
	passes       phaseEnd = "pass"
	misses       phaseEnd = "fail"
	inconclusive phaseEnd = "inconclusive"
	notRun       phaseEnd = "not run"
)

func y1564Phases(config, performance phaseEnd) modtypes.Judged {
	full := &dp.Y1564FullResult{Config: y1564Config()}
	switch config {
	case misses:
		full.Config.Steps[3].FLRPct, full.Config.Steps[3].FLRPass = 3, false
		full.Config.Steps[3].StepPass, full.Config.ServicePass = false, false
	case inconclusive:
		full.Config.Steps[3].OfferedRateMbps, full.Config.Steps[3].GeneratorLimited = 60, true
	case passes, notRun:
	}
	if performance == notRun {
		return full
	}
	full.Performance = y1564Perf()
	switch performance {
	case misses:
		full.Performance.FLRPct, full.Performance.FLRPass, full.Performance.ServicePass = 3, false, false
	case inconclusive:
		full.Performance.OfferedRateMbps, full.Performance.GeneratorLimited = 60, true
	case passes, notRun:
	}
	return full
}

func mefPhases(config, performance phaseEnd) modtypes.Judged {
	full := &dp.MEFFullResult{Config: mefConfig()}
	switch config {
	case misses:
		full.Config.Steps[3].MFDUs, full.Config.Steps[3].Passed, full.Config.OverallPassed = 12400, false, false
	case inconclusive:
		full.Config.Steps[3].OfferedRateMbps, full.Config.Steps[3].GeneratorLimited = 60, true
	case passes, notRun:
	}
	if performance == notRun {
		return full
	}
	full.Performance = mefPerf()
	switch performance {
	case misses:
		full.Performance.MFDUs, full.Performance.MFDPassed, full.Performance.OverallPassed = 12400, false, false
	case inconclusive:
		full.Performance.OfferedRateMbps, full.Performance.GeneratorLimited = 60, true
	case passes, notRun:
	}
	return full
}

// TestEachPhaseSpeaksOnlyForItsOwnFrameSizes takes both tests of two phases
// through every way two frame sizes can come out of each, and reads what the
// report says of each phase. Only a failed configuration keeps a performance
// test from running. Stem runs that of Y.1564 all the same, and a record that
// says otherwise is held to the same rule.
func TestEachPhaseSpeaksOnlyForItsOwnFrameSizes(t *testing.T) {
	t.Parallel()
	type ends struct{ config, performance phaseEnd }
	var possible []ends
	for _, performance := range []phaseEnd{passes, misses, inconclusive} {
		for _, config := range []phaseEnd{passes, misses, inconclusive} {
			possible = append(possible, ends{config, performance})
		}
	}
	possible = append(possible, ends{misses, notRun})

	for testType, build := range map[string]func(config, performance phaseEnd) modtypes.Judged{
		"y1564": y1564Phases, "mef": mefPhases,
	} {
		for _, small := range possible {
			for _, large := range possible {
				t.Run(fmt.Sprintf("%s %v %v", testType, small, large), func(t *testing.T) {
					t.Parallel()
					test := fixtures()[testType][0]
					test.config.Y1564.FrameSizes = []uint32{128, 512}
					test.sizes = []sized{
						phaseSize(128, build(small.config, small.performance)),
						phaseSize(512, build(large.config, large.performance)),
					}
					doc := builtAndDrawn(t, test)
					sections := phaseSections(t, doc)
					checkPhase(t, sections[0], doc.Sections[0].Tables[0].Rows[0], small.config, large.config)
					checkPhase(t, sections[1], doc.Sections[0].Tables[0].Rows[1], small.performance, large.performance)
				})
			}
		}
	}
}

// phaseSize is a frame size as Stem stores it. The judgement of a performance
// test that did not run is its configuration's.
func phaseSize(bytes uint32, data modtypes.Judged) sized {
	if full, ok := data.(*dp.Y1564FullResult); ok && full.Performance == nil {
		measured := size(bytes, full.Config)
		measured.Data = full
		return measured
	}
	return size(bytes, data)
}

func builtAndDrawn(t *testing.T, test measured) report.Document {
	t.Helper()
	doc := build(t, record(t, test), runreport.English)
	if _, err := report.Render(doc); err != nil {
		t.Error(err)
	}
	return doc
}

func phaseSections(t *testing.T, doc report.Document) []report.Section {
	t.Helper()
	after := slices.IndexFunc(doc.Sections, func(s report.Section) bool { return s.Heading == "Run details" }) + 1
	return doc.Sections[after : after+2]
}

func checkPhase(t *testing.T, section report.Section, summary report.Row, small, large phaseEnd) {
	t.Helper()
	want := "PASS"
	switch ends := []phaseEnd{small, large}; {
	case slices.Contains(ends, misses):
		want = "FAIL"
	case small == notRun && large == notRun:
		want = "NOT RUN"
	case slices.Contains(ends, notRun), slices.Contains(ends, inconclusive):
		want = "INCONCLUSIVE"
	}
	if section.Verdict.Label != want || summary.Cells[2] != want {
		t.Errorf("%s says %s, and the summary %s; want %s",
			section.Heading, section.Verdict.Label, summary.Cells[2], want)
	}

	missing := checkNamed(t, section, small, large)
	if len(missing) == 0 {
		return
	}
	if summary.Cells[1] != "–" {
		t.Errorf("%s: the summary gives %s, which %q has no part in", section.Heading, summary.Cells[1], missing)
	}
	if want != "NOT RUN" && !strings.Contains(section.Verdict.Reason, missing[0]) {
		t.Errorf("%s: the reason does not name %q: %s", section.Heading, missing, section.Verdict.Reason)
	}
	for _, table := range section.Tables {
		if table.Title == "Against the limits" && slices.ContainsFunc(table.Rows, func(limit report.Row) bool {
			return limit.Cells[len(limit.Cells)-1] == "Pass"
		}) {
			t.Errorf("%s says a limit is met, and %q was not checked: %v", section.Heading, missing, table.Rows)
		}
	}
}

// checkNamed holds that the section names the frame sizes the phase did not run
// at, and no others, and returns them.
func checkNamed(t *testing.T, section report.Section, small, large phaseEnd) []string {
	t.Helper()
	var missing []string
	for name, end := range map[string]phaseEnd{"128 bytes": small, "512 bytes": large} {
		if end == notRun {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	named := ""
	for _, field := range section.Fields {
		if field.Label == "No result for" {
			named = field.Value
		}
	}
	if named != strings.Join(missing, ", ") {
		t.Errorf("%s has no result for %q, and says %q", section.Heading, missing, named)
	}
	return missing
}
