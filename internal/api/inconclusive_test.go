// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
)

var (
	saysPass = regexp.MustCompile(`"\w*[pP]ass(ed)?":true|:"pass(ed)?"`)
	saysFail = regexp.MustCompile(`:"fail(ed)?"`)
)

func phasesIn(testType string) int {
	if testType == "y1564" || testType == "mef" {
		return 2
	}
	return 1
}

// TestAnInconclusiveRunNeverSaysThatItPassed takes one run of every test type that ended
// without a verdict. The tests of the terminal, the History page and its CSV read the
// file it holds them against. STEM_UPDATE_GOLDEN=1 writes that file anew.
func TestAnInconclusiveRunNeverSaysThatItPassed(t *testing.T) {
	var measurement any
	s, token, iface := reportServer(t, func(string) any { return measurement })
	runs := make([]runstore.Record, 0, len(verdictCases()))
	for testType, outcome := range verdictCases() {
		if measurement = outcome.unsure; measurement == nil {
			measurement = outcome.ungraded
		}
		var record runstore.Record
		answer := signedIn(t, s, token, http.MethodGet, "/api/v1/runs/"+runOnce(t, s, token, iface, testType))
		if err := json.Unmarshal(answer.Body.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		checkInconclusive(t, record)
		runs = append(runs, sameEachTime(t, record))
	}
	slices.SortFunc(runs, func(a, b runstore.Record) int { return strings.Compare(a.TestType, b.TestType) })
	lines := make([]string, len(runs))
	for i, run := range runs {
		line, err := json.Marshal(run)
		if err != nil {
			t.Fatal(err)
		}
		lines[i] = string(line)
	}
	got := []byte("[\n" + strings.Join(lines, ",\n") + "\n]\n")
	file := filepath.Join("..", "..", "tests", "fixtures", "inconclusive-runs.json")
	if os.Getenv("STEM_UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(file, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is out of date: run this test with STEM_UPDATE_GOLDEN=1", file)
	}
}

func checkInconclusive(t *testing.T, record runstore.Record) {
	t.Helper()
	if record.Verdict != "inconclusive" {
		t.Errorf("%s: the run is %q", record.TestType, record.Verdict)
	}
	if says := saysPass.FindString(string(record.Result)); says != "" {
		t.Errorf("%s: the stored run holds %s", record.TestType, says)
	}
	doc, err := runreport.Build(record, runreport.Options{Language: runreport.English})
	if err != nil {
		t.Fatalf("%s: %v", record.TestType, err)
	}
	if doc.Verdict.Label != "INCONCLUSIVE" {
		t.Errorf("%s: the report says %+v", record.TestType, doc.Verdict)
	}
	for _, section := range doc.Sections {
		// The first of two phases may have passed: the second did not.
		if section.Verdict != nil && section.Verdict.Label == "PASS" && phasesIn(record.TestType) == 1 {
			t.Errorf("%s: the report says that %q passed", record.TestType, section.Heading)
		}
	}
}

// sameEachTime is record without what differs from run to run.
func sameEachTime(t *testing.T, record runstore.Record) runstore.Record {
	t.Helper()
	var result api.TestResultResponse
	if err := json.Unmarshal(record.Result, &result); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(api.TestResultResponse{
		Status: result.Status, TestType: result.TestType, Module: result.Module, Verdict: result.Verdict,
		Message: result.Message, Steps: result.Steps,
	})
	if err != nil {
		t.Fatal(err)
	}
	return runstore.Record{
		ID: record.TestType, TestType: record.TestType, Module: record.Module, Status: record.Status,
		Verdict: record.Verdict, LimitMarks: record.LimitMarks, StemVersion: "0.55.0", Result: encoded,
	}
}

// The runs of an earlier version keep what they measured and show no verdict of it, in
// the list and by themselves. What is stored does not change.
func TestAnOldRunIsNotJudged(t *testing.T) {
	const why = `recorded by Stem 0.55.0, before limits were judged this way; run the test again`
	const measured = `"flrPct":0.10,"framesTx":9007199254740993`
	step := func(status, verdict, data string) string {
		return `{"error":"old reason","testType":"y1564_config","status":"` + status + `","result":{"verdict":"` +
			verdict + `","error":"old reason","data":` + data + `}}`
	}
	data := `{"servicePass":true,"steps":[{"FLRPass":true,` + measured + `,"passed":false}]}`
	for _, tc := range []struct {
		name, status, verdict string // as stored
		wantStatus, want      string
	}{
		{"passed", "completed", "pass", "completed", "notJudged"},
		{"failed", "error", "fail", "completed", "notJudged"},
		{"inconclusive", "completed", "inconclusive", "completed", "notJudged"},
		{"did not measure", "error", "error", "error", "error"},
		{"stopped", "stopped", "inconclusive", "stopped", "inconclusive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, token, _ := reportServer(t, throughput)
			stored := json.RawMessage(`{"status":"` + tc.status + `","verdict":"` + tc.verdict + `","steps":[` +
				step("passed", "pass", data) + "," + step("failed", "fail", data) + "," +
				step("passed", "pass", `[{"frameSize":64,"verdict":"pass","data":`+data+`}]`) + `]}`)
			api.StoreRunForTest(t, s, runstore.Record{
				ID: "old", TestType: "y1564_config", Status: tc.status, Verdict: tc.verdict, StemVersion: "0.55.0",
				Result: stored,
			})
			for path, seen := range map[string]int{
				"/api/v1/runs": 0, "/api/v1/runs/old": 3, "/api/v1/runs?results=true": 3,
			} {
				body := signedIn(t, s, token, http.MethodGet, path).Body.String()
				if !strings.Contains(body, `"status":"`+tc.wantStatus+`","verdict":"`+tc.want+`"`) ||
					strings.Count(body, measured) != seen || tc.want == "notJudged" && !strings.Contains(body, why) ||
					saysPass.MatchString(body) || saysFail.MatchString(body) || strings.Contains(body, "Pass") {
					t.Errorf("%s answers %s", path, body)
				}
			}
			w := askForReport(t, s, token, "old", plainReport)
			if body := refusal(t, w, http.StatusUnprocessableEntity); !strings.Contains(body.Message, why) {
				t.Errorf("the report is refused with %q", body.Message)
			}
			if again, err := api.StoredRunForTest(s, "old"); err != nil || string(again.Result) != string(stored) {
				t.Errorf("the stored run is now %s, %v", again.Result, err)
			}
		})
	}
}
