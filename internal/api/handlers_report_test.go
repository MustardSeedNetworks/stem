// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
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
	var from atomic.Uint32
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
				id := runOnce(t, s, token, iface, testType, &from)
				w := askForReport(t, s, token, id, plainReport)
				if w.Code != http.StatusOK {
					t.Errorf("status %d: %s", w.Code, w.Body)
				}
			})
		}
	}
}

// runOnce runs one test to whatever end it comes to and returns the run's ID.
// Each request has an address of its own, because the daemon limits how many
// one address may send.
func runOnce(t *testing.T, s *api.Server, token, iface, testType string, from *atomic.Uint32) string {
	t.Helper()
	send := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		n := from.Add(1)
		req.RemoteAddr = fmt.Sprintf("10.0.%d.%d:1024", n>>8, n&0xff)
		authorizeWithCSRF(t, s, req, token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	history := func() []runstore.Record {
		var list api.RunList
		if w := send(
			http.MethodGet,
			"/api/v1/runs",
			"",
		); json.Unmarshal(w.Body.Bytes(), &list) != nil ||
			w.Code != http.StatusOK {
			t.Fatalf("GET /runs: status %d: %s", w.Code, w.Body)
		}
		return list.Runs
	}
	before := len(history())
	start := fmt.Sprintf(`{"interface":%q,"peer":"192.0.2.20","tests":[{"testType":%q}]}`, iface, testType)
	if w := send(http.MethodPost, "/api/v1/test/start", start); w.Code != http.StatusOK {
		t.Fatalf("start %s: status %d: %s", testType, w.Code, w.Body)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if runs := history(); len(runs) > before {
			return runs[0].ID
		}
	}
	t.Fatalf("%s did not end", testType)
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
			http.StatusBadRequest, "The report cannot print 顧客.",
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
