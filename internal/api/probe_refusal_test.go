// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Stem sends no Ethernet OAM, so the Y.1731 names and the MEP, MEG and CCM
// settings are refused rather than answered with UDP probes (stem#2545).
func TestProbeRefusesEthernetOAM(t *testing.T) {
	cases := []struct{ name, step, want string }{}
	for _, name := range []string{"y1731_delay", "y1731_loss", "y1731_slm", "y1731_loopback"} {
		cases = append(cases, struct{ name, step, want string }{
			name, `{"testType":"` + name + `"}`, "EtherType 0x8902",
		})
	}
	for _, setting := range []string{
		`"mepId":1`, `"megLevel":4`, `"megId":"MSN"`, `"ccmInterval":1000`, `"priority":6`, `"priorityTagged":true`,
		`"duration":60`,
	} {
		field, _, _ := strings.Cut(strings.Trim(setting, `"`), `"`)
		cases = append(cases, struct{ name, step, want string }{
			field, fmt.Sprintf(`{"testType":"udp_probe","config":{"probe":{%s}}}`, setting), field,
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
				t.Errorf("body = %s, want it to say %q", w.Body.String(), tc.want)
			}
		})
	}
}
