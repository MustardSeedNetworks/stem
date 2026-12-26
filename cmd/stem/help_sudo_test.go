// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"strings"
	"testing"
)

// The commands' own --help is one text for every system, and Windows has no
// sudo. `stem help` adapts its examples; internal/help tests that.
func TestCommandHelpNamesNoSudo(t *testing.T) {
	for _, cmd := range []string{
		openCommandName, statusCommandName, logsCommandName, supportBundleCommandName,
		backupCommandName, restoreCommandName, setupCommandName, reportCommandName,
		interfaceCommandName, installCACommandName, updateCommandName, serviceCommandName,
	} {
		t.Run(cmd, func(t *testing.T) {
			var stdout string
			stderr := captureStderr(t, func() {
				stdout = captureStdout(t, func() { dispatchSubcommand(cmd, []string{"--help"}) })
			})
			text := stdout + stderr
			if !strings.Contains(text, "stem "+cmd) || strings.Contains(text, "sudo") {
				t.Errorf("help names sudo, or is missing:\n%s", text)
			}
		})
	}
}
