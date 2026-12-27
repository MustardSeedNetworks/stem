// SPDX-License-Identifier: BUSL-1.1

//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
)

func TestStatusNamesTheLogOfAStoppedService(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	out, _, err := runStatus(t)
	if exitCodeOf(err) != statusNotRunning || !strings.HasSuffix(out, whyNotRunning(true)) {
		t.Errorf("status = %q, %v; want it to end with %q", out, err, whyNotRunning(true))
	}
	if out, _, _ = runStatus(t, "--api", closedURL(t)); strings.Contains(out, whyNotRunning(true)) {
		t.Errorf("a daemon named with --api: %q sends the reader to this host's log", out)
	}
	if out, _, _ = runStatus(t, "--json"); strings.Contains(out, "sudo") {
		t.Errorf("--json = %q, with the text for people", out)
	}
}

func TestTheLogCommandShowsWhereTheServiceWrites(t *testing.T) {
	plist, err := os.ReadFile("../../deploy/launchd/com.stem.plist")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(plist), "<key>StandardErrorPath</key>")
	_, after, _ = strings.Cut(after, "<string>")
	file, _, _ := strings.Cut(after, "</string>")
	if file == "" || !strings.Contains(logCommand("darwin"), " "+file+"`") {
		t.Errorf("on macOS %q, but launchd writes %q", logCommand("darwin"), file)
	}
	if got := logCommand("linux"); !strings.Contains(got, "`sudo stem logs -n 20`") {
		t.Errorf("on Linux %q", got)
	}
}
