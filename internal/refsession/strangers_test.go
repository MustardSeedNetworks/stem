// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// twoHosts listens for two hosts on one computer: whoever connects to the second
// address appears to come from another host.
type twoHosts struct {
	net.Listener

	other net.Listener
	conns chan net.Conn
	done  chan struct{}
}

type fromElsewhere struct{ net.Conn }

func (fromElsewhere) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort("198.51.100.7:4000"))
}

func listenForTwoHosts(t *testing.T) *twoHosts {
	t.Helper()
	listen := func() net.Listener {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return ln
	}
	l := &twoHosts{Listener: listen(), other: listen(), conns: make(chan net.Conn), done: make(chan struct{})}
	accept := func(ln net.Listener, as func(net.Conn) net.Conn) {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case l.conns <- as(conn):
			case <-l.done:
				_ = conn.Close()
				return
			}
		}
	}
	go accept(l.Listener, func(c net.Conn) net.Conn { return c })
	go accept(l.other, func(c net.Conn) net.Conn { return fromElsewhere{c} })
	return l
}

func (l *twoHosts) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *twoHosts) Close() error {
	close(l.done)
	return errors.Join(l.Listener.Close(), l.other.Close())
}

// hammer runs try from many goroutines until the returned function is called.
func hammer(t *testing.T, try func(ctx context.Context)) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var hammering sync.WaitGroup
	for range 32 {
		hammering.Go(func() {
			for ctx.Err() == nil {
				try(ctx)
			}
		})
	}
	stop := sync.OnceFunc(func() {
		cancel()
		hammering.Wait()
	})
	t.Cleanup(stop)
	return stop
}

func TestAStrangerCannotKeepTheTestMasterOut(t *testing.T) {
	guess := func(r *reflector, address string) func(context.Context) {
		wrong := r.wrongCode()
		wrong.Address = address
		return func(ctx context.Context) {
			if c, err := refsession.Open(ctx, wrong, tcpRequest()); err == nil {
				t.Error("a wrong secret opened a session")
				_ = c.Close()
			}
		}
	}
	idle := func(address string) func(context.Context) {
		return func(ctx context.Context) {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, conn) // until the reflector closes it
			_ = conn.Close()
		}
	}
	for name, attack := range map[string]struct {
		try        func(r *reflector, l *twoHosts) func(context.Context)
		sameAsHost bool
	}{
		"guessing from another host": {
			try: func(r *reflector, l *twoHosts) func(context.Context) { return guess(r, l.other.Addr().String()) },
		},
		"idling from another host": {
			try: func(_ *reflector, l *twoHosts) func(context.Context) { return idle(l.other.Addr().String()) },
		},
		"guessing from the test master's own address": {
			try:        func(r *reflector, l *twoHosts) func(context.Context) { return guess(r, l.Addr().String()) },
			sameAsHost: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := listenForTwoHosts(t)
			r := serveOn(t, l, generous(), nil)
			if attack.sameAsHost { // It has been here before.
				_ = open(t, r.code, tcpRequest()).Close()
				r.endedFor(t, refsession.ReasonFinished)
			}
			stop := hammer(t, attack.try(r, l))
			time.Sleep(500 * time.Millisecond)
			for range 5 {
				_ = open(t, r.code, tcpRequest()).Close()
				r.endedFor(t, refsession.ReasonFinished)
			}
			stop()
		})
	}
}

// An address has three places for connections that say nothing. A new one takes the
// oldest's place, and each is closed soon anyway.
func TestIdleConnectionsOfOneAddress(t *testing.T) {
	const speakWithin, slack = 2 * time.Second, time.Second
	r := startReflector(t, generous())
	started := time.Now()
	conns := make([]net.Conn, 16)
	for i := range conns {
		conns[i] = dial(t, r.code.Address)
	}
	open(t, r.code, tcpRequest()) // from the same address, while they wait
	if waited := time.Since(started); waited > speakWithin {
		t.Errorf("the test master waited %v for idle connections", waited)
	}
	for _, conn := range conns {
		closedWithoutAWord(t, conn)
	}
	if took := time.Since(started); took > speakWithin+slack {
		t.Errorf("sixteen idle connections kept the port busy for %v", took)
	}
}

// Each failure too many from one address keeps its place for a while, so guessing
// is slow, and the log has one line for it.
func TestGuessingIsSlow(t *testing.T) {
	l := listenForTwoHosts(t)
	r := serveOn(t, l, generous(), nil)
	wrong := r.wrongCode()
	wrong.Address = l.other.Addr().String()
	var mu sync.Mutex
	answered := 0
	stop := hammer(t, func(ctx context.Context) {
		conn, err := refsession.TryForTest(ctx, wrong, tcpRequest())
		if conn != nil {
			_ = conn.Close()
		}
		if _, refused := errors.AsType[*refsession.RefusedError](err); refused {
			mu.Lock()
			answered++
			mu.Unlock()
		}
	})
	time.Sleep(3 * time.Second)
	stop()
	// Five for nothing, then three places for two seconds each.
	if most := 5 + 3*3; answered > most || answered < 5 {
		t.Errorf("%d guesses were answered in 3 s, want 5 to %d", answered, most)
	}
	if len(r.journal.events) != 1 {
		t.Errorf("journal = %v, want one line", r.journal.events)
	}
}
