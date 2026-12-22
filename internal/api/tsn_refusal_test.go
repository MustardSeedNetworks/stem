// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Nothing in Stem measures a gate schedule, PTP synchronization or a traffic
// class, so a run that asks for one is refused rather than answered with a
// figure derived from round trips (stem#2522).
func TestTSNRefusesWhatItCannotMeasure(t *testing.T) {
	cases := []struct{ name, step, want string }{
		{"gate timing", `{"testType":"tsn_timing"}`, "unknown test type"},
		{"class isolation", `{"testType":"tsn_isolation"}`, "unknown test type"},
		{"full suite", `{"testType":"tsn"}`, "unknown test type"},
	}
	for _, setting := range []string{
		`"requirePTPSync":true`, `"ptpEnabled":true`, `"maxSyncOffsetNs":100`, `"preemptionEnabled":true`,
		`"baseTimeNs":1`, `"cycleTimeNs":1000000`, `"numTrafficClasses":8`, `"trafficClass":7`,
	} {
		field, _, _ := strings.Cut(strings.Trim(setting, `"`), `"`)
		cases = append(cases, struct{ name, step, want string }{
			field, fmt.Sprintf(`{"testType":"tsn_latency","config":{"tsn":{%s}}}`, setting), field,
		})
	}

	s := setupTestingTestServer(t)
	s.UseLicenseForTest(proLicense(t))
	token := getTestingAuthToken(t, s)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := startTestRaw(t, s, token, `{"interface":"lo","peer":"192.0.2.1","tests":[`+tc.step+`]}`)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tc.want) {
				t.Errorf("body = %s, want it to name %q", w.Body.String(), tc.want)
			}
		})
	}
}
