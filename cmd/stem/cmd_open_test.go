// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/fleet"
)

// open takes no arguments: anything after it is refused before a browser is
// opened, and --help prints the usage and succeeds.
func TestOpenCommandArguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
		text string
	}{
		{[]string{"--help"}, exitOK, "Usage: stem open"},
		{[]string{"now"}, exitError, `unexpected argument "now"`},
	} {
		var stdout, stderr bytes.Buffer
		if got := exitCodeOf(openCmd(tc.args, &stdout, &stderr)); got != tc.want {
			t.Errorf("open %v exited %d, want %d", tc.args, got, tc.want)
		}
		if !strings.Contains(stderr.String(), tc.text) {
			t.Errorf("open %v printed %q, want %q in it", tc.args, stderr.String(), tc.text)
		}
	}
}

func TestOpenExitStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"opened", nil, exitOK},
		{"not running", fmt.Errorf("probe: %w", fleet.ErrNotRunning), statusNotRunning},
		{"untrusted certificate", fmt.Errorf("probe: %w", fleet.ErrUnverified), statusError},
		{"browser failed", errors.New("xdg-open: exit status 3"), exitError},
	} {
		if got := exitCodeOf(openExit(tc.err)); got != tc.want {
			t.Errorf("%s: exit %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Each platform's hints name its own way to start Stem and trust its
// certificate, and send the operator back to `stem open`.
func TestOpenHintsNameThePlatformsCommands(t *testing.T) {
	for goos, want := range map[string]fleet.Hints{
		"linux":   {Start: "`sudo systemctl start stem`", InstallCA: "`sudo stem install-ca`"},
		"darwin":  {Start: "`sudo launchctl kickstart system/com.stem`", InstallCA: "`sudo stem install-ca`"},
		"windows": {Start: "`stem service start`", InstallCA: "`stem install-ca` in a terminal opened as administrator"},
	} {
		hints := openHints(goos)
		for _, h := range []struct{ got, want string }{
			{hints.Start, want.Start},
			{hints.InstallCA, want.InstallCA},
		} {
			if !strings.Contains(h.got, h.want) || !strings.HasSuffix(h.got, "then run `stem open` again.") {
				t.Errorf("%s: hint %q, want %q and the way back to stem open", goos, h.got, h.want)
			}
		}
	}
}
