// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A setting the run would not honour is refused by name, never dropped
// (stem#1759). The generator sends one way only, so there is no bidirectional
// run to ask for.
func TestRFC2544RefusesSettingsTheRunCannotHonour(t *testing.T) {
	cases := []struct {
		name        string
		field       string
		value       string
		wantMessage string
	}{
		{"bidirectional", "bidirectional", "true", "does not accept: bidirectional"},
		{"step below the finest", "stepSize", "0.05", "must be from 0.1 to 50"},
		{"step above the coarsest", "stepSize", "60", "must be from 0.1 to 50"},
		{"negative step", "stepSize", "-10", "must be from 0.1 to 50"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := setupTestingTestServer(t)
			s.UseLicenseForTest(proLicense(t))

			body := fmt.Sprintf(
				`{"interface":"lo","peer":"192.0.2.1","tests":[{"testType":"rfc2544_frame_loss",`+
					`"config":{"rfc2544":{"duration":1,%q:%s}}}]}`,
				tc.field, tc.value)
			w := startTestRaw(t, s, getTestingAuthToken(t, s), body)

			if w.Code != http.StatusBadRequest || !strings.Contains(responseMessage(t, w), tc.wantMessage) {
				t.Fatalf("status = %d, want a 400 saying %q: %s", w.Code, tc.wantMessage, w.Body.String())
			}
			if want := fmt.Sprintf(`"field":%q`, tc.field); !strings.Contains(w.Body.String(), want) {
				t.Errorf("the error does not name its field (%s): %s", want, w.Body.String())
			}
		})
	}
}
