// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/version"
)

func signedIn(t *testing.T, s *api.Server, token, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func storedRuns(t *testing.T, s *api.Server, token, query string) api.RunList {
	t.Helper()
	w := signedIn(t, s, token, http.MethodGet, "/api/v1/runs"+query)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /runs%s: status %d: %s", query, w.Code, w.Body)
	}
	var list api.RunList
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

func checkStoredRun(t *testing.T, run runstore.Run, iface string) {
	t.Helper()
	want := runstore.Run{
		ID: run.ID, TestType: "rfc2544_throughput", Module: "benchmark", Status: "completed", Verdict: "pass",
		StartedAt: run.StartedAt, CompletedAt: run.CompletedAt, DurationMs: run.DurationMs,
		Interface: iface, Peer: run.Peer, PeerPort: api.DefaultPortFilter, StartedBy: testingTestUsername,
		LinkSpeed:  linkspeed.Speed{Mbps: 1000, Source: linkspeed.Reported},
		LimitMarks: true, StemVersion: version.GetVersion(), StemCommit: version.GetCommit(),
	}
	if run != want || run.Peer == "" || run.StartedAt.IsZero() || run.CompletedAt.Before(run.StartedAt) {
		t.Errorf("stored run = %+v, want %+v", run, want)
	}
}

// A run is in the history the moment it ends, and a daemon started again on
// the same data directory still has it, for a session that never saw it run.
func TestAnEndedRunSurvivesARestart(t *testing.T) {
	s, token, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return &planExecutor{}, nil })
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")

	list := storedRuns(t, s, token, "")
	if len(list.Runs) != 1 || list.Limit != runstore.Limit {
		t.Fatalf("history = %+v, want one run and the limit", list)
	}
	run := list.Runs[0]
	checkStoredRun(t, run.Run, iface)
	if run.Result != nil {
		t.Errorf("the list carries a result nobody asked for: %s", run.Result)
	}
	if err := s.Shutdown(); err != nil {
		t.Fatal(err)
	}

	restarted, err := api.NewServer(api.ListenAddr{Port: 8444}, api.InterfacesForTest(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Shutdown() })
	again := getTestingAuthToken(t, restarted)
	w := signedIn(t, restarted, again, http.MethodGet, "/api/v1/runs/"+run.ID)
	if w.Code != http.StatusOK {
		t.Fatalf("GET the run after a restart: status %d: %s", w.Code, w.Body)
	}
	var record struct {
		runstore.Run

		Result api.TestResultResponse `json:"result"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Run != run.Run {
		t.Errorf("after the restart %+v, before it %+v", record.Run, run.Run)
	}
	if steps := record.Result.Steps; len(steps) != 1 || steps[0].Result == nil || steps[0].Result.Data == nil {
		t.Errorf("the stored result lost its measurements: %+v", record.Result)
	}
	if full := storedRuns(t, restarted, again, "?results=true"); len(full.Runs) != 1 || len(full.Runs[0].Result) == 0 {
		t.Errorf("results=true gave %+v", full)
	}
}

func TestDeletingRuns(t *testing.T) {
	s, token, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return &planExecutor{}, nil })
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	first := storedRuns(t, s, token, "").Runs[0].ID
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_latency"}`, "error")
	if got := storedRuns(t, s, token, "").Runs; len(got) != 2 || got[1].ID != first || got[0].Verdict != "error" {
		t.Fatalf("runs = %+v, want the failed run first", got)
	}

	if w := signedIn(t, s, token, http.MethodDelete, "/api/v1/runs/"+first); w.Code != http.StatusNoContent {
		t.Fatalf("delete: status %d: %s", w.Code, w.Body)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if w := signedIn(t, s, token, method, "/api/v1/runs/"+first); w.Code != http.StatusNotFound {
			t.Errorf("%s a deleted run: status %d, want 404", method, w.Code)
		}
	}
	if w := signedIn(t, s, token, http.MethodDelete, "/api/v1/runs"); w.Code != http.StatusNoContent {
		t.Fatalf("clear: status %d: %s", w.Code, w.Body)
	}
	if got := storedRuns(t, s, token, "").Runs; len(got) != 0 {
		t.Errorf("after clearing: %+v", got)
	}
}

func TestRunHistoryRefusesABadQuery(t *testing.T) {
	s := setupTestingTestServer(t)
	token := getTestingAuthToken(t, s)
	if w := signedIn(t, s, token, http.MethodGet, "/api/v1/runs?results=maybe"); w.Code != http.StatusBadRequest {
		t.Errorf("results=maybe: status %d, want 400", w.Code)
	}
}
