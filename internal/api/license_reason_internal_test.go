// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

// TestEveryLicenseReasonHasItsSentences fails when roots gives a reason that the
// page cannot say.
func TestEveryLicenseReasonHasItsSentences(t *testing.T) {
	t.Parallel()
	for _, language := range []string{"en", "es"} {
		raw, err := os.ReadFile(filepath.Join("..", "i18n", "locales", language, "errors.json"))
		if err != nil {
			t.Fatal(err)
		}
		var sentences struct {
			License struct {
				Reason map[fndlicense.Reason]struct{ Message, Hint string } `json:"reason"`
			} `json:"license"`
		}
		if err = json.Unmarshal(raw, &sentences); err != nil {
			t.Fatal(err)
		}
		for _, reason := range fndlicense.Reasons() {
			if said := sentences.License.Reason[reason]; said.Message == "" || said.Hint == "" {
				t.Errorf("%s: no sentences for %q: %+v", language, reason, said)
			}
		}
		if got, want := len(sentences.License.Reason), len(fndlicense.Reasons()); got != want {
			t.Errorf("%s: sentences for %d reasons, roots has %d", language, got, want)
		}
	}
}

// TestARemovedLicenseBringsNoTrial removes a trial and a license: neither offers a
// trial again, the refusal names its reason, and a key still activates.
func TestARemovedLicenseBringsNoTrial(t *testing.T) {
	t.Parallel()
	issuer := licensetest.NewIssuer(t)
	key := issuer.Key(t, license.TierProfessional, time.Time{})
	for name, use := range map[string]func(*license.Manager) *fndlicense.ActivationResult{
		"trial":   (*license.Manager).StartTrial,
		"license": func(m *license.Manager) *fndlicense.ActivationResult { return m.Activate(key) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mgr := issuer.Manager(t, dir)
			if res := use(mgr); !res.Success {
				t.Fatal(res.Message)
			}
			if err := mgr.Deactivate(); err != nil {
				t.Fatal(err)
			}
			s := &Server{licenseManager: issuer.Manager(t, dir)}

			if status := LicenseStatusOf(s.licenseManager); status.TrialAvailable || status.Activated {
				t.Errorf("status after the removal: %+v", status)
			}
			w := httptest.NewRecorder()
			s.handleLicenseTrial(w, httptest.NewRequest(http.MethodPost, "/api/v1/license/trial", http.NoBody))
			refused := decodeRefusal(t, w)
			if w.Code != apierr.InvalidInput.HTTPStatus() || refused.Reason != fndlicense.ReasonTrialUsed ||
				refused.Message == "" || refused.Hint == "" || refused.RequestID == "" {
				t.Errorf("a trial after the removal: %d %s", w.Code, w.Body)
			}
			if res := s.licenseManager.Activate(key); !res.Success {
				t.Errorf("a key after the removal: %s", res.Message)
			}
		})
	}
}

// TestAHostWithoutLicensingSaysHowToFixIt: the page shows the cause and the fix, not
// a pointer to the log, and an entered key is refused with the same.
func TestAHostWithoutLicensingSaysHowToFixIt(t *testing.T) {
	t.Parallel()
	typed := &fndlicense.RejectError{Reason: fndlicense.ReasonNoMachineID, Message: "no machine ID"}
	for name, tc := range map[string]struct {
		cause              error
		reason             fndlicense.Reason
		wantText, wantHint string
	}{
		"no machine ID": {
			fmt.Errorf("start: %w", typed), typed.Reason, typed.Message, typed.Hint(),
		},
		"another cause": {
			errors.New("disk"), "", errLicensingUnavailable.Message, errLicensingUnavailable.Hint,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &Server{licenseError: tc.cause}
			w := httptest.NewRecorder()
			s.handleLicense(w, httptest.NewRequest(http.MethodGet, "/api/v1/license", http.NoBody))
			var status LicenseStatus
			if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
				t.Fatal(err)
			}
			if status.Reason != tc.reason || status.Message != tc.wantText || status.Hint != tc.wantHint ||
				status.Activated || !slices.Equal(status.Features, license.FreeFeatures()) {
				t.Errorf("status %+v", status)
			}

			w = httptest.NewRecorder()
			s.handleLicenseActivate(w, httptest.NewRequest(http.MethodPost, "/api/v1/license/activate", http.NoBody))
			refused := decodeRefusal(t, w)
			if w.Code != http.StatusServiceUnavailable || refused.Reason != tc.reason || refused.Hint != tc.wantHint {
				t.Errorf("a key: %d %s", w.Code, w.Body)
			}
		})
	}
}

func decodeRefusal(t *testing.T, w *httptest.ResponseRecorder) LicenseRefused {
	t.Helper()
	var refused LicenseRefused
	if err := json.Unmarshal(w.Body.Bytes(), &refused); err != nil {
		t.Fatal(err)
	}
	return refused
}
