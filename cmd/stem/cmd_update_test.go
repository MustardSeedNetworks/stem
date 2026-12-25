// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	"github.com/MustardSeedNetworks/roots/pkg/update"
)

// Flag combinations the verb refuses before it looks at privilege, the
// settings or the network. roots update.CLI owns the verb's behavior and its
// tests; stem keeps its flags and its words.
func TestUpdateCmdRefusesConflictingFlags(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{args: []string{"--scheduled", "--source", "/srv/stem-releases"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"--scheduled", "--mode", "automatic"}, wantErr: "--scheduled takes no other flag"},
		{args: []string{"--mode", "on"}, wantErr: "--mode: update mode must be"},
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

func TestDescribeUpdateSettings(t *testing.T) {
	for _, tc := range []struct {
		settings update.Settings
		want     string
	}{
		{update.Settings{Mode: update.ModeOff}, "Updates are off"},
		{update.Settings{Mode: update.ModeCheck}, "installs wait for an administrator"},
		{update.Settings{Mode: update.ModeAutomatic, Source: "/srv/stem-releases"}, "automatically, from /srv/stem-releases"},
	} {
		if got := describeUpdateSettings(tc.settings); !strings.Contains(got, tc.want) {
			t.Errorf("describeUpdateSettings(%+v) = %q, want %q", tc.settings, got, tc.want)
		}
	}
}

// The package scripts refuse a removal on statuses 3 and 4 alone, so nothing else
// `update` ends with may be either. `setup` has a 3 and a 4 of its own, which must
// not come out here.
func TestUpdateStatusTellsAnUnfinishedUpdate(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{fmt.Errorf("%w: finish it", update.ErrUnfinished), 3},
		{fmt.Errorf("%w: damaged", update.ErrCannotTell), 4},
		{errors.New("no space left"), exitError},
		{setupcode.ErrAlreadySetUp, exitError},
		{setupcode.ErrNoFreshCode, exitError},
		{nil, exitOK},
	} {
		if got := exitCodeOf(updateStatus(tc.err)); got != tc.want {
			t.Errorf("%v ends with status %d, want %d", tc.err, got, tc.want)
		}
	}
	for _, code := range []int{exitError, statusError, runInconclusive} {
		if code == update.ExitUnfinished || code == update.ExitCannotTell {
			t.Errorf("status %d is taken by --unfinished", code)
		}
	}
}
