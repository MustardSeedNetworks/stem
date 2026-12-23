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

// inconclusiveRuns holds one stored run of every test type that ended without a
// verdict, as the API answers it. The tests of the terminal, the History page and its
// CSV read the same file: what each of them shows of these runs may not say that a
// test passed. STEM_UPDATE_GOLDEN=1 writes it anew.
var inconclusiveRuns = filepath.Join("..", "..", "tests", "fixtures", "inconclusive-runs.json")

var saysPass = regexp.MustCompile(`"\w*[pP]ass(ed)?":true|:"pass(ed)?"`)

func phasesIn(testType string) int {
	if testType == "y1564" || testType == "mef" {
		return 2
	}
	return 1
}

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
		if record.Verdict != "inconclusive" {
			t.Errorf("%s: the run is %q", testType, record.Verdict)
		}
		if says := saysPass.FindString(string(record.Result)); says != "" {
			t.Errorf("%s: the stored run holds %s", testType, says)
		}
		doc, err := runreport.Build(record, runreport.Options{Language: runreport.English})
		if err != nil {
			t.Fatalf("%s: %v", testType, err)
		}
		if doc.Verdict.Label != "INCONCLUSIVE" {
			t.Errorf("%s: the report says %+v", testType, doc.Verdict)
		}
		for _, section := range doc.Sections {
			// The first of two phases may have passed: the second did not.
			if section.Verdict != nil && section.Verdict.Label == "PASS" && phasesIn(testType) == 1 {
				t.Errorf("%s: the report says that %q passed", testType, section.Heading)
			}
		}
		var result api.TestResultResponse
		if err = json.Unmarshal(record.Result, &result); err != nil {
			t.Fatal(err)
		}
		// Without what differs from run to run.
		encoded, err := json.Marshal(api.TestResultResponse{
			Status: result.Status, TestType: result.TestType, Module: result.Module, Verdict: result.Verdict,
			Message: result.Message, Steps: result.Steps,
		})
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, runstore.Record{
			Run: runstore.Run{
				ID: testType, TestType: record.TestType, Module: record.Module, Status: record.Status,
				Verdict: record.Verdict, StemVersion: "0.55.0",
			},
			Result: encoded,
		})
	}
	slices.SortFunc(runs, func(a, b runstore.Record) int { return strings.Compare(a.TestType, b.TestType) })
	got, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("STEM_UPDATE_GOLDEN") != "" {
		if err = os.WriteFile(inconclusiveRuns, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(inconclusiveRuns)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is out of date: run this test with STEM_UPDATE_GOLDEN=1", inconclusiveRuns)
	}
}

// A run that an older version stored opens, without the pass fields it held.
func TestAnOldRunShowsNoPassField(t *testing.T) {
	const old = `{"status":"completed","verdict":"inconclusive","steps":[{"testType":"y1564_config","result":` +
		`{"data":{"servicePass":true,"steps":[{"FLRPass":true,"flrPct":0.10,"passed":false,"framesTx":9007199254740993}],` +
		`"overallPassed":true}}}]}`
	const want = `{"status":"completed","steps":[{"result":{"data":{"steps":[{"flrPct":0.10,` +
		`"framesTx":9007199254740993}]}},"testType":"y1564_config"}],"verdict":"inconclusive"}`
	s, token, _ := reportServer(t, throughput)
	api.StoreRunForTest(t, s, runstore.Record{
		Run:    runstore.Run{ID: "old", TestType: "y1564_config", Verdict: "inconclusive"},
		Result: json.RawMessage(old),
	})
	for _, path := range []string{"/api/v1/runs/old", "/api/v1/runs?results=true"} {
		if body := signedIn(t, s, token, http.MethodGet, path).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s answers %s", path, body)
		}
	}
}
