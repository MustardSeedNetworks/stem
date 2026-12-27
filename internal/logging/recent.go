// SPDX-License-Identifier: BUSL-1.1

package logging

import (
	"log/slog"

	"github.com/MustardSeedNetworks/roots/pkg/logsetup"
)

// tailHandler writes through to the logger's handler and carries the tail its
// output is teed into, so [Recent] finds it on the default logger.
type tailHandler struct {
	slog.Handler

	tail *logsetup.Tail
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
	return h.tail.Bytes()
}
