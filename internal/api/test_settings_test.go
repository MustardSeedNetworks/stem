// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestTestSettingsRefuseWhatATestCannotHonor(t *testing.T) {
	cases := []struct{ name, testType, config, field string }{
		{"TSN loss limit below 0", "tsn_latency", `{"tsn":{"maxLossPct":-0.1}}`, "maxLossPct"},
		{"Y.1564 EIR at the CIR", "y1564_perf", `{"y1564":{"cir":10,"eir":5}}`, "eir"},
		{"Y.1564 EIR below 0", "y1564_config", `{"y1564":{"cir":10,"eir":-5}}`, "eir"},
		{"MEF policing", "mef_config", `{"y1564":{"cir":10,"policing":true}}`, "policing"},
		{"MEF EIR", "mef_perf", `{"y1564":{"cir":10,"eir":5}}`, "eir"},
		{"Y.1564 CBS", "y1564_perf", `{"y1564":{"cir":10,"cbs":12}}`, "cbs"},
		{"MEF EBS", "mef", `{"y1564":{"cir":10,"ebs":12}}`, "ebs"},
		{"TSN loss limit above 100", "tsn_latency", `{"tsn":{"maxLossPct":100.1}}`, "maxLossPct"},
		{"broadcast trial too long", "rfc2889_broadcast", `{"rfc2889":{"duration":181,"warmup":2}}`, "duration"},
		{"broadcast warm-up too long", "rfc2889_broadcast", `{"rfc2889":{"duration":1,"warmup":182}}`, "warmup"},
		{
			"path direction", "pathcheck_throughput",
			`{"pathCheck":{"maxRTTMs":9,"mode":1}}`, "mode",
		},
		{
			"path target below 0", "pathcheck_throughput",
			`{"pathCheck":{"maxRTTMs":9,"targetRateMbps":-1}}`, "targetRateMbps",
		},
		{
			"path minimum RTT below 0", "pathcheck_rtt",
			`{"pathCheck":{"maxRTTMs":9,"minRTTMs":-1}}`, "minRTTMs",
		},
		{
			"path minimum RTT above the usual maximum", "pathcheck_rtt",
			`{"pathCheck":{"minRTTMs":101}}`, "maxRTTMs",
		},
		{
			"path maximum RTT below the minimum", "pathcheck_rtt",
			`{"pathCheck":{"minRTTMs":9,"maxRTTMs":8}}`, "maxRTTMs",
		},
		{
			"path segment too large", "pathcheck_throughput",
			`{"pathCheck":{"maxRTTMs":9,"mss":8961}}`, "mss",
		},
		{
			"path streams above the limit", "pathcheck_throughput",
			`{"pathCheck":{"maxRTTMs":9,"parallelStreams":65}}`, "parallelStreams",
		},
	}
	s := setupTestingTestServer(t)
	s.UseLicenseForTest(proLicense(t))
	token := getTestingAuthToken(t, s)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := startTestRaw(t, s, token, fmt.Sprintf(
				`{"interface":"lo","peer":"192.0.2.1","tests":[{"testType":%q,"config":%s}]}`, tc.testType, tc.config))
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), `"field":"`+tc.field+`"`) {
				t.Errorf("body = %s, want field %q", w.Body.String(), tc.field)
			}
		})
	}
}
