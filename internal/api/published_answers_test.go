// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// configsFor is the ways a script can configure testType: not at all, without
// frame sizes, and with everything it takes.
func configsFor(testType string) []string {
	mix := func(name string) string {
		if !modtypes.SupportsFrameMix(testType) {
			return ""
		}
		return fmt.Sprintf(`,%q:[{"size":128,"weight":7},{"size":1518,"weight":1}]`, name)
	}
	switch {
	case api.IsRFC2544Test(testType):
		return []string{
			"", `{"rfc2544":{"duration":1}}`, `{"rfc2544":{"duration":1,"frameSizes":[512,1518]` + mix("imix") + `}}`,
		}
	case api.IsServiceActivationTest(testType):
		const service = `"cir":1,"flrThreshold":1,"fdThreshold":1,"fdvThreshold":1`
		return []string{
			"", `{"y1564":{` + service + `}}`, `{"y1564":{` + service + `,"frameSizes":[512,1518]` + mix("emix") + `}}`,
		}
	default:
		return []string{""}
	}
}

// TestEveryResultFitsThePublishedDescription runs every test type to every
// outcome with every kind of configuration, and holds what a script then reads
// against docs/openapi.yaml.
func TestEveryResultFitsThePublishedDescription(t *testing.T) {
	t.Setenv("STEM_API_RATE_LIMIT", "100000")
	doc := openPublished(t)
	s, admin, iface := startPlanServer(t, nil)
	api.PairPeerForTest(t, s, "192.0.2.1")
	token, _ := newToken(t, s, apitoken.Read)

	answers := 0
	for testType, c := range verdictCases() {
		outcomes := map[string]any{
			"passed": c.passed, "missed": c.missed, "ungraded": c.ungraded, "silent": c.silent, "untimed": c.untimed,
			"unsure": c.unsure,
		}
		switch testType {
		case "rfc2544_latency":
			outcomes["empty"] = dp.LatencyResults(nil)
		case "rfc2544_frame_loss":
			outcomes["empty"] = dp.FrameLossResults(nil)
		}
		for outcome, measurement := range outcomes {
			if measurement == nil {
				continue
			}
			for _, config := range configsFor(testType) {
				t.Run(fmt.Sprintf("%s %s %s", testType, outcome, config), func(t *testing.T) {
					id := runTo(t, s, admin, iface, testType, config, measurement)
					doc.call(t, s, token, "GET /api/v1/stats", "", "")
					doc.call(t, s, token, "GET /api/v1/test/result", "", "")
					doc.call(t, s, token, "GET /api/v1/runs/{id}", id, "")
				})
				answers++
			}
		}
	}
	if answers < 100 {
		t.Errorf("tried %d runs, so this no longer covers every outcome", answers)
	}
}

// runTo runs testType once, with a dataplane that measures measurement, and
// returns the stored run's ID.
func runTo(t *testing.T, s *api.Server, admin, iface, testType, config string, measurement any) string {
	t.Helper()
	farEnd := new(scriptedFarEnd)
	s.FarEndForTest(farEnd)
	d := &scriptedDataplane{measurement: measurement, farEnd: farEnd}
	if err, refused := measurement.(error); refused {
		d = &scriptedDataplane{err: err}
	}
	s.UseTestExecutorResolver(func(string) (api.TestExecutorFactory, bool) {
		return func(string) (api.TestExecutor, error) {
			return d.executor(services.GetModuleForTest(testType).Name())
		}, true
	})
	before := len(storedRuns(t, s, admin, "").Runs)
	if config != "" {
		config = `,"config":` + config
	}
	startRunPlan(t, s, admin, iface, fmt.Sprintf(`{"testType":%q%s}`, testType, config))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if runs := storedRuns(t, s, admin, "").Runs; len(runs) > before {
			return runs[0].ID
		}
	}
	t.Fatal("the run did not end")
	return ""
}

// TestRefusalsMatchThePublishedDescription meets the refusals that a script has
// to expect.
func TestRefusalsMatchThePublishedDescription(t *testing.T) {
	doc := openPublished(t)
	running, admin, _ := tokenRun(t, time.Hour, true)
	token, _ := newToken(t, running, apitoken.Run)
	reader, _ := newToken(t, running, apitoken.Read)
	start := `{"peer":"192.0.2.9","tests":[{"testType":"rfc2544_throughput"}]}`
	for _, c := range []struct {
		token, operation, id, body string
		status                     int
	}{
		{token, "POST /api/v1/test/start", "", start, http.StatusConflict},
		{token, "POST /api/v1/test/start", "", `{"tests":[]}`, http.StatusBadRequest},
		{reader, "POST /api/v1/test/start", "", start, http.StatusForbidden},
		{"stem_pat_wrong", "GET /api/v1/stats", "", "", http.StatusUnauthorized},
		{token, "GET /api/v1/runs/{id}", "none", "", http.StatusNotFound},
		{token, "POST /api/v1/devices", "", `{"name":""}`, http.StatusBadRequest},
		{token, "PUT /api/v1/devices/{id}", "none", `{"name":"Lab","address":"192.0.2.9","port":3842}`, http.StatusNotFound},
		{token, "DELETE /api/v1/devices/{id}", "none", "", http.StatusNotFound},
		{token, "POST /api/v1/devices/{id}/probe", "none", "{}", http.StatusNotFound},
		{token, "POST /api/v1/campaigns", "", `{"deviceIds":[],"tests":[]}`, http.StatusBadRequest},
		{token, "GET /api/v1/campaigns/{id}", "none", "", http.StatusNotFound},
		{token, "POST /api/v1/campaigns/{id}/cancel", "none", "", http.StatusNotFound},
	} {
		doc.refused(t, running, c.token, c.operation, c.id, c.body, c.status)
	}

	if w := signedInRequest(
		t,
		running,
		admin,
		http.MethodPost,
		"/api/v1/test/stop",
		"",
		false,
	); w.Code != http.StatusOK {
		t.Fatalf("stop: status %d: %s", w.Code, w.Body)
	}
	waitForStatus(t, running, admin, "cancelled")
	doc.refused(t, running, token, "POST /api/v1/test/stop", "", "", http.StatusConflict)

	running.UseLicenseForTest(unlicensed(t))
	doc.refused(t, running, token, "GET /api/v1/runs", "", "", http.StatusUnprocessableEntity)
}
