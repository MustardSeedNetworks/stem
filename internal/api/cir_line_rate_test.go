// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The CIR counts frame bits, so a line carries less of it the smaller the
// frames are (stem#2549). The answer names the highest CIR that fits.
func TestCIRAboveWhatTheLineCarriesIsRefused(t *testing.T) {
	s, token, iface := startModuleServer(t, nil)
	s.UseLineRateForTest(1_000_000_000)
	for _, tc := range []struct {
		name, testType, frames string
		cir                    float64
		highest                string // empty when the line carries it
	}{
		{"fits at 1518", "y1564_perf", `"frameSizes":[1518]`, 986, ""},
		{"over at 1518", "y1564_perf", `"frameSizes":[1518]`, 987.1, "986.99"},
		{"the smallest size decides", "y1564_config", `"frameSizes":[1518,128]`, 900, "864.86"},
		{"MEF", "mef_config", `"frameSizes":[128]`, 1000, "864.86"},
		{"EIR over the line", "y1564_config", `"frameSizes":[1518],"eir":500`, 600, "986.99"},
		{"policing over the line", "y1564_config", `"frameSizes":[1518],"eir":100,"policing":true`, 800, "986.99"},
		{"policing fits", "y1564_config", `"frameSizes":[1518],"eir":100,"policing":true`, 700, ""},
		{"a mix by its mean", "y1564", `"emix":[{"size":128,"weight":1},{"size":512,"weight":1}]`, 950, "941.17"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := startTestRaw(t, s, token, fmt.Sprintf(
				`{"interface":%q,"tests":[{"testType":%q,"config":{"y1564":{"cir":%g,%s}}}]}`,
				iface, tc.testType, tc.cir, tc.frames))
			// With no peer, a CIR that fits is refused for the peer instead.
			want := `"field":"peer"`
			if tc.highest != "" {
				want = tc.highest + " Mbps"
			}
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want) {
				t.Errorf("answer = %d %s, want it to say %q", w.Code, w.Body.String(), want)
			}
		})
	}
}
