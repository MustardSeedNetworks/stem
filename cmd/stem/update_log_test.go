// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"io"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"
)

// What an undone update keeps of the log. The lines are from real starts, good and
// bad; those with a value in braces were made up.
func TestUndoneUpdateLogLines(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	cli, err := updateCLI(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	// Put together here, so that no scanner takes one for a real secret.
	random := strings.Repeat("q7Xv2LmP", 4)
	values := map[string]string{
		"{code}":    strings.Join([]string{"7KQ4M", "X2WRT", "9HNBC", "P5VDE"}, "-"),
		"{session}": "eyJ" + random + ".eyJ" + random + "." + random,
		"{random}":  random,
		"{plain}":   "planted",
	}
	for _, tc := range []struct{ line, want string }{
		{"Starting on https://127.0.0.1:8444", "Starting on https://127.0.0.1:8444"},
		{`time=2026-12-24T09:05:27.807Z level=INFO msg="Auto-selected network interface" component=stem interface=en0 score=10`, `time=2026-12-24T09:05:27.807Z level=INFO msg="Auto-selected network interface" component=stem interface=en0 score=10`},
		{`time=2026-12-24T09:05:27.807Z level=INFO msg="Starting The Stem web server" component=stem address=https://127.0.0.1:8444 version=v0.55.0`, `time=2026-12-24T09:05:27.807Z level=INFO msg="Starting The Stem web server" component=stem address=https://127.0.0.1:8444 version=v0.55.0`},
		{`time=2026-12-24T09:05:27.807Z level=INFO msg="Starting HTTPS server" component=stem addr=127.0.0.1:8444 cert_file=/var/lib/stem/certs/server.crt`, `time=2026-12-24T09:05:27.807Z level=INFO msg="Starting HTTPS server" component=stem addr=127.0.0.1:8444 cert_file=/var/lib/stem/certs/server.crt`},
		{`time=2026-12-24T09:05:27.807Z level=INFO msg="Shutdown signal received, initiating graceful shutdown..." component=stem`, `time=2026-12-24T09:05:27.807Z level=INFO msg="Shutdown signal received, initiating graceful shutdown..." component=stem`},
		{`time=2026-12-24T09:05:27.807Z level=INFO msg="Server shutdown complete" component=stem`, `time=2026-12-24T09:05:27.807Z level=INFO msg="Server shutdown complete" component=stem`},
		{"Server error: start HTTPS listener: bind 127.0.0.1:8444: listen tcp 127.0.0.1:8444: bind: address already in use", "Server error: start HTTPS listener: bind 127.0.0.1:8444: listen tcp 127.0.0.1:8444: bind: address already in use"},
		{`time=2026-12-24T09:05:27.807Z level=INFO msg="Setup pending: enter the setup code from this file in the setup wizard" component=stem event=auth.setup.token_issued path=/var/lib/stem/setup/setup-code`, `time=2026-12-24T09:05:27.807Z level=INFO msg="Setup pending: enter the setup code [REDACTED] this file in the setup wizard" component=stem event=auth.setup.token_issued path=[REDACTED]`},
		{"the code {code} was refused", "the code [REDACTED] was refused"},
		{"open https://localhost:8443/setup#code={code}", "open https://localhost:8443/[REDACTED]"},
		{"session {session} refused", "session [REDACTED] refused"},
		{"Cookie: stem_session={session}", "Cookie: [REDACTED]"},
		{"api token stem_pat_{random} refused", "api token [REDACTED] refused"},
		{"redirect to https://login.example.com/authorize?login_hint={plain}", "redirect to https://login.example.com/[REDACTED]"},
		{"sign-in of admin@example.com refused", "sign-in of [REDACTED] refused"},
		// Nothing marks this one as a secret, so it stays. Only an administrator is
		// shown the lines, who can read the service's log as well.
		{"auth failed for {plain}", "auth failed for planted"},
	} {
		line := tc.line
		for name, value := range values {
			line = strings.ReplaceAll(line, name, value)
		}
		if got := strings.Join(update.LogLines(cli.Redact, []byte(line)), "|"); got != tc.want {
			t.Errorf("%q\nbecame %q\nwant   %q", line, got, tc.want)
		}
	}
}
