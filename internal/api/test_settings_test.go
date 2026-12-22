// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestTestSettingsRefuseWhatATestCannotHonour(t *testing.T) {
	cases := []struct{ name, testType, config, field string }{
		{"TSN loss limit below 0", "tsn_latency", `{"tsn":{"maxLossPct":-0.1}}`, "maxLossPct"},
		{"TSN loss limit above 100", "tsn_latency", `{"tsn":{"maxLossPct":100.1}}`, "maxLossPct"},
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
