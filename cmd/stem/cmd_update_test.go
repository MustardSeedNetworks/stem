// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"
)

// Flag combinations the verb refuses before it looks at privilege, the
// settings or the network.
func TestUpdateCmdRefusesConflictingFlags(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{args: []string{"--scheduled", "--source", "/srv/stem-releases"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"--scheduled", "--automatic", "on"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"--scheduled", "--check", "on"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"now"}, wantErr: `unexpected argument "now"`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			err := updateCmd(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("updateCmd(%q) = %v; want %q", tc.args, err, tc.wantErr)
			}
		})
	}
}

func TestApplyUpdateFlags(t *testing.T) {
	for _, tc := range []struct {
		name    string
		from    update.Settings
		opts    updateOptions
		want    update.Settings
		wantErr string
	}{
		{name: "check on", opts: updateOptions{check: "on"}, want: update.Settings{Check: true}},
		{
			name: "check and automatic on", opts: updateOptions{check: "on", automatic: "on"},
			want: update.Settings{Check: true, Automatic: true},
		},
		{
			name: "check off turns automatic off", from: update.Settings{Check: true, Automatic: true},
			opts: updateOptions{check: "off"}, want: update.Settings{},
		},
		{name: "automatic needs check", opts: updateOptions{automatic: "on"}, wantErr: "add --check on"},
		{name: "not on or off", opts: updateOptions{check: "yes"}, wantErr: `takes "on" or "off", not "yes"`},
		{
			name: "source kept with the opt-in", opts: updateOptions{check: "on", source: "/srv/stem-releases"},
			want: update.Settings{Check: true, Source: "/srv/stem-releases"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := map[string]bool{
				"check": tc.opts.check != "", "automatic": tc.opts.automatic != "", "source": tc.opts.source != "",
			}
			got, err := applyUpdateFlags(tc.from, tc.opts, set)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

// TestScheduledUpdateInstallsOnlyWhatIsDue: the triggers' run decides from
// the data directory alone, so nothing due means no install (and no network
// call), and a run holding the lock keeps the request for later.
func TestScheduledUpdateInstallsOnlyWhatIsDue(t *testing.T) {
	for _, tc := range []struct {
		name        string
		settings    update.Settings
		request     bool
		holdRun     bool
		unclaimed   bool
		wantInstall bool
		wantPending bool
		wantOutcome update.Outcome
	}{
		{name: "everything off", settings: update.Settings{}},
		{name: "request dropped while checking is off", request: true},
		{name: "check on, nothing requested", settings: update.Settings{Check: true}},
		{name: "requested", settings: update.Settings{Check: true}, request: true, wantInstall: true},
		{name: "automatic", settings: update.Settings{Check: true, Automatic: true}, wantInstall: true},
		{name: "automatic before setup", settings: update.Settings{Check: true, Automatic: true}, unclaimed: true},
		{name: "request dropped before setup", settings: update.Settings{Check: true}, request: true, unclaimed: true},
		{
			name: "a run holds the lock", settings: update.Settings{Check: true}, request: true, holdRun: true,
			wantPending: true, wantOutcome: update.OutcomeRunActive,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installed, pending, status := runScheduledCase(t, tc.settings, tc.request, tc.holdRun, !tc.unclaimed)
			if installed != tc.wantInstall {
				t.Fatalf("installed = %v, want %v", installed, tc.wantInstall)
			}
			if pending != tc.wantPending {
				t.Fatalf("request pending = %v, want %v", pending, tc.wantPending)
			}
			if tc.wantOutcome != "" && status.Outcome != tc.wantOutcome {
				t.Fatalf("status = %+v, want %s", status, tc.wantOutcome)
			}
		})
	}
}

// runScheduledCase runs one scheduled update over a data directory holding
// settings and, when asked, a request and a held run lock. It reports whether
// the install ran, whether a request is left, and the recorded outcome.
func runScheduledCase(
	t *testing.T, settings update.Settings, request, holdRun, claimed bool,
) (bool, bool, update.Status) {
	t.Helper()
	installed := false
	dir := t.TempDir()
	if err := update.SaveSettings(dir, settings); err != nil {
		t.Fatal(err)
	}
	if request {
		if err := update.SaveRequest(dir, update.Request{By: "admin"}); err != nil {
			t.Fatal(err)
		}
	}
	if holdRun {
		defer holdRunLockInAnotherProcess(t, dir)()
	}
	err := scheduledUpdate(t.Context(), slog.New(slog.DiscardHandler), dir, "0.45.1",
		func() (bool, error) { return claimed, nil },
		func(string) error {
			// Updater.Run takes the request once it holds the run lock.
			installed = true
			_, _, takeErr := update.TakeRequest(dir)
			return errors.Join(takeErr, update.ErrNotNewer)
		})
	if err != nil {
		t.Fatalf("scheduledUpdate: %v", err)
	}
	_, pending, err := update.PendingRequest(dir)
	if err != nil {
		t.Fatal(err)
	}
	status, _, err := update.LoadStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	return installed, pending, status
}

// holdRunLockInAnotherProcess holds the run lock the way the daemon does. The
// lock is per open file, so a second guard in this process sees it held.
func holdRunLockInAnotherProcess(t *testing.T, dir string) func() {
	t.Helper()
	release, err := update.NewRunGuard(dir).Acquire()
	if err != nil {
		t.Fatal(err)
	}
	if _, probeErr := update.NewRunGuard(dir).Acquire(); !errors.Is(probeErr, update.ErrRunLockHeld) {
		t.Skipf("this platform's run lock is per process, not per file: %v", probeErr)
	}
	return release
}

// TestRunUpdaterSetupFailureTakesTheRequest: the updater takes the request
// under the run lock; a failure before it gets there must take it too, or
// the request would outlive the attempt that answered it.
func TestRunUpdaterSetupFailureTakesTheRequest(t *testing.T) {
	dir := t.TempDir()
	if err := update.SaveRequest(dir, update.Request{By: "admin"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runUpdater(t.Context(), slog.New(slog.DiscardHandler), dir, "0.45.1", "not a source"); err == nil {
		t.Fatal("runUpdater with an unusable source succeeded")
	}
	if _, pending, err := update.PendingRequest(dir); err != nil || pending {
		t.Fatalf("request pending = %v (err %v), want it taken", pending, err)
	}
}
