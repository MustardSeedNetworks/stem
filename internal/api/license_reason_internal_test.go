// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

// TestEveryFeatureHasItsName: the License page lists what a license holds.
func TestEveryFeatureHasItsName(t *testing.T) {
	t.Parallel()
	for _, language := range []string{"en", "es"} {
		raw, err := os.ReadFile(filepath.Join("..", "i18n", "locales", language, "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		var names struct {
			License struct {
				Features map[string]string `json:"features"`
			} `json:"license"`
		}
		if err = json.Unmarshal(raw, &names); err != nil {
			t.Fatal(err)
		}
		for _, feature := range license.ProFeatures() {
			if names.License.Features[feature] == "" {
				t.Errorf("%s: no name for %q", language, feature)
			}
		}
		if got, want := len(names.License.Features), len(license.ProFeatures()); got != want {
			t.Errorf("%s: names for %d features, Pro has %d", language, got, want)
		}
	}
}

// TestEveryLicenseReasonHasItsSentences fails when the API gives a reason that the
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
		for _, reason := range license.Reasons() {
			if said := sentences.License.Reason[reason]; said.Message == "" || said.Hint == "" {
				t.Errorf("%s: no sentences for %q: %+v", language, reason, said)
			}
		}
		if got, want := len(sentences.License.Reason), len(license.Reasons()); got != want {
			t.Errorf("%s: sentences for %d reasons, the API has %d", language, got, want)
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

			if status := LicenseStatusOf(s.licenseManager); status.TrialAvailable || status.Activated || status.Saved {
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
			errors.New("disk"), license.ReasonUnavailable, licensingUnavailableMessage, licensingUnavailableHint,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &Server{licenseError: tc.cause, licenseSaved: true}
			w := httptest.NewRecorder()
			s.handleLicense(w, httptest.NewRequest(http.MethodGet, "/api/v1/license", http.NoBody))
			var status LicenseStatus
			if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
				t.Fatal(err)
			}
			if status.Reason != tc.reason || status.Message != tc.wantText || status.Hint != tc.wantHint ||
				status.Activated || !status.Saved || !slices.Equal(status.Features, license.FreeFeatures()) {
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

// TestAKeyBesideADamagedLicenseIsNotAskedForAgain: who entered a new key learns that it could
// not be saved. Only a trial is refused because of the file in its way.
func TestAKeyBesideADamagedLicenseIsNotAskedForAgain(t *testing.T) {
	t.Parallel()
	issuer := licensetest.NewIssuer(t)
	dir := filepath.Join(t.TempDir(), "license")
	if err := errors.Join(os.Mkdir(dir, 0o700),
		os.WriteFile(filepath.Join(dir, license.FileName), []byte("damaged"), 0o600)); err != nil {
		t.Fatal(err)
	}
	s := &Server{licenseManager: issuer.Manager(t, dir)}
	// Nothing can be written into a directory that is now a file, whoever runs the test.
	if err := errors.Join(os.RemoveAll(dir), os.WriteFile(dir, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(LicenseActivateRequest{LicenseKey: issuer.Key(t, license.TierProfessional, time.Time{})})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		handle http.HandlerFunc
		want   fndlicense.Reason
	}{
		"a key":   {s.handleLicenseActivate, license.ReasonNotSaved},
		"a trial": {s.handleLicenseTrial, fndlicense.ReasonWrongDevice},
	} {
		w := httptest.NewRecorder()
		tc.handle(w, httptest.NewRequest(http.MethodPost, "/api/v1/license", bytes.NewReader(body)))
		if refused := decodeRefusal(t, w); refused.Reason != tc.want {
			t.Errorf("%s: %s, want the reason %s", name, w.Body, tc.want)
		}
	}
}

// TestATrialOfAnEarlierVersion: its file does not open here. The status and the refused trial
// say that the trial is over, and removing the file does not bring another.
func TestATrialOfAnEarlierVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	licensetest.SaveEarlierTrial(t, dir)
	s := &Server{licenseManager: licensetest.NewIssuer(t).Manager(t, dir)}
	trial := func() LicenseRefused {
		w := httptest.NewRecorder()
		s.handleLicenseTrial(w, httptest.NewRequest(http.MethodPost, "/api/v1/license/trial", http.NoBody))
		return decodeRefusal(t, w)
	}

	status, refused := LicenseStatusOf(s.licenseManager), trial()
	if status.Message != cannotOpenMessage || status.Hint != cannotOpenHint ||
		status.Reason != fndlicense.ReasonWrongDevice || status.TrialAvailable {
		t.Errorf("status: %+v", status)
	}
	if refused.Message != cannotOpenMessage || refused.Hint != cannotOpenHint ||
		refused.Reason != fndlicense.ReasonWrongDevice {
		t.Errorf("a trial: %+v", refused)
	}

	if err := s.licenseManager.Deactivate(); err != nil {
		t.Fatal(err)
	}
	if refused = trial(); refused.Reason != fndlicense.ReasonTrialUsed {
		t.Errorf("a trial after the removal: %+v", refused)
	}
	if got := LicenseStatusOf(s.licenseManager); got.Reason != "" || got.Saved || got.TrialAvailable {
		t.Errorf("status after the removal: %+v", got)
	}
}

// The page's text for this reason and the command's are one text.
func TestTheTextOfAFileThatDoesNotOpenIsThePagesText(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "i18n", "locales", "en", "errors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		License struct {
			Reason map[string]struct{ Message, Hint string }
		}
	}
	if err = json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	if got := page.License.Reason[string(fndlicense.ReasonWrongDevice)]; got.Message != cannotOpenMessage ||
		got.Hint != cannotOpenHint {
		t.Errorf("the page says %+v", got)
	}
}

// TestALicenseSavedWithADiskErrorIsSaidToBeSaved: roots reports a failure, and the manager
// holds the new license all the same.
func TestALicenseSavedWithADiskErrorIsSaidToBeSaved(t *testing.T) {
	t.Parallel()
	issuer := licensetest.NewIssuer(t)
	before := time.Now()
	manager := issuer.Manager(t, t.TempDir())
	if res := manager.Activate(issuer.Key(t, license.TierProfessional, time.Time{})); !res.Success {
		t.Fatal(res.Message)
	}
	for name, tc := range map[string]struct {
		manager *license.Manager
		began   time.Time
		refused fndlicense.Reason
		want    fndlicense.Reason
	}{
		"the new license is in place": {manager, before, "", license.ReasonSavedWithError},
		"an older one still is":       {manager, time.Now().Add(time.Second), "", license.ReasonNotSaved},
		"there is none":               {issuer.Manager(t, t.TempDir()), before, "", license.ReasonNotSaved},
		"another key ended":           {manager, before, fndlicense.ReasonExpired, fndlicense.ReasonExpired},
	} {
		w := httptest.NewRecorder()
		(&Server{licenseManager: tc.manager}).refuseKey(w,
			httptest.NewRequest(http.MethodPost, "/api/v1/license/activate", http.NoBody),
			&fndlicense.ActivationResult{Message: "sync", Reason: tc.refused, Hint: tc.refused.Hint()}, tc.began)
		if refused := decodeRefusal(t, w); refused.Reason != tc.want || refused.Hint == "" ||
			strings.Contains(w.Body.String(), "sync") != (tc.refused != "") {
			t.Errorf("%s: %s, want the reason %s and no words of the disk", name, w.Body, tc.want)
		}
	}
}

// TestEveryFeatureOfARouteHasItsRefusal: each says what needs Pro, and none is worded as
// another.
func TestEveryFeatureOfARouteHasItsRefusal(t *testing.T) {
	t.Parallel()
	said := map[i18n.Refusal]string{}
	for _, policy := range RouteManifest() {
		if policy.Feature == "" {
			continue
		}
		words := routeNeedsPro(policy.Feature)
		for _, refusal := range []i18n.Refusal{words.none, words.trial, words.expired} {
			if other, used := said[refusal]; refusal == "" || used && other != policy.Feature {
				t.Errorf("%s: %q, also of %q", policy.Feature, refusal, other)
			}
			said[refusal] = policy.Feature
		}
	}
	if len(said) == 0 {
		t.Fatal("no route needs a feature")
	}
	defer func() {
		if recover() == nil {
			t.Error("a route that needs a feature without words registers")
		}
	}()
	(&Server{}).featureGate(license.FeatureTSN)
}

// TestALostLicenseWithoutLicensingIsKnown: a host on which licensing cannot start
// says on every page only that a license it has does not work.
func TestALostLicenseWithoutLicensingIsKnown(t *testing.T) {
	t.Parallel()
	issuer := licensetest.NewIssuer(t)
	for name, tc := range map[string]struct {
		file func(t *testing.T, dir string)
		want bool
	}{
		"nothing":   {func(*testing.T, string) {}, false},
		"a trial":   {func(t *testing.T, dir string) { startTrial(t, issuer.Manager(t, dir)) }, true},
		"a removed": {func(t *testing.T, dir string) { removeTrial(t, issuer.Manager(t, dir)) }, false},
		"damaged": {func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, license.FileName), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, true},
		"not a file": {func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, license.FileName), 0o700); err != nil {
				t.Fatal(err)
			}
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tc.file(t, dir)
			trust, err := auth.Trust(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := license.Saved(dir, trust); got != tc.want {
				t.Errorf("saved: %v, want %v", got, tc.want)
			}
		})
	}
}

func startTrial(t *testing.T, mgr *license.Manager) {
	t.Helper()
	if res := mgr.StartTrial(); !res.Success {
		t.Fatal(res.Message)
	}
}

func removeTrial(t *testing.T, mgr *license.Manager) {
	t.Helper()
	startTrial(t, mgr)
	if err := mgr.Deactivate(); err != nil {
		t.Fatal(err)
	}
}

// TestEveryRefusalHasAReason: roots gives none when saving fails or when what is saved
// stands in the way of a trial, and the page has no sentence for a refusal without one.
func TestEveryRefusalHasAReason(t *testing.T) {
	t.Parallel()
	issuer := licensetest.NewIssuer(t)
	key := issuer.Key(t, license.TierProfessional, time.Time{})
	refusal := func(t *testing.T, dir string, spoil func() error, path, body string) LicenseRefused {
		t.Helper()
		s := &Server{licenseManager: issuer.Manager(t, dir)}
		if err := spoil(); err != nil {
			t.Fatal(err)
		}
		handler := s.handleLicenseActivate
		if path == "trial" {
			handler = s.handleLicenseTrial
		}
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodPost, "/api/v1/license/"+path, strings.NewReader(body)))
		if strings.Contains(w.Body.String(), dir) {
			t.Errorf("the answer names the directory: %s", w.Body)
		}
		return decodeRefusal(t, w)
	}

	for path, body := range map[string]string{"activate": `{"licenseKey":"` + key + `"}`, "trial": ""} {
		dir := filepath.Join(t.TempDir(), "license")
		refused := refusal(t, dir, func() error { // a file where the directory belongs
			return errors.Join(os.RemoveAll(dir), os.WriteFile(dir, nil, 0o600))
		}, path, body)
		if refused.Reason != license.ReasonNotSaved || refused.Code != apierr.Internal || refused.Hint == "" {
			t.Errorf("%s that cannot be saved: %+v", path, refused)
		}
	}

	for reason, file := range map[fndlicense.Reason]func(path string) error{
		fndlicense.ReasonWrongDevice: func(path string) error { return os.WriteFile(path, make([]byte, 64), 0o600) },
		license.ReasonUnreadable:     func(path string) error { return os.Mkdir(path, 0o700) },
	} {
		dir := t.TempDir()
		if err := file(filepath.Join(dir, license.FileName)); err != nil {
			t.Fatal(err)
		}
		refused := refusal(t, dir, func() error { return nil }, "trial", "")
		if refused.Reason != reason || refused.Hint == "" {
			t.Errorf("a trial beside a file that is %s: %+v", reason, refused)
		}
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

// TestTheRefusalOfAnEndedKeyHasItsDate: the page says it in its own language.
func TestTheRefusalOfAnEndedKeyHasItsDate(t *testing.T) {
	t.Parallel()
	issuer := licensetest.NewIssuer(t)
	ended := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	body, err := json.Marshal(LicenseActivateRequest{LicenseKey: issuer.Key(t, license.TierProfessional, ended)})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{licenseManager: issuer.Manager(t, t.TempDir())}
	w := httptest.NewRecorder()
	s.handleLicenseActivate(w, httptest.NewRequest(http.MethodPost, "/api/v1/license/activate", bytes.NewReader(body)))
	if refused := decodeRefusal(t, w); refused.Reason != fndlicense.ReasonExpired || !refused.ExpiresAt.Equal(ended) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// TestAnAPITokenIsNotToldWhereTheLicenseIs: the administrator is, to repair it.
func TestAnAPITokenIsNotToldWhereTheLicenseIs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	licensetest.SaveLater(t, dir) // a refusal that names the file
	s := &Server{licenseManager: licensetest.NewIssuer(t).Manager(t, dir)}
	get := func(ctx context.Context) string {
		w := httptest.NewRecorder()
		s.handleLicense(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/license", http.NoBody))
		return w.Body.String()
	}
	if got := get(t.Context()); !strings.Contains(got, dir) {
		t.Errorf("the administrator is not told the file: %s", got)
	}
	got := get(context.WithValue(t.Context(), apiTokenKey{}, apitoken.Token{Scope: apitoken.Run}))
	if strings.Contains(got, dir) || !strings.Contains(got, "file cannot be used") {
		t.Errorf("an API token is told %s", got)
	}
}

// A license that a newer Stem saved keeps its reason and step.
func TestALicenseOfANewerVersion(t *testing.T) {
	t.Parallel()
	const file = "/var/lib/stem/.license"
	message, hint, reason := unusableFile(errors.Join(errors.New("load"), &fndlicense.RejectError{
		Reason: fndlicense.ReasonNewerVersion, Message: "The license file " + file + " was written by a newer version.",
	}))
	if reason != fndlicense.ReasonNewerVersion || hint != reason.Hint() || !strings.Contains(message, file) {
		t.Errorf("message %q, hint %q, reason %q", message, hint, reason)
	}
}

// Whatever the reason, one that roots adds included, a message that names the license
// file does not reach an API token.
func TestNoReasonTellsAnAPITokenWhereTheLicenseIs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, reason := range license.Reasons() {
		message, hint, said := unusableFile(&fndlicense.RejectError{
			Reason: reason, Message: "The license file " + filepath.Join(dir, license.FileName) + " is refused.",
		})
		if got := messageWithoutFile(LicenseStatus{Message: message, Reason: said}); got == "" ||
			strings.Contains(got+hint, dir) {
			t.Errorf("%s: an API token is told %q, %q", reason, got, hint)
		}
	}
	const plain = "The license expired on 2026-12-01 (UTC)."
	if got := messageWithoutFile(LicenseStatus{Message: plain}); got != plain {
		t.Errorf("a message without the file became %q", got)
	}
}
