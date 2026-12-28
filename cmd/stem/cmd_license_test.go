// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

// TestDisplayLicenseStatusOnAFreshInstall: with nothing on disk the operator
// must be told they are unlicensed and given both ways out.
func TestDisplayLicenseStatusOnAFreshInstall(t *testing.T) {
	licenseHome(t)
	mgr, err := loadLicenseAsReader()
	if err != nil {
		t.Fatalf("license.Load: %v", err)
	}

	out := captureStdout(t, func() { displayLicenseStatus(api.LicenseStatusOf(mgr)) })

	if !strings.Contains(out, "Status:    Not Activated") {
		t.Errorf("status output %q does not report an unactivated host", out)
	}
	for _, want := range []string{"stem license --trial", "stem license --activate"} {
		if !strings.Contains(out, want) {
			t.Errorf("status output is missing the %q hint:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "Device ID:") || !strings.Contains(out, "Platform:") {
		t.Errorf("status output omits the device fingerprint an activation needs:\n%s", out)
	}
}

// TestDisplayLicenseStatusInTrialMode reports the remaining days, which is the
// number the operator acts on.
func TestDisplayLicenseStatusInTrialMode(t *testing.T) {
	licenseHome(t)
	mgr, err := loadLicenseAsReader()
	if err != nil {
		t.Fatalf("license.Load: %v", err)
	}
	result := mgr.StartTrial()
	if !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}

	out := captureStdout(t, func() { displayLicenseStatus(api.LicenseStatusOf(mgr)) })

	started := captureStdout(t, func() { _ = reportActivation(*result) })
	if days := fmt.Sprintf("Days remaining: %d\n", license.TrialDays); !strings.Contains(started, days) ||
		!strings.Contains(out, days) {
		t.Errorf("want %q when the trial starts and right after it; got:\n%s\n%s", days, started, out)
	}
	if !strings.Contains(out, "Status:    Trial Mode") {
		t.Errorf("status output %q does not report the trial", out)
	}
	remaining := mgr.TrialDaysRemaining()
	if remaining <= 0 {
		t.Fatalf("a trial started just now has %d days remaining", remaining)
	}
	if !strings.Contains(out, "full access during trial") {
		t.Errorf("status output does not say the trial grants full access:\n%s", out)
	}
}

// TestLicenseCmdWarnsOnAnUnusableFile is the CLI half of #1312: when the state
// on disk is one Stem cannot stand behind, the operator asking about licensing
// is told so and told which file to replace. The warning is what makes a
// stripped or damaged licence visible — the entitlements are silently Free
// either way.
func TestLicenseCmdWarnsOnAnUnusableFile(t *testing.T) {
	for _, tt := range []struct {
		status string
		mode   os.FileMode
	}{
		{"malformed", 0o600},
		{"unreadable", 0},
	} {
		t.Run(tt.status, func(t *testing.T) {
			if tt.mode == 0 && (os.Geteuid() == 0 || runtime.GOOS == "windows") {
				t.Skip("file modes do not stop root or Windows from reading")
			}
			licenseHome(t)
			path := license.DefaultLicensePath()
			if err := os.WriteFile(path, []byte("not a license"), tt.mode); err != nil {
				t.Fatal(err)
			}

			out := captureStderr(t, func() {
				if cmdErr := licenseCmd([]string{"--status"}); cmdErr != nil {
					t.Errorf("licenseCmd --status: %v", cmdErr)
				}
			})

			want := "Warning: license file " + path + " is " + tt.status
			if !strings.Contains(out, want) {
				t.Errorf("status output does not warn that the licence file is unusable:\nwant %q in:\n%s", want, out)
			}
		})
	}
}

// TestLicenseStatusOfAKeyOfAnEarlierSigningKey: neither the warning nor the status,
// which the page shows too, asks for the same key again.
func TestLicenseStatusOfAKeyOfAnEarlierSigningKey(t *testing.T) {
	licenseHome(t)
	emptyDataDir(t)
	earlier, path := licensetest.NewIssuer(t), license.DefaultLicensePath()
	mgr := earlier.Manager(t, filepath.Dir(path))
	if res := mgr.Activate(earlier.Key(t, license.TierProfessional, time.Time{})); !res.Success {
		t.Fatalf("Activate = %+v", res)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	var status string
	warning := captureStderr(t, func() {
		status = captureStdout(t, func() {
			if err := licenseCmd([]string{"--status"}); err != nil {
				t.Error(err)
			}
		})
	})
	for name, out := range map[string]string{"warning": warning, "status": status} {
		if !strings.Contains(out, "Enter a new license key.") {
			t.Errorf("the %s:\n%s", name, out)
		}
	}
}

// TestDisplayLicenseStatusOnTheTrialsLastDay: a count of 1 is the last 24
// hours, in which Pro still works.
func TestDisplayLicenseStatusOnTheTrialsLastDay(t *testing.T) {
	out := captureStdout(t, func() {
		displayLicenseStatus(api.LicenseStatus{
			IsTrialMode: true, Activated: true, Tier: int(license.TierProfessional), DaysRemaining: 1,
		})
	})
	if !strings.Contains(out, "Days remaining: less than a day") || strings.Contains(out, "Expired") {
		t.Errorf("the trial's last day:\n%s", out)
	}
}

// TestDisplayLicenseStatusOfATrialThatHasNotBegun: the clock is wrong, and the
// trial has not ended.
func TestDisplayLicenseStatusOfATrialThatHasNotBegun(t *testing.T) {
	out := captureStdout(t, func() {
		displayLicenseStatus(api.LicenseStatus{
			IsTrialMode: true, Saved: true, Reason: license.ReasonTrialStart,
			Message: "no valid start", Hint: "Set the date",
		})
	})
	if !strings.Contains(out, "Not In Force") || !strings.Contains(out, "no valid start\nSet the date") ||
		strings.Contains(out, "Trial Expired") {
		t.Errorf("output:\n%s", out)
	}
}

// TestDisplayLicenseStatusOfAnUnusableFile gives the daemon's reason.
func TestDisplayLicenseStatusOfAnUnusableFile(t *testing.T) {
	out := captureStdout(t, func() {
		displayLicenseStatus(api.LicenseStatus{
			Message: "The saved license file cannot be read.",
			Hint:    "Activate a Pro key.",
		})
	})
	for _, want := range []string{"Status:    Not In Force", "cannot be read.", "Activate a Pro key."} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q:\n%s", want, out)
		}
	}
}

// TestLicenseCmdWithATrialOfAnEarlierVersion: without a service too, the command says that
// the trial is over, and that a removal does not bring another.
func TestLicenseCmdWithATrialOfAnEarlierVersion(t *testing.T) {
	licenseHome(t)
	emptyDataDir(t)
	licensetest.SaveEarlierTrial(t, filepath.Dir(license.DefaultLicensePath()))
	var status string
	warned := captureStderr(t, func() {
		status = captureStdout(t, func() {
			if err := licenseCmd([]string{"--status"}); err != nil {
				t.Error(err)
			}
		})
	})
	trial := func() string {
		return captureStderr(t, func() {
			if err := licenseCmd([]string{"--trial"}); err == nil {
				t.Error("a trial started")
			}
		})
	}
	refused := trial()
	_, refused, _ = strings.Cut(refused, "Error: ") // past the warning, which has the text too
	for name, out := range map[string]string{"warning": warned, "status": status, "trial": refused} {
		for _, want := range []string{"an earlier version", "cannot be started again", "`stem license --deactivate`"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s lacks %q:\n%s", name, want, out)
			}
		}
	}

	captureStdout(t, func() {
		captureStderr(t, func() {
			if err := licenseCmd([]string{"--deactivate"}); err != nil {
				t.Error(err)
			}
		})
	})
	if again := trial(); !strings.Contains(again, "already had a license or a trial") {
		t.Errorf("a trial after the removal:\n%s", again)
	}
}

// TestLicenseCmdRefusesATrialAfterARemoval: removing the trial says neither in the
// status nor to `--trial` that another one can start.
func TestLicenseCmdRefusesATrialAfterARemoval(t *testing.T) {
	licenseHome(t)
	emptyDataDir(t)
	captureStdout(t, func() {
		for _, flag := range []string{"--trial", "--deactivate"} {
			if err := licenseCmd([]string{flag}); err != nil {
				t.Fatalf("stem license %s: %v", flag, err)
			}
		}
	})

	refused := captureStderr(t, func() {
		if err := licenseCmd([]string{"--trial"}); err == nil {
			t.Error("a second trial started")
		}
	})
	for _, want := range []string{fndlicense.ReasonTrialUsed.Hint(), "already had a license or a trial"} {
		if !strings.Contains(refused, want) {
			t.Errorf("the refusal lacks %q:\n%s", want, refused)
		}
	}
	status := captureStdout(t, func() {
		if err := licenseCmd(nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(status, "Not Activated") || strings.Contains(status, "--trial") {
		t.Errorf("status after the removal:\n%s", status)
	}
}
