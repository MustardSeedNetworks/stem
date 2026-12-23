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

var saysPass = regexp.MustCompile(`"\w*[pP]ass(ed)?":true|:"pass(ed)?"`)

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
	got, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	file := filepath.Join("..", "..", "tests", "fixtures", "inconclusive-runs.json")
	if os.Getenv("STEM_UPDATE_GOLDEN") != "" {
		if err = os.WriteFile(file, got, 0o600); err != nil {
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
		Verdict: record.Verdict, StemVersion: "0.55.0", Result: encoded,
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
		ID: "old", TestType: "y1564_config", Verdict: "inconclusive", Result: json.RawMessage(old),
	})
	for _, path := range []string{"/api/v1/runs/old", "/api/v1/runs?results=true"} {
		if body := signedIn(t, s, token, http.MethodGet, path).Body.String(); !strings.Contains(body, want) {
			t.Errorf("%s answers %s", path, body)
		}
	}
}
