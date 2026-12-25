// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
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

// slowListener gives its port back some time after its Accept has returned.
type slowListener struct {
	net.Listener

	closed atomic.Bool
}

func (l *slowListener) Close() error {
	err := l.Listener.Close()
	time.Sleep(50 * time.Millisecond)
	l.closed.Store(true)
	return err
}

// A new code opens the same port as soon as the server of the old one has returned.
func TestAServerThatEndedHasClosedItsPort(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	paired, _, err := newStore(t).Create(ln.Addr().String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	slow := &slowListener{Listener: ln}
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(10*time.Millisecond, stop)
	server := refsession.NewServer(paired, refsession.ServerConfig{Limits: generous()})
	if err = server.Serve(ctx, slow); err != nil || !slow.closed.Load() {
		t.Errorf("Serve = %v, port closed = %v", err, slow.closed.Load())
	}
}
