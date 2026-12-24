// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"net"
	"sync/atomic"
	"syscall"
	"testing"
)

// busyListener has no file left for the first connections.
type busyListener struct {
	net.Listener

	failures atomic.Int32
}

func (l *busyListener) Accept() (net.Conn, error) {
	if l.failures.Add(-1) >= 0 {
		return nil, &net.OpError{Op: "accept", Net: "tcp", Err: syscall.EMFILE}
	}
	return l.Listener.Accept()
}

func TestATemporaryAcceptErrorKeepsThePortOpen(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	busy := &busyListener{Listener: ln}
	busy.failures.Store(2)
	r := serveOn(t, busy, generous(), nil)
	open(t, r.code, tcpRequest())
	if r.Current() == nil || busy.failures.Load() >= 0 {
		t.Fatalf("session %v, %d failures left", r.Current(), busy.failures.Load())
	}
}
