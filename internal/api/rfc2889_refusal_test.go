// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// A setting that no test uses is refused by name (stem#2521).
func TestRFC2889RefusesSettingsItCannotUse(t *testing.T) {
	forwarding := func(setting string) string {
		return `{"testType":"rfc2889_forwarding","config":{"rfc2889":{"frameSize":64,` + setting + `}}}`
	}
	s := setupTestingTestServer(t)
	s.UseLicenseForTest(proLicense(t))
	token := getTestingAuthToken(t, s)
	for _, tc := range []struct{ name, step, want string }{
		{"address count", forwarding(`"addressCount":8192`), "addressCount"},
		{"port count", forwarding(`"portCount":8`), "portCount"},
		{"pattern", forwarding(`"pattern":1`), "pattern"},
		{"loss above 100", forwarding(`"acceptableLoss":101`), "acceptableLoss"},
	} {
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
