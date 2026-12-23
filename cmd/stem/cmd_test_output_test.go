// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func decodeData(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return v
}

// 100 % of a speed that somebody entered below the port's is no line rate, so both show.
func TestALowerSpeedIsShownWithWhatThePortReports(t *testing.T) {
	entered := linkspeed.Speed{Mbps: 100, Source: linkspeed.Entered, PortMbps: 1000}
	if got := linkSpeedSource(entered); got != "entered by the operator; the port reports 1000 Mbps" {
		t.Errorf("said as %q", got)
	}
	rows := withLinkSpeed([]any{map[string]any{}}, &entered)
	row, ok := rows[0].(map[string]any)
	if !ok || row["linkSpeedMbps"] != 100.0 || row["linkSpeedSource"] != "entered" ||
		row["linkSpeedPortMbps"] != 1000.0 {
		t.Errorf("CSV row %v", rows[0])
	}
}

// The daemon's result arrives as JSON, so the renderer must read what is
// actually there. The old printers type-switched on in-process dataplane
// structs and would have fallen through to a %+v dump for every run.
func TestRenderResultShowsMeasuredValues(t *testing.T) {
	data := decodeData(t, `{
		"maxRatePct": 98.5,
		"maxRateMbps": 985.25,
		"iterations": 7,
		"latency": {"avgNs": 12500, "maxNs": 40000}
	}`)

	out := captureStdout(t, func() { renderResult(data) })

	for _, want := range []string{"maxRatePct", "98.5", "maxRateMbps", "985.25", "iterations", "7", "latency.avgNs", "12500"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered result is missing %q:\n%s", want, out)
		}
	}
}

// Keys come out in a stable order; a map's iteration order would make the
// CLI's output differ run to run for the same result.
func TestRenderResultIsOrdered(t *testing.T) {
	data := decodeData(t, `{"zeta": 1, "alpha": 2, "mu": 3}`)

	first := captureStdout(t, func() { renderResult(data) })
	second := captureStdout(t, func() { renderResult(data) })
	if first != second {
		t.Errorf("two renders of one result differ:\n%s\n---\n%s", first, second)
	}
	alpha, mu, zeta := strings.Index(first, "alpha"), strings.Index(first, "mu"), strings.Index(first, "zeta")
	if alpha >= mu || mu >= zeta {
		t.Errorf("keys are not in sorted order:\n%s", first)
	}
}

func TestRenderResultHandlesNothing(t *testing.T) {
	if out := captureStdout(t, func() { renderResult(nil) }); strings.TrimSpace(out) != "" {
		t.Errorf("renderResult(nil) printed %q, want nothing", out)
	}
}

// A non-object result (a bare list of per-load rows, say) still has to
// reach the operator rather than being dropped for not being a map.
func TestRenderResultHandlesAList(t *testing.T) {
	data := decodeData(t, `[{"loadPct": 50, "avgNs": 900}, {"loadPct": 100, "avgNs": 1800}]`)

	out := captureStdout(t, func() { renderResult(data) })
	for _, want := range []string{"loadPct", "50", "avgNs", "1800"} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered list is missing %q:\n%s", want, out)
		}
	}
}

// CSV is consumed by scripts, so its columns are derived from the result
// rather than from a schema the daemon no longer guarantees.
func TestRenderCSVEmitsAHeaderAndARow(t *testing.T) {
	data := decodeData(t, `{"frameSize": 64, "maxRatePct": 98.5, "maxRateMbps": 985.25}`)

	out := captureStdout(t, func() { renderCSV(data) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("renderCSV emitted %d lines, want a header and one row:\n%s", len(lines), out)
	}
	if lines[0] != "frameSize,maxRateMbps,maxRatePct" {
		t.Errorf("header = %q, want sorted keys", lines[0])
	}
	if lines[1] != "64,985.25,98.5" {
		t.Errorf("row = %q", lines[1])
	}
}

// A list of rows is the shape a multi-frame-size run produces.
func TestRenderCSVEmitsOneRowPerEntry(t *testing.T) {
	data := decodeData(t, `[{"frameSize": 64, "maxRatePct": 98.5}, {"frameSize": 1518, "maxRatePct": 100}]`)

	out := captureStdout(t, func() { renderCSV(data) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("renderCSV emitted %d lines, want a header and two rows:\n%s", len(lines), out)
	}
	if lines[1] != "64,98.5" || lines[2] != "1518,100" {
		t.Errorf("rows = %q, %q", lines[1], lines[2])
	}
}

// planSteps is a run plan as the daemon returns it: no top-level data, and
// each step's per-frame-size measurements nested under result.data.
func planSteps(t *testing.T) []api.RunPlanStep {
	t.Helper()
	return []api.RunPlanStep{
		{
			TestType: "rfc2544_throughput",
			Status:   "passed",
			Result: &api.TestResultResponse{Verdict: modtypes.VerdictPass, Data: decodeData(t, `[
				{"frameSize": 64, "verdict": "pass", "data": {"maxRateMbps": 985.25}},
				{"frameSize": 1518, "verdict": "pass", "data": {"maxRateMbps": 999.5}}
			]`)},
		},
		{
			TestType: "rfc2544_latency", Status: "failed", Error: "Test execution failed",
			Result: &api.TestResultResponse{Verdict: modtypes.VerdictError},
		},
	}
}

// A passing run printed only "Run … completed": the measurements of a run
// plan live in its steps, which the renderer never read (stem#1682).
func TestRenderStepsShowsEachStepsMeasurements(t *testing.T) {
	out := captureStdout(t, func() { renderSteps(planSteps(t)) })

	for _, want := range []string{
		"Step 1/2 rfc2544_throughput: passed",
		"[0].data.maxRateMbps",
		"985.25",
		"999.5",
		"Step 2/2 rfc2544_latency: failed",
		"Test execution failed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered steps are missing %q:\n%s", want, out)
		}
	}
}

// --csv printed nothing for a run plan. Each measurement is one row named
// by its step, with the nested rate flattened into a column, and a step with
// no measurement keeps a row that says so (#2494).
func TestStepRowsGiveOneCSVRowPerMeasurement(t *testing.T) {
	out := captureStdout(t, func() { renderCSV(stepRows(planSteps(t))) })

	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{
		"data.maxRateMbps,frameSize,reason,status,testType,verdict",
		"985.25,64,,passed,rfc2544_throughput,pass",
		"999.5,1518,,passed,rfc2544_throughput,pass",
		",,Test execution failed,failed,rfc2544_latency,error",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("CSV =\n%s\nwant\n%s", out, strings.Join(want, "\n"))
	}
}

// The runs of internal/api's TestAnInconclusiveRunNeverSaysThatItPassed, one of every
// test type.
func TestTheTerminalNeverSaysThatAnInconclusiveRunPassed(t *testing.T) {
	stored, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "inconclusive-runs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var runs []struct {
		TestType string                 `json:"testType"`
		Result   api.TestResultResponse `json:"result"`
	}
	if err = json.Unmarshal(stored, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatal("there are no runs")
	}
	for _, run := range runs {
		for name, shown := range map[string]string{
			"text": captureStdout(t, func() { renderSteps(run.Result.Steps) }),
			"CSV":  captureStdout(t, func() { renderCSV(stepRows(run.Result.Steps)) }),
		} {
			if strings.Contains(strings.ToLower(shown), "pass") {
				t.Errorf("%s: the %s says that something passed:\n%s", run.TestType, name, shown)
			}
			if !strings.Contains(shown, "inconclusive") {
				t.Errorf("%s: the %s does not say that the run is inconclusive:\n%s", run.TestType, name, shown)
			}
		}
	}
}
