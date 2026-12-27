// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

const day = 24 * time.Hour

// paidTerm is one paid license at one moment.
type paidTerm struct {
	name string
	// lasts is the license's length, zero without an end; then passes.
	lasts, passes time.Duration
	term          string
	days          int
	message, hint string
}

// TestAPaidLicenseTerm follows licenses to their end: the warnings from 30 and
// 7 days, and Free with the way to renew once it has passed.
func TestAPaidLicenseTerm(t *testing.T) {
	const renew = "To renew, contact Mustard Seed Networks"
	for _, tc := range []paidTerm{
		{"no end", 0, 400 * day, "active", 0, "Licensed: Professional", ""},
		{"31 days left", 31 * day, 0, "active", 31, "Licensed: Professional", ""},
		{"30 days left", 31 * day, day, "ending", 30, "in 30 days", renew},
		{"7 days left", 31 * day, 24 * day, "last_days", 7, "in 7 days", renew},
		{"expired", 31 * day, 32 * day, "expired", 0, "The license expired on 2000-02-01 (UTC).", renew},
	} {
		t.Run(tc.name, func(t *testing.T) { synctest.Test(t, tc.check) })
	}
}

func (tc paidTerm) check(t *testing.T) {
	var end time.Time
	if tc.lasts != 0 {
		end = time.Now().Add(tc.lasts)
	}
	mgr := licensetest.PaidManager(t, end)
	time.Sleep(tc.passes)

	got := LicenseStatusOf(mgr)
	if got.Term != tc.term || got.DaysRemaining != tc.days || !got.ExpiresAt.Equal(end) {
		t.Errorf("term %q, %d days, ends %s; want %q, %d, %s",
			got.Term, got.DaysRemaining, got.ExpiresAt, tc.term, tc.days, end)
	}
	if !strings.Contains(got.Message, tc.message) || !strings.HasPrefix(got.Hint, tc.hint) ||
		(tc.hint == "") != (got.Hint == "") {
		t.Errorf("message %q, hint %q; want %q and %q", got.Message, got.Hint, tc.message, tc.hint)
	}
	want := license.ProFeatures()
	if tc.term == "expired" {
		want = license.FreeFeatures()
	}
	if got.Activated != (tc.term != "expired") || !slices.Equal(got.Features, want) {
		t.Errorf("activated %v with %v, want %v", got.Activated, got.Features, want)
	}
	if got.TrialAvailable {
		t.Error("a trial is offered to a host with a license key")
	}
}

// TestARefusedTestFitsTheInstall: only a host that can still have the trial is
// offered it.
func TestARefusedTestFitsTheInstall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fresh, err := license.LoadFromDir(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		tried, err := license.LoadFromDir(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		startTrial(t, tried)
		expired := licensetest.PaidManager(t, time.Now().Add(day))
		time.Sleep((license.TrialDays + 1) * day)

		for name, tc := range map[string]struct {
			mgr       *license.Manager
			why, hint string
		}{
			"fresh":       {fresh, "this install does not have one", "Start a 14-day Pro trial"},
			"trial ended": {tried, "this install does not have one", "Activate a Pro key"},
			"expired":     {expired, "this install's license expired on 2000-01-02 (UTC)", "To renew, contact"},
		} {
			refused, ok := apierr.As((&Server{licenseManager: tc.mgr}).testNeedsPro("rfc2544"))
			if !ok {
				t.Fatalf("%s: no refusal", name)
			}
			if !strings.Contains(refused.Message, tc.why) || !strings.HasPrefix(refused.Hint, tc.hint) {
				t.Errorf("%s: %q, %q; want %q and %q", name, refused.Message, refused.Hint, tc.why, tc.hint)
			}
		}
		if got := LicenseStatusOf(tried); got.Activated || !slices.Equal(got.Features, license.FreeFeatures()) {
			t.Errorf("an ended trial: activated %v with %v", got.Activated, got.Features)
		}
		if got := LicenseStatusOf(tried); got.Reason != license.ReasonTrialEnded || !got.Saved ||
			!got.ExpiresAt.Equal(time.Now().Add(-day)) {
			t.Errorf("an ended trial: reason %q, saved %v, ended %s", got.Reason, got.Saved, got.ExpiresAt)
		}
		requireTrialEndedRefusal(t, tried)
	})
}

func requireTrialEndedRefusal(t *testing.T, mgr *license.Manager) {
	t.Helper()
	w := httptest.NewRecorder()
	(&Server{licenseManager: mgr}).handleLicenseTrial(w,
		httptest.NewRequest(http.MethodPost, "/api/v1/license/trial", http.NoBody))
	if refused := decodeRefusal(t, w); refused.Reason != license.ReasonTrialEnded || refused.Hint == "" {
		t.Errorf("a second trial: %+v", refused)
	}
}

// TestATrialThatHasNotBegun: on a host whose clock went back, the trial is not
// said to have ended, and none is started in its place.
func TestATrialThatHasNotBegun(t *testing.T) {
	dir := t.TempDir()
	load := func(t *testing.T) *license.Manager {
		t.Helper()
		mgr, err := license.LoadFromDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return mgr
	}
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(day)
		startTrial(t, load(t))
	})
	synctest.Test(t, func(t *testing.T) { // which begins a day before
		mgr := load(t)
		got := LicenseStatusOf(mgr)
		if got.Reason != license.ReasonTrialStart || got.Hint != trialStartHint || !got.ExpiresAt.IsZero() ||
			got.Activated || got.TrialAvailable || !got.Saved || !slices.Equal(got.Features, license.FreeFeatures()) {
			t.Errorf("status %+v", got)
		}
		if res := mgr.StartTrial(); res.Success {
			t.Errorf("a trial was started: %+v", res)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(2 * day)
		if got := LicenseStatusOf(load(t)); !got.Activated || got.DaysRemaining != license.TrialDays-1 {
			t.Errorf("with the clock right again: %+v", got)
		}
	})
}

// TestTheTrialLastsToItsEnd: under a day before the end the count is 0, and Pro
// still works.
func TestTheTrialLastsToItsEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mgr, err := license.LoadFromDir(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if res := mgr.StartTrial(); !res.Success {
			t.Fatal(res.Message)
		}
		time.Sleep(license.TrialDays*day - time.Hour)

		got := LicenseStatusOf(mgr)
		if !got.Activated || got.DaysRemaining != 1 || !slices.Equal(got.Features, license.ProFeatures()) {
			t.Errorf("activated %v, %d days, %v; want Pro with 1 day", got.Activated, got.DaysRemaining, got.Features)
		}
		if got.Message != "Trial mode: less than a day remaining" || got.Hint != "" {
			t.Errorf("message %q, hint %q", got.Message, got.Hint)
		}
	})
}

// TestAStoredKeyThatIsNotInForce: the key stays on disk and grants nothing, so the
// page needs a reason and a next step beside it.
func TestAStoredKeyThatIsNotInForce(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	other, err := fndlicense.NewManagerWithDir(
		fndlicense.NewVerifier(pub, license.Policy()), license.Policy(), dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	key, err := licensetest.Key(priv, license.TierProfessional, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if res := other.Activate(key); !res.Success {
		t.Fatal(res.Message)
	}

	mgr, err := license.LoadFromDir(dir) // which does not trust who signed the key
	if err != nil {
		t.Fatal(err)
	}
	if state := mgr.GetState(); state == nil || mgr.Term().State != fndlicense.TermNone {
		t.Fatalf("state %v, term %q: this needs a stored key without a term", state != nil, mgr.Term().State)
	}
	got := LicenseStatusOf(mgr)
	if got.Activated || got.Term != "" || got.LicenseKey == "" || got.TrialAvailable {
		t.Errorf("activated %v, term %q, key shown %v, trial offered %v",
			got.Activated, got.Term, got.LicenseKey != "", got.TrialAvailable)
	}
	if got.Reason != fndlicense.ReasonBadSignature || !got.Saved {
		t.Errorf("reason %q, saved %v", got.Reason, got.Saved)
	}
	if got.Message == "" || got.Hint == "" {
		t.Errorf("message %q, hint %q: want a reason and a next step", got.Message, got.Hint)
	}
}

// TestAHostWithoutAUsableLicense: Free, and the reason when there is a file.
func TestAHostWithoutAUsableLicense(t *testing.T) {
	for name, tc := range map[string]struct {
		file          func(path string) error
		message, hint string
		reason        fndlicense.Reason
	}{
		"no file": {func(string) error { return nil }, "No license. Start a trial", "", ""},
		"activated on another computer": {
			func(path string) error { return os.WriteFile(path, make([]byte, 64), 0o600) },
			"cannot be opened on this device", "Enter your current license key.", fndlicense.ReasonWrongDevice,
		},
		"unreadable": {
			func(path string) error { return os.Mkdir(path, 0o700) },
			"The saved license file cannot be read.", activateHint, license.ReasonUnreadable,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := tc.file(filepath.Join(dir, license.FileName)); err != nil {
				t.Fatal(err)
			}
			mgr, err := license.LoadFromDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			got := LicenseStatusOf(mgr)
			if !strings.Contains(got.Message, tc.message) || got.Hint != tc.hint {
				t.Errorf("message %q, hint %q; want %q and %q", got.Message, got.Hint, tc.message, tc.hint)
			}
			if got.Activated || !slices.Equal(got.Features, license.FreeFeatures()) {
				t.Errorf("activated %v with %v, want Free", got.Activated, got.Features)
			}
			if saved := name != "no file"; got.Reason != tc.reason || got.Saved != saved ||
				got.TrialAvailable == saved {
				t.Errorf(
					"reason %q, saved %v, trial offered %v; want %q",
					got.Reason,
					got.Saved,
					got.TrialAvailable,
					tc.reason,
				)
			}
		})
	}
}
