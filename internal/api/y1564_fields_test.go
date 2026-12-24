// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The Y.1564 generator has no color-aware metering (stem#1753). A run that asks for it
// must be refused, not measured without it while the request reads as honored.
func TestY1564RefusesSettingsTheGeneratorCannotApply(t *testing.T) {
	cases := []struct {
		field string
		value string
	}{
		{"colorAware", "true"},
	}

	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			s := setupTestingTestServer(t)
			s.UseLicenseForTest(proLicense(t))

			body := fmt.Sprintf(
				`{"interface":"lo","peer":"192.0.2.1","tests":[{"testType":"y1564_config",`+
					`"config":{"y1564":{"cir":100,%q:%s}}}]}`,
				tc.field, tc.value)
			w := startTestRaw(t, s, getTestingAuthToken(t, s), body)

			// The strict decoder refuses the field before any other check runs.
			if w.Code != http.StatusBadRequest ||
				!strings.Contains(responseMessage(t, w), "does not accept: "+tc.field) {
				t.Fatalf("status = %d, want the strict decoder's 400: %s", w.Code, w.Body.String())
			}
		})
	}
}
