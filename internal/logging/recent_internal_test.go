// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestTailKeepsWholeRecentLines(t *testing.T) {
	kept := &tail{limit: 20}
	for range 50 {
		if _, err := kept.Write([]byte("0123456\n")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := kept.Write([]byte("last\n")); err != nil {
		t.Fatal(err)
	}

	got := string(kept.snapshot())
	if len(got) > 20 || !strings.HasSuffix(got, "0123456\nlast\n") || !strings.HasPrefix(got, "0123456\n") {
		t.Errorf("snapshot = %q, want whole lines, the newest, in 20 bytes", got)
	}
}

func TestRecentIsRedactedAndKeepsComponentLoggers(t *testing.T) {
	restoreDefaultLogger(t)
	cfg := &Config{Level: LevelInfo, Format: FormatJSON, Component: "stem"}
	if err := configureDefaultLogger(cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	Get().With("module", "reflect").Info("started", "password", "hunter2")

	got := Recent()
	if !bytes.Contains(got, []byte(`"module":"reflect"`)) || !bytes.Contains(got, []byte("started")) {
		t.Errorf("Recent() = %s, want the record", got)
	}
	if bytes.Contains(got, []byte("hunter2")) {
		t.Errorf("Recent() carries a password: %s", got)
	}
}
