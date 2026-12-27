// SPDX-License-Identifier: BUSL-1.1

//go:build !windows

package main

import "runtime"

// whyNotRunning names the command that shows why the installed service stopped: the
// log keeps that here. A daemon started by hand said it in its own terminal.
func whyNotRunning(certain bool) string {
	if !certain {
		return ""
	}
	return logCommand(runtime.GOOS)
}

func logCommand(goos string) string {
	command := "sudo stem logs -n 20"
	if goos == "darwin" {
		command = "sudo tail -n 20 /usr/local/stem/logs/stem.error.log" // a refused start is in this one only
	}
	return "If it runs as a service, this shows why it stopped: `" + command + "`\n"
}
