// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"bytes"
	"log/slog"
	"sync"
)

// recentBytes is how much of the end of the log the process keeps for a
// support bundle: a few thousand lines.
const recentBytes = 1 << 20

// tail keeps the last whole lines written to it, up to limit bytes.
type tail struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

// Write never fails: it sits beside the real log outputs.
func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.data = append(t.data, p...)
	// Trimming only past twice the limit keeps the copy rare.
	if len(t.data) > 2*t.limit {
		t.data = append([]byte(nil), t.trimmed()...)
	}
	return len(p), nil
}

// trimmed is the end of the data, starting at a line. Callers hold mu.
func (t *tail) trimmed() []byte {
	if len(t.data) <= t.limit {
		return t.data
	}
	end := t.data[len(t.data)-t.limit:]
	if _, whole, found := bytes.Cut(end, []byte("\n")); found {
		return whole
	}
	return end
}

func (t *tail) snapshot() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return bytes.Clone(t.trimmed())
}

// tailHandler writes through to the logger's handler and carries the tail its
// output is teed into, so [Recent] finds it on the default logger.
type tailHandler struct {
	slog.Handler

	tail *tail
}

func (h tailHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return tailHandler{Handler: h.Handler.WithAttrs(attrs), tail: h.tail}
}

func (h tailHandler) WithGroup(name string) slog.Handler {
	return tailHandler{Handler: h.Handler.WithGroup(name), tail: h.tail}
}

// Recent returns the end of this process's own log, redacted as every output
// is. It is empty until [Init] has run. The daemon reads it for a support
// bundle, because its service account cannot read the system journal.
func Recent() []byte {
	h, ok := slog.Default().Handler().(tailHandler)
	if !ok {
		return nil
	}
	return h.tail.snapshot()
}
