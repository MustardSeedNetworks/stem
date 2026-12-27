// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// The frame sizes of a test that runs several: the first goes well, and the
// second comes to the end state under test. A test of one size comes to it at
// once.
const (
	goodSize = 512
	badSize  = 1518
)

var errMidway = errors.New("the interface went down")

// endState is how a test can end, by what its executor does at the size where
// that happens.
type endState struct {
	name string
	// measured picks what the dataplane measured there, nil for a test type that
	// cannot come to this end.
	measured func(verdictCase) any
	// fail is for an executor that does not come back with a measurement.
	fail func(testType string, stop func()) (*modtypes.Result, error)
}

func endStates() []endState {
	return []endState{
		{name: "missed its limits", measured: func(c verdictCase) any { return c.missed }},
		{name: "got nothing back", measured: func(c verdictCase) any { return c.silent }},
		{name: "could not time a frame", measured: func(c verdictCase) any { return c.untimed }},
		{name: "ended in an error with a result", fail: func(testType string, _ func()) (*modtypes.Result, error) {
			module := services.GetModuleForTest(testType).Name()
			return modtypes.NewErrorResult(testType, module, errMidway), errMidway
		}},
		{name: "ended in an error without a result", fail: func(string, func()) (*modtypes.Result, error) {
			return nil, errMidway
		}},
		{name: "faulted", fail: func(string, func()) (*modtypes.Result, error) { panic("injected fault") }},
		{name: "was stopped", fail: func(_ string, stop func()) (*modtypes.Result, error) {
			stop()
			return nil, errMidway
		}},
	}
}

// stagedExecutor runs the test under test into its end state, and everything
// before it well.
type stagedExecutor struct {
	good func() api.TestExecutor // with a measurement of its own each time, as the dataplane makes them
	bad  api.TestExecutor
	fail func() (*modtypes.Result, error)
	runs *int // how often the test under test has run at the size that ends it
}

func (e *stagedExecutor) Close() {}

func (e *stagedExecutor) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	if cfg.FrameSize == goodSize {
		return e.good().Execute(testType, cfg)
	}
	*e.runs++
	// The plan runs the test twice, and only the second one ends badly.
	if *e.runs == 1 {
		return e.good().Execute(testType, cfg)
	}
	if e.fail != nil {
		return e.fail()
	}
	return e.bad.Execute(testType, cfg)
}

func goodMeasurement(outcome verdictCase) any {
	if outcome.passed != nil {
		return outcome.passed
	}
	return outcome.ungraded
}

// planOf is the test twice, then another test, each with the frame sizes it
// takes.
func planOf(testType string) (string, []string) {
	config, sizes := "", []string{fmt.Sprintf("%d bytes", goodSize), fmt.Sprintf("%d bytes", badSize)}
	switch {
	case api.IsRFC2544Test(testType):
		config = fmt.Sprintf(`,"config":{"rfc2544":{"duration":1,"frameSizes":[%d,%d]}}`, goodSize, badSize)
	case api.IsServiceActivationTest(testType):
		config = fmt.Sprintf(`,"config":{"y1564":{"cir":1,"frameSizes":[%d,%d],"flrThreshold":1,"fdThreshold":1,`+
			`"fdvThreshold":1}}`, goodSize, badSize)
	default:
		sizes = nil
	}
	step := fmt.Sprintf(`{"testType":%q%s}`, testType, config)
	return step + "," + step + `,{"testType":"udp_probe"}`, sizes
}

// TestReportSaysHowEachTestEnded takes every test type through every way it can
// end, as the daemon runs and stores it, and reads what the report says. The
// frame sizes that went well must never speak for one that did not.
func TestReportSaysHowEachTestEnded(t *testing.T) {
	var daemon runner
	daemon.server, daemon.token, daemon.iface = reportServer(t, throughput)
	for testType, outcome := range verdictCases() {
		for _, end := range endStates() {
			bad, possible := end.at(outcome)
			if !possible {
				continue
			}
			t.Run(testType+" "+end.name, func(t *testing.T) {
				record, sizes := daemon.runInto(t, testType, end, bad)
				doc, err := runreport.Build(record, runreport.Options{Language: runreport.English})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = report.Render(doc); err != nil {
					t.Error(err)
				}
				checkReport(t, record, doc, sizes)
			})
		}
	}
}

// at is what the dataplane answers a test of outcome's type with at this end, a
// measurement or an error, and whether the type can come to it.
func (e endState) at(outcome verdictCase) (any, bool) {
	if e.measured == nil {
		return nil, true
	}
	measurement := e.measured(outcome)
	return measurement, measurement != nil
}

// runner is a daemon that runs one plan after another.
type runner struct {
	server       *api.Server
	token, iface string
}

// runInto runs testType until it comes to end, and returns the stored run and
// the frame sizes that were asked for.
func (d runner) runInto(
	t *testing.T, testType string, end endState, bad any,
) (runstore.Record, []string) {
	t.Helper()
	s, token := d.server, d.token
	before := len(storedRuns(t, s, token, "").Runs)
	module := services.GetModuleForTest(testType).Name()
	farEnd := new(scriptedFarEnd)
	s.FarEndForTest(farEnd)
	executor := func(module string, measurement any) api.TestExecutor {
		e, err := (&scriptedDataplane{measurement: measurement, farEnd: farEnd}).executor(module)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	runs, stopped := 0, make(chan struct{})
	reached := make(chan struct{})
	staged := &stagedExecutor{runs: &runs, good: func() api.TestExecutor {
		return executor(module, goodMeasurement(verdictCases()[testType]))
	}}
	if refusal, refused := bad.(error); refused {
		staged.fail = func() (*modtypes.Result, error) { return nil, refusal }
	} else if end.fail != nil {
		staged.fail = func() (*modtypes.Result, error) {
			return end.fail(testType, func() { close(reached); <-stopped })
		}
	} else {
		staged.bad = executor(module, bad)
	}
	s.UseTestExecutorResolver(func(string) (api.TestExecutorFactory, bool) {
		return func(string) (api.TestExecutor, error) { return staged, nil }, true
	})

	plan, sizes := planOf(testType)
	startRunPlan(t, s, token, d.iface, plan)
	if end.name == "was stopped" {
		<-reached
		if w := signedIn(t, s, token, http.MethodPost, "/api/v1/test/stop"); w.Code != http.StatusOK {
			t.Fatalf("stop: status %d: %s", w.Code, w.Body)
		}
		close(stopped)
	}
	id := endedRun(t, s, token, before)
	var record runstore.Record
	if err := json.Unmarshal(
		signedIn(t, s, token, http.MethodGet, "/api/v1/runs/"+id).Body.Bytes(),
		&record,
	); err != nil {
		t.Fatal(err)
	}
	return record, sizes
}

// checkReport holds what doc says of each test against what the record holds.
func checkReport(t *testing.T, record runstore.Record, doc report.Document, sizes []string) {
	t.Helper()
	var result api.TestResultResponse
	if err := json.Unmarshal(record.Result, &result); err != nil {
		t.Fatal(err)
	}
	if doc.Verdict.Outcome == report.Pass || doc.Verdict.Label == "PASS" {
		t.Errorf("the report of a run that is %s, %q says %+v", record.Status, record.Verdict, doc.Verdict)
	}
	if doc.Verdict.Reason == "" || strings.Contains(doc.Verdict.Reason, "recorded no reason") {
		t.Errorf("the banner gives no reason: %+v", doc.Verdict)
	}
	summary := doc.Sections[0].Tables[0].Rows
	first := slices.IndexFunc(doc.Sections, func(s report.Section) bool { return s.Heading == "Run details" }) + 1
	for i, step := range result.Steps {
		phases := phasesIn(step.TestType)
		sections, rows := doc.Sections[first:first+phases], summary[:phases]
		first, summary = first+phases, summary[phases:]
		checkStep(t, fmt.Sprintf("step %d (%s)", i, step.Status), step, sections, rows, sizes)
	}
	if len(summary) != 0 {
		t.Errorf("the summary has %d rows too many", len(summary))
	}
}

func checkStep(
	t *testing.T, name string, step api.RunPlanStep, sections []report.Section, rows []report.Row, sizes []string,
) {
	t.Helper()
	verdict := modtypes.Verdict("")
	if step.Result != nil {
		verdict = step.Result.Verdict
	}
	unjudged := verdict == "" || verdict == modtypes.VerdictError
	passes := 0
	for i, section := range sections {
		says := sectionSays(section)
		passed := checkSection(t, name, section, rows[i])
		if passed {
			passes++
		}
		if step.Status != "skipped" && step.TestType != "udp_probe" {
			checkSizes(t, name, section, passed, sizes)
		}
		if unjudged && (strings.Contains(says, "| Pass\n") || rows[i].Cells[1] != "–") {
			t.Errorf("%s: %s has a result of a test that ended in an error:\n%s", name, section.Heading, says)
		}
	}
	if all := passes == len(sections); all != (verdict == modtypes.VerdictPass) || unjudged && passes > 0 {
		t.Errorf("%s is %q, and %d of its %d sections say PASS", name, verdict, passes, len(sections))
	}
}

// checkSizes holds that a section names every frame size it was asked for, and
// passes only with a measurement of each.
func checkSizes(t *testing.T, name string, section report.Section, passed bool, sizes []string) {
	t.Helper()
	measured := sectionSays(report.Section{Tables: section.Tables})
	for _, size := range sizes {
		if !strings.Contains(sectionSays(section), size) {
			t.Errorf("%s: %s does not name %s:\n%s", name, section.Heading, size, sectionSays(section))
		}
		if passed && !strings.Contains(measured, size) {
			t.Errorf("%s: %s says PASS without a measurement of %s:\n%s", name, section.Heading, size, measured)
		}
	}
}

// checkSection holds a section against its row of the summary and reports
// whether it says that the test passed. One that does not has to say why.
func checkSection(t *testing.T, name string, section report.Section, row report.Row) bool {
	t.Helper()
	if label := row.Cells[2]; label != section.Verdict.Label {
		t.Errorf("%s: the summary says %s and the section %s", name, label, section.Verdict.Label)
	}
	if section.Verdict.Label == "PASS" || section.Verdict.Outcome == report.Pass {
		for _, result := range []string{"| Fail\n", "| Inconclusive\n", "| Not judged\n"} {
			if says := sectionSays(section); strings.Contains(says, result) {
				t.Errorf("%s: %s says PASS over a limit that was not met:\n%s", name, section.Heading, says)
			}
		}
		return true
	}
	if section.Verdict.Reason == "" || strings.Contains(section.Verdict.Reason, "recorded no reason") {
		t.Errorf("%s: %s gives no reason: %+v", name, section.Heading, section.Verdict)
	}
	return false
}

func sectionSays(section report.Section) string {
	var b strings.Builder
	for _, field := range section.Fields {
		b.WriteString(field.Label + ": " + field.Value + "\n")
	}
	for _, table := range section.Tables {
		for _, row := range table.Rows {
			b.WriteString(strings.Join(row.Cells, " | ") + "\n")
		}
	}
	return b.String()
}
