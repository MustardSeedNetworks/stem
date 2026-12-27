// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"bytes"
	"io"
	"testing"
)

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
