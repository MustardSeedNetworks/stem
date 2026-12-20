// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// Flag combinations the verb refuses before it looks at privilege, the
// settings or the network.
func TestUpdateCmdRefusesConflictingFlags(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{args: []string{"--scheduled", "--source", "/srv/stem-releases"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"--scheduled", "--mode", "automatic"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"--check", "on"}, wantErr: "flag provided but not defined: -check"},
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

func TestChangeUpdateSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		from    string // update.json as found; empty for none
		opts    updateOptions
		want    update.Settings
		wantErr string
	}{
		{name: "check", opts: updateOptions{mode: "check"}, want: update.Settings{Mode: update.ModeCheck}},
		{
			name: "automatic", opts: updateOptions{mode: "automatic"},
			want: update.Settings{Mode: update.ModeAutomatic},
		},
		{
			name: "off keeps the source", from: `{"mode":"check","source":"/srv/stem-releases"}`,
			opts: updateOptions{mode: "off"}, want: update.Settings{Mode: update.ModeOff, Source: "/srv/stem-releases"},
		},
		{
			name: "source alone keeps the default mode", opts: updateOptions{source: "/srv/stem-releases"},
			want: update.Settings{Mode: update.ModeCheck, Source: "/srv/stem-releases"},
		},
		{name: "not a mode", opts: updateOptions{mode: "on"}, wantErr: `--mode: update mode must be`},
		{
			name: "a file from before modes is replaced", from: `{"check":true,"automatic":false}`,
			opts: updateOptions{mode: "off"}, want: update.Settings{Mode: update.ModeOff},
		},
		{
			name: "a file from before modes needs --mode", from: `{"check":true,"automatic":false}`,
			opts: updateOptions{source: "/srv/stem-releases"}, wantErr: "give --mode to rewrite it",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeUpdateSettings(t, dir, tc.from)
			set := map[string]bool{"mode": tc.opts.mode != "", "source": tc.opts.source != ""}
			err := changeUpdateSettings(io.Discard, slog.New(slog.DiscardHandler), dir, tc.opts, set)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := update.LoadSettings(dir)
			if err != nil || got != tc.want {
				t.Fatalf("saved %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

// writeUpdateSettings writes update.json as an earlier release or an operator
// left it; an empty body writes none.
func writeUpdateSettings(t *testing.T, dir, body string) {
	t.Helper()
	if body == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, update.SettingsName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestScheduledUpdateInstallsOnlyWhatIsDue: the triggers' run decides from
// the data directory alone, so nothing due means no install (and no network
// call), and a run holding the lock keeps the request for later. A rollback
// request calls out nowhere, so it is due whatever the mode and the setup
// state.
func TestScheduledUpdateInstallsOnlyWhatIsDue(t *testing.T) {
	off := update.Settings{Mode: update.ModeOff}
	check := update.Settings{Mode: update.ModeCheck}
	automatic := update.Settings{Mode: update.ModeAutomatic}
	for _, tc := range []struct {
		name        string
		settings    update.Settings
		request     update.Action
		holdRun     bool
		unclaimed   bool
		runErr      error
		wantInstall bool
		wantPending bool
		wantOutcome update.Outcome
	}{
		{name: "off", settings: off},
		{name: "request dropped while updates are off", settings: off, request: update.ActionInstall},
		{name: "check, nothing requested", settings: check},
		{name: "requested", settings: check, request: update.ActionInstall, wantInstall: true},
		{name: "automatic", settings: automatic, wantInstall: true},
		{name: "automatic finds only the held release", settings: automatic, runErr: update.ErrHeld, wantInstall: true},
		{name: "automatic before setup", settings: automatic, unclaimed: true},
		{name: "request dropped before setup", settings: check, request: update.ActionInstall, unclaimed: true},
		{
			name: "a run holds the lock", settings: check, request: update.ActionInstall, holdRun: true,
			wantPending: true, wantOutcome: update.OutcomeRunActive,
		},
		{name: "rollback while updates are off", settings: off, request: update.ActionRollback, wantInstall: true},
		{
			name: "rollback before setup", settings: off, request: update.ActionRollback, unclaimed: true,
			wantInstall: true,
		},
		{
			name: "rollback waits for a run", settings: off, request: update.ActionRollback, holdRun: true,
			wantPending: true, wantOutcome: update.OutcomeRunActive,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runErr := tc.runErr
			if runErr == nil {
				runErr = update.ErrNotNewer
			}
			installed, pending, status := runScheduledCase(t, scheduledCase{
				settings: tc.settings, request: tc.request, holdRun: tc.holdRun, claimed: !tc.unclaimed, runErr: runErr,
			})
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

type scheduledCase struct {
	settings update.Settings
	request  update.Action // empty for none
	holdRun  bool
	claimed  bool
	runErr   error // what the updater returns
}

// runScheduledCase runs one scheduled update over a data directory holding
// the case's settings and, when asked, a request and a held run lock. It
// reports whether the updater ran, whether a request is left, and the
// recorded outcome.
func runScheduledCase(t *testing.T, tc scheduledCase) (bool, bool, update.Status) {
	t.Helper()
	installed := false
	dir := t.TempDir()
	if err := update.SaveSettings(dir, tc.settings); err != nil {
		t.Fatal(err)
	}
	if tc.request != "" {
		if err := update.SaveRequest(dir, update.Request{Action: tc.request, By: "admin"}); err != nil {
			t.Fatal(err)
		}
	}
	if tc.holdRun {
		defer holdRunLockInAnotherProcess(t, dir)()
	}
	err := scheduledUpdate(t.Context(), slog.New(slog.DiscardHandler), dir, "0.45.1",
		func() (bool, error) { return tc.claimed, nil },
		func(string) error {
			// Updater.Run takes the request once it holds the run lock.
			installed = true
			_, _, takeErr := update.TakeRequest(dir)
			return errors.Join(takeErr, tc.runErr)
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
	if err := update.SaveRequest(dir, update.Request{Action: update.ActionInstall, By: "admin"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runUpdater(t.Context(), slog.New(slog.DiscardHandler), dir, "0.45.1", "not a source"); err == nil {
		t.Fatal("runUpdater with an unusable source succeeded")
	}
	if _, pending, err := update.PendingRequest(dir); err != nil || pending {
		t.Fatalf("request pending = %v (err %v), want it taken", pending, err)
	}
}

// latestSource publishes one release and serves no assets: a test that
// reaches Open has tried to install.
type latestSource string

func (s latestSource) Latest(context.Context) (string, error) { return string(s), nil }

func (latestSource) Open(context.Context, string, string) (io.ReadCloser, error) {
	return nil, errors.New("latestSource serves no assets")
}

// An operator's `stem update` on the newest release says so even while a
// test or reflector run holds the lock (D-STEM-110): the updater compares
// versions before it waits for the run.
func TestManualUpdateWhileRunActive(t *testing.T) {
	for _, tc := range []struct {
		name    string
		latest  string
		wantOut string
		wantErr string
	}{
		{name: "already latest", latest: "v1.2.0", wantOut: "Already up to date"},
		{name: "newer release", latest: "v1.3.0", wantErr: "a test or reflector run is active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Cleanup(holdRunLockInAnotherProcess(t, dir))
			updater := &update.Updater{
				Product: updatepolicy.Product(),
				Source:  latestSource(tc.latest),
				DataDir: dir,
				Running: "1.2.0",
				Log:     slog.New(slog.DiscardHandler),
			}

			var out strings.Builder
			err := manualUpdate(&out, func() (string, error) { return updater.Run(t.Context()) })

			switch {
			case tc.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("manualUpdate = %v, want %q", err, tc.wantErr)
				}
			case err != nil:
				t.Fatalf("manualUpdate = %v, want nil", err)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Fatalf("output %q, want it to contain %q", out.String(), tc.wantOut)
			}
		})
	}
}

// A settings file from before update modes, or a hand-edited one, is refused
// by roots. The scheduled verb fails closed with the way to fix it, and
// neither installs nor keeps the request.
func TestScheduledUpdateRefusedSettings(t *testing.T) {
	for _, before := range []string{`{"check":true,"automatic":true}`, `{}`} {
		t.Run(before, func(t *testing.T) {
			dir := t.TempDir()
			writeUpdateSettings(t, dir, before)
			if err := update.SaveRequest(dir, update.Request{Action: update.ActionInstall, By: "admin"}); err != nil {
				t.Fatal(err)
			}
			installed := false
			err := scheduledUpdate(t.Context(), slog.New(slog.DiscardHandler), dir, "0.45.1",
				func() (bool, error) { return true, nil },
				func(string) error { installed = true; return nil })

			if err == nil || !strings.Contains(err.Error(), "stem update --mode") {
				t.Fatalf("scheduledUpdate = %v, want the way to choose a mode", err)
			}
			if installed {
				t.Fatal("the update ran with refused settings")
			}
			if _, pending, _ := update.PendingRequest(dir); pending {
				t.Fatal("the request was kept: the trigger would fire again")
			}
		})
	}
}

func TestUnusableSettingsExplainsTheFix(t *testing.T) {
	dir := t.TempDir()
	writeUpdateSettings(t, dir, `{"check":false,"automatic":false}`)
	_, err := update.LoadSettings(dir)
	if err == nil {
		t.Fatal("roots read a file from before update modes")
	}
	if got := unusableSettings(err).Error(); !strings.Contains(got, "must be chosen again") ||
		!strings.Contains(got, "stem update --mode off|check|automatic") {
		t.Fatalf("unusableSettings = %q", got)
	}
}
