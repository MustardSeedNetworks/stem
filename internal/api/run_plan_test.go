// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
)

type planExecutor struct{}

func (*planExecutor) Close() {}

func (*planExecutor) Execute(testType string, _ *modtypes.TestConfig) (*modtypes.Result, error) {
	if testType == "rfc2544_latency" {
		return nil, errors.New("injected failure")
	}
	return &modtypes.Result{
		TestType: testType,
		Verdict:  modtypes.VerdictPass,
		Data:     &dataplane.ThroughputResultCLI{FrameSize: 1518, MaxRatePct: 94.1, MaxRateMbps: 941.2},
	}, nil
}

// failedServiceDataplane answers a Y.1564 configuration test with a failed
// verdict whose steps each sent framesTx frames and got none back: with
// framesTx > 0 that is the ST-2 bench with its reflector stopped, and with 0
// it is a frame too large for the MTU, which never left the host (#1482).
// The embedded interface is nil, so any other runner panics if called.
type failedServiceDataplane struct {
	servicetest.ServiceDataplane

	framesTx uint64
}

func (failedServiceDataplane) Configure(*dataplane.Config) error { return nil }
func (failedServiceDataplane) Close()                            {}
func (failedServiceDataplane) MarksSeen() modtypes.MarksSeen     { return modtypes.MarksSeen{} }

func (failedServiceDataplane) PacketPath() (packetpath.PacketPath, bool) {
	return packetpath.PacketPath{}, false
}

func (d failedServiceDataplane) RunY1564ConfigTest(*dataplane.Y1564Service) (*dataplane.Y1564ConfigResult, error) {
	result := &dataplane.Y1564ConfigResult{ServiceID: 1}
	for i := range result.Steps {
		result.Steps[i] = dataplane.Y1564StepResult{
			Step:     uint32(i + 1),
			FramesTx: d.framesTx,
			FramesRx: d.framesTx / 2,
			Limits:   serviceLimits(false),
		}
	}
	return result, nil
}

func TestRunPlanStopsAfterFailedStep(t *testing.T) {
	s, token, ifaceName := startPlanServer(t, func(string) (api.TestExecutor, error) {
		return &planExecutor{}, nil
	})
	stats := runPlanUntilFailed(t, s, token, ifaceName, `
		{"testType":"rfc2544_throughput"},
		{"testType":"rfc2544_latency"},
		{"testType":"rfc2544_frame_loss"}`)
	assertStepStatuses(t, stats, "passed", "failed", "skipped")
	assertPlanResultPreservesMeasurements(t, s, token)
}

// A Y.1564 service that fails its acceptance criteria fails its step and the
// plan, keeps its measurements, and skips what follows (#1463).
func TestRunPlanFailsOnFailedServiceVerdict(t *testing.T) {
	s, token, ifaceName := startPlanServer(t, func(string) (api.TestExecutor, error) {
		return servicetest.NewExecutorWithDataplane(failedServiceDataplane{framesTx: 1000}), nil
	})
	stats := runPlanUntilFailed(t, s, token, ifaceName, `
		{"testType":"y1564_config"},
		{"testType":"y1564_config"}`)
	assertStepStatuses(t, stats, "failed", "skipped")
	if stats.Steps[0].Error == "" {
		t.Error("the failed step carries no error for the operator")
	}
	if !strings.Contains(stats.ErrorMessage, "acceptance criteria") {
		t.Errorf("run error = %q, want the criteria cause, not a pointer at the daemon log", stats.ErrorMessage)
	}
	if stats.Steps[0].Result == nil || stats.Steps[0].Result.Data == nil {
		t.Errorf("the failed step dropped its measurements: %+v", stats.Steps[0].Result)
	}
}

// A Y.1564 step that put no frame on the wire fails, and the run says nothing
// was sent rather than that the service missed its criteria (#1482).
func TestRunPlanReportsAServiceThatTransmittedNothing(t *testing.T) {
	s, token, ifaceName := startPlanServer(t, func(string) (api.TestExecutor, error) {
		return servicetest.NewExecutorWithDataplane(failedServiceDataplane{framesTx: 0}), nil
	})
	stats := runPlanUntilFailed(t, s, token, ifaceName, `
		{"testType":"y1564_config"},
		{"testType":"y1564_config"}`)
	assertStepStatuses(t, stats, "failed", "skipped")
	if !strings.Contains(stats.Steps[0].Error, "transmitted no frames") {
		t.Errorf("step error = %q, want it to say no frames were transmitted", stats.Steps[0].Error)
	}
	if !strings.Contains(stats.ErrorMessage, "transmitted no frames") {
		t.Errorf("run error = %q, want it to say no frames were transmitted", stats.ErrorMessage)
	}
}

func startPlanServer(t *testing.T, factory api.TestExecutorFactory) (*api.Server, string, string) {
	t.Helper()
	s := setupTestingTestServer(t)
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	s.UseTestExecutorResolver(func(string) (api.TestExecutorFactory, bool) { return factory, true })
	return s, getTestingAuthToken(t, s), ifaces[0].Name
}

func runPlanUntilFailed(t *testing.T, s *api.Server, token, ifaceName, tests string) api.Stats {
	t.Helper()
	return runPlanUntil(t, s, token, ifaceName, tests, "error")
}

// runPlanUntil starts the plan over the API and polls /stats until the run
// reaches status.
func runPlanUntil(t *testing.T, s *api.Server, token, ifaceName, tests, status string) api.Stats {
	t.Helper()
	startRunPlan(t, s, token, ifaceName, tests)
	return waitForStatus(t, s, token, status)
}

// waitForStatus polls /stats until the run reaches status.
func waitForStatus(t *testing.T, s *api.Server, token, status string) api.Stats {
	t.Helper()
	return waitForStatusWithin(t, s, token, status, time.Second)
}

func waitForStatusWithin(t *testing.T, s *api.Server, token, status string, within time.Duration) api.Stats {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		statsReq := httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil)
		statsReq.Header.Set("Authorization", "Bearer "+token)
		statsW := httptest.NewRecorder()
		s.ServeHTTP(statsW, statsReq)
		var stats api.Stats
		if decodeErr := json.Unmarshal(statsW.Body.Bytes(), &stats); decodeErr != nil {
			t.Fatalf("decode stats: %v", decodeErr)
		}
		if stats.TestStatus == status {
			return stats
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("run plan did not reach the %s state", status)
	return api.Stats{}
}

func assertStepStatuses(t *testing.T, stats api.Stats, want ...string) {
	t.Helper()
	got := make([]string, len(stats.Steps))
	for i, step := range stats.Steps {
		got[i] = step.Status
	}
	if len(got) != len(want) {
		t.Fatalf("step statuses = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("step statuses = %v, want %v", got, want)
		}
	}
}

func assertPlanResultPreservesMeasurements(t *testing.T, s *api.Server, token string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/test/result", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var result api.TestResultResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if len(result.Steps) != 3 || result.Steps[0].Result == nil {
		t.Fatalf("plan result omitted completed step measurements: %+v", result.Steps)
	}
	data, ok := result.Steps[0].Result.Data.(map[string]any)
	if !ok || data["maxRateMbps"] != 941.2 {
		t.Fatalf("completed step data = %#v", result.Steps[0].Result.Data)
	}
}

func startRunPlan(t *testing.T, s *api.Server, token, ifaceName, tests string) {
	t.Helper()
	body := bytes.NewBufferString(`{"peer":"192.0.2.1","tests":[` + tests + `],"interface":"` + ifaceName + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/test/start", body)
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("start status = %d: %s", w.Code, w.Body.String())
	}
}
