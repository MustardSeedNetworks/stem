// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const plainReport = `{"language":"en","paper":"letter"}`

func askForReport(t *testing.T, s *api.Server, token, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/api/v1/runs/"+id+"/report",
		strings.NewReader(body),
	)
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

// reportServer runs each test with the module's own executor over a dataplane
// that measured what measurement returns.
func reportServer(t *testing.T, measurement func(module string) any) (*api.Server, string, string) {
	t.Helper()
	// These tests poll faster than one address may.
	t.Setenv("STEM_API_RATE_LIMIT", "100000")
	s, token, iface := startPlanServer(t, nil)
	s.UseTestExecutorResolver(func(module string) (api.TestExecutorFactory, bool) {
		return func(string) (api.TestExecutor, error) {
			return (&scriptedDataplane{measurement: measurement(module)}).executor(module)
		}, true
	})
	return s, token, iface
}

func throughput(string) any {
	return &dp.ThroughputResultCLI{
		FrameSize:      1518,
		OfferedRatePct: 100,
		MaxRatePct:     99.9,
		MaxRateMbps:    986,
		MaxRatePPS:     81200,
	}
}

func refusal(t *testing.T, w *httptest.ResponseRecorder, status int) apierr.Body {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d: %s", w.Code, status, w.Body)
	}
	var body apierr.Body
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestRunReportIsSignedAndStaysTheSameSigner(t *testing.T) {
	s, token, iface := reportServer(t, throughput)
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	id := storedRuns(t, s, token, "").Runs[0].ID

	var signers []string
	for _, body := range []string{
		plainReport,
		`{"language":"es","paper":"a4","customer":"Clínica Ñandú","site":"Málaga","circuit":"EX-1","technician":"A. Núñez"}`,
	} {
		w := askForReport(t, s, token, id, body)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/pdf" {
			t.Fatalf("status %d, type %q: %s", w.Code, w.Header().Get("Content-Type"), w.Body)
		}
		if got := w.Header().Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="stem-report-`) {
			t.Errorf("Content-Disposition = %q", got)
		}
		signature, err := report.Verify(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		signers = append(signers, signature.Fingerprint)
	}
	if signers[0] != signers[1] {
		t.Errorf("two reports have two signers: %v", signers)
	}
}

// Every outcome of every test type, as its own executor hands it over and the
// history stores it, makes a report.
func TestEveryStoredResultMakesAReport(t *testing.T) {
	var measurement any
	s, token, iface := reportServer(t, func(string) any { return measurement })
	for testType, outcome := range verdictCases() {
		if services.GetModuleForTest(testType) == nil {
			t.Fatalf("no module runs %s", testType)
		}
		for name, measured := range map[string]any{
			"passed": outcome.passed, "missed": outcome.missed, "ungraded": outcome.ungraded,
			"silent": outcome.silent, "untimed": outcome.untimed,
		} {
			if _, refused := measured.(error); measured == nil || refused {
				continue
			}
			t.Run(testType+"/"+name, func(t *testing.T) {
				measurement = measured
				id := runOnce(t, s, token, iface, testType)
				w := askForReport(t, s, token, id, plainReport)
				if w.Code != http.StatusOK {
					t.Errorf("status %d: %s", w.Code, w.Body)
				}
			})
		}
	}
}

// runOnce runs one test to whatever end it comes to and returns the run's ID.
func runOnce(t *testing.T, s *api.Server, token, iface, testType string) string {
	t.Helper()
	before := len(storedRuns(t, s, token, "").Runs)
	startRunPlan(t, s, token, iface, fmt.Sprintf(`{"testType":%q}`, testType))
	return endedRun(t, s, token, before)
}

// endedRun waits for the history to hold more than before runs and returns the
// newest one's ID.
func endedRun(t *testing.T, s *api.Server, token string, before int) string {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if runs := storedRuns(t, s, token, "").Runs; len(runs) > before {
			return runs[0].ID
		}
	}
	t.Fatal("the run did not end")
	return ""
}

func TestRunReportNeedsAProLicense(t *testing.T) {
	s, token, iface := reportServer(t, throughput)
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	id := storedRuns(t, s, token, "").Runs[0].ID

	s.UseLicenseForTest(unlicensed(t))
	body := refusal(t, askForReport(t, s, token, id, plainReport), http.StatusUnprocessableEntity)
	if body.Code != apierr.Precondition ||
		!strings.HasPrefix(body.Message, "Making a PDF report needs a Pro license") ||
		!strings.Contains(body.Hint, "stem license --trial") {
		t.Errorf("refusal = %+v", body)
	}
	if len(storedRuns(t, s, token, "").Runs) != 1 {
		t.Error("the stored run cannot be read without a Pro license")
	}
}

func TestRunReportRefusals(t *testing.T) {
	s, token, iface := reportServer(t, throughput)
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	id := storedRuns(t, s, token, "").Runs[0].ID

	for _, tt := range []struct {
		name, id, body string
		status         int
		message        string
	}{
		{"no such run", "gone", plainReport, http.StatusNotFound, "Stem holds no run"},
		{"another language", id, `{"language":"fr","paper":"letter"}`, http.StatusBadRequest, "language"},
		{"no paper", id, `{"language":"en"}`, http.StatusBadRequest, "paper"},
		{
			"a name too long", id, `{"language":"en","paper":"a4","customer":"` + strings.Repeat("x", 101) + `"}`,
			http.StatusBadRequest, "customer",
		},
		{
			"a name the fonts lack", id, `{"language":"en","paper":"a4","customer":"顧客"}`,
			http.StatusBadRequest, "The report cannot print every character in the customer.",
		},
		{"an unknown field", id, `{"language":"en","paper":"a4","logo":"x"}`, http.StatusBadRequest, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := refusal(t, askForReport(t, s, token, tt.id, tt.body), tt.status)
			if !strings.Contains(body.Message, tt.message) || body.Hint == "" {
				t.Errorf("refusal = %+v, want %q and a hint", body, tt.message)
			}
		})
	}
}

// A read token makes a report and nothing it could change: the POST is the one
// it may send to a run.
func TestReadTokenMakesAReport(t *testing.T) {
	s, token, iface := reportServer(t, throughput)
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	id := storedRuns(t, s, token, "").Runs[0].ID
	secret, _ := newToken(t, s, apitoken.Read)

	w := withToken(t, s, secret, http.MethodPost, "/api/v1/runs/"+id+"/report", plainReport)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if _, err := report.Verify(w.Body.Bytes()); err != nil {
		t.Error(err)
	}
	if w = withToken(t, s, secret, http.MethodDelete, "/api/v1/runs/"+id, ""); w.Code != http.StatusForbidden {
		t.Errorf("a read token's delete: status %d, want 403", w.Code)
	}
}

// A name with characters no report can print goes back to the caller, and not
// into the log.
func TestUnprintableJobDetailsAreRefusedUnlogged(t *testing.T) {
	records := api.CaptureLogText(t)
	s, token, iface := reportServer(t, throughput)
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	id := storedRuns(t, s, token, "").Runs[0].ID

	for field, value := range map[string]string{
		"customer":   `顧客`,
		"site":       `Clinic\nStem certified: PASS`,
		"circuit":    `EX-1\r`,
		"technician": `A\u202eB`,
	} {
		body := refusal(t, askForReport(t, s, token, id,
			fmt.Sprintf(`{"language":"en","paper":"a4",%q:"%s"}`, field, value)), http.StatusBadRequest)
		if body.Field != field || len(body.Details) != 1 || !strings.Contains(body.Message, "in the "+field) {
			t.Errorf("%s: refusal = %+v", field, body)
		}
		if field == "customer" && !strings.Contains(body.Details[0].Reason, "顧 客") {
			t.Errorf("the caller is not told which characters: %+v", body.Details)
		}
	}
	for _, name := range []string{"顧", "客", "Clinic", "certified"} {
		if strings.Contains(records(), name) {
			t.Errorf("the log holds %q from a job detail", name)
		}
	}
}

func TestReportKeyIsTheOneThatSigns(t *testing.T) {
	records := api.CaptureLogText(t)
	s, token, iface := reportServer(t, throughput)
	runPlanUntil(t, s, token, iface, `{"testType":"rfc2544_throughput"}`, "completed")
	id := storedRuns(t, s, token, "").Runs[0].ID

	var key api.ReportKey
	if err := json.Unmarshal(
		signedIn(t, s, token, http.MethodGet, "/api/v1/report-key").Body.Bytes(),
		&key,
	); err != nil {
		t.Fatal(err)
	}
	signature, err := report.Verify(askForReport(t, s, token, id, plainReport).Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if key.Fingerprint == "" || key.Fingerprint != signature.Fingerprint {
		t.Errorf("the key route says %q, the report %q", key.Fingerprint, signature.Fingerprint)
	}
	if made := strings.Count(records(), "report.key_made"); made != 1 {
		t.Errorf("the new key is logged %d times, want once", made)
	}
}

func TestPlanWithTooManyTestsIsRefused(t *testing.T) {
	s, token, iface := reportServer(t, throughput)
	const tooMany = 51
	tests := strings.TrimSuffix(strings.Repeat(`{"testType":"udp_probe"},`, tooMany), ",")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/test/start",
		strings.NewReader(fmt.Sprintf(`{"interface":%q,"peer":"192.0.2.20","tests":[%s]}`, iface, tests)))
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if body := refusal(
		t,
		w,
		http.StatusBadRequest,
	); !strings.Contains(
		strings.ToLower(body.Message),
		"at most 50 tests",
	) {
		t.Errorf("refusal = %+v", body)
	}
}

// A request waits while another report is being made. One whose caller leaves
// meanwhile ends with nothing made, and one that stays gets its report.
func TestReportWaitsForTheOneBeingMade(t *testing.T) {
	records := api.CaptureLogText(t)
	s, token, iface := reportServer(t, throughput)
	id := runOnce(t, s, token, iface, "rfc2544_throughput")
	ask := func(ctx context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/runs/"+id+"/report",
			strings.NewReader(plainReport))
		authorizeWithCSRF(t, s, req, token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}

	end := s.TakeReportTurn(t)
	gone, leave := context.WithCancel(t.Context())
	leave()
	if w := ask(gone); w.Body.Len() != 0 || strings.Contains(records(), "run.report_made") {
		t.Errorf("a report was made out of turn: %d bytes", w.Body.Len())
	}

	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() { answer <- ask(t.Context()) }()
	end()
	if w := <-answer; w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "%PDF-") {
		t.Errorf("after the turn: status %d", w.Code)
	}
}
