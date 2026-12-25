// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// issueSetupCode writes a setup code under dataDir the way the daemon does
// when it starts unclaimed.
func issueSetupCode(t *testing.T, dataDir string) string {
	t.Helper()
	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := setupcode.New(paths.Setup, setupcode.DefaultTTL, setupcode.Options{Trust: trust})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := codes.Issue()
	if err != nil {
		t.Fatal(err)
	}
	return issued.Path
}

var setupLinkPattern = regexp.MustCompile(`^https://localhost:8444/setup#code=[A-Z0-9]+\n$`)

// The installer verbs read the installed service's state and turn roots'
// result into the exit statuses the packages key on.
func TestSetupInstallerCmd(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		verb    string
		args    []string
		code    bool
		claimed bool
		want    int
		output  *regexp.Regexp
	}{
		{"link prints the link", setupLinkVerb, nil, true, false, setupcode.ExitOK, setupLinkPattern},
		{"link on a claimed daemon", setupLinkVerb, nil, true, true, setupcode.ExitAlreadySetUp, nil},
		{"link with no code", setupLinkVerb, nil, false, false, setupcode.ExitNoFreshCode, nil},
		{"link help", setupLinkVerb, []string{"-h"}, false, false, setupcode.ExitOK, nil},
		{"link stray argument", setupLinkVerb, []string{"now"}, true, false, setupcode.ExitUsage, nil},
		{"link unknown flag", setupLinkVerb, []string{"--bogus"}, true, false, setupcode.ExitUsage, nil},
		{"reset stray argument", setupResetVerb, []string{"now"}, true, false, setupcode.ExitUsage, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dataDir := t.TempDir()
			if tt.code {
				issueSetupCode(t, dataDir)
			}
			if tt.claimed {
				seedAdmin(t, dataDir, "admin", setupTestPassword)
			}
			var stdout, stderr bytes.Buffer
			err := setupInstallerCmd(tt.verb, dataDir, tt.args, &stdout, &stderr)
			if got := exitCodeOf(err); got != tt.want {
				t.Fatalf("exit %d (%v); want %d", got, err, tt.want)
			}
			if tt.output != nil && !tt.output.MatchString(stdout.String()) {
				t.Fatalf("printed %q", stdout.String())
			}
			if err != nil && stderr.Len() == 0 {
				t.Fatal("a failure printed nothing to stderr")
			}
		})
	}
}

// reset removes the setup-code directory, and a second reset finds nothing to
// do.
func TestSetupResetRemovesTheCodeDirectory(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	issueSetupCode(t, dataDir)
	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		var stdout, stderr bytes.Buffer
		if err = setupInstallerCmd(setupResetVerb, dataDir, nil, &stdout, &stderr); err != nil {
			t.Fatalf("reset: %v (%s)", err, stderr.String())
		}
		if _, err = os.Lstat(paths.Setup); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s is still there: %v", paths.Setup, err)
		}
	}
}

// `stem setup link` and `stem setup reset` reach the installer verbs, not
// the account-creating flag parser.
func TestSetupCmdDispatchesTheInstallerVerbs(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{setupLinkVerb, setupResetVerb} {
		var stdout, stderr bytes.Buffer
		err := setupCmd([]string{verb, "-h"}, bytes.NewReader(nil), &stdout, &stderr)
		if err != nil {
			t.Fatalf("setup %s -h: %v", verb, err)
		}
		if !bytes.Contains(stdout.Bytes(), []byte("-wait")) && verb == setupLinkVerb {
			t.Fatalf("setup link -h printed %q", stdout.String())
		}
	}
}
