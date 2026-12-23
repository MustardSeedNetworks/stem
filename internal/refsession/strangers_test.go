// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"errors"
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

func listenForTwoHosts(t *testing.T, loopback string) *twoHosts {
	t.Helper()
	listen := func() net.Listener {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", loopback)
		if err != nil {
			t.Skipf("no loopback at %s: %v", loopback, err)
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

// refill opens connections without a pause, says the same on each, and keeps the
// newest ones open.
const keepOpen = 128

func refill(says []byte) func(address string) func(context.Context) {
	return func(address string) func(context.Context) {
		var mu sync.Mutex
		var open []net.Conn
		return func(ctx context.Context) {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
			if err != nil {
				return
			}
			_ = conn.(*net.TCPConn).SetLinger(0) // or the computer runs out of ports
			_, _ = conn.Write(says)
			mu.Lock()
			defer mu.Unlock()
			open = append(open, conn)
			if len(open) > keepOpen {
				_ = open[0].Close()
				open = open[1:]
			}
		}
	}
}

// Whatever a stranger does, from wherever, on the very first session of a pairing,
// the test master gets in.
func TestAStrangerCannotKeepTheTestMasterOut(t *testing.T) {
	const tlsHandshake = 0x16
	attacks := map[string]func(r *reflector) func(address string) func(context.Context){
		"saying nothing":         func(*reflector) func(string) func(context.Context) { return refill(nil) },
		"beginning, then stalls": func(*reflector) func(string) func(context.Context) { return refill([]byte{tlsHandshake}) },
		"guessing": func(r *reflector) func(string) func(context.Context) {
			return func(address string) func(context.Context) {
				wrong := r.wrongCode()
				wrong.Address = address
				return func(ctx context.Context) {
					if c, err := refsession.TryForTest(ctx, wrong, tcpRequest()); err == nil {
						t.Error("a wrong secret opened a session")
						_ = c.Close()
					}
				}
			}
		},
	}
	for name, attack := range attacks {
		for _, loopback := range []string{"127.0.0.1:0", "[::1]:0"} {
			for _, same := range []bool{true, false} {
				where := map[bool]string{true: "its own address", false: "another address"}[same]
				t.Run(name+" at "+where+", "+loopback, func(t *testing.T) {
					l := listenForTwoHosts(t, loopback)
					r := serveOn(t, l, generous(), nil)
					address := l.other.Addr().String()
					if same {
						address = l.Addr().String()
					}
					stop := hammer(t, attack(r)(address))
					time.Sleep(300 * time.Millisecond)
					for range 5 {
						started := time.Now()
						_ = open(t, r.code, tcpRequest()).Close()
						r.endedFor(t, refsession.ReasonFinished)
						t.Logf("in after %v", time.Since(started).Round(time.Millisecond))
					}
					stop()
				})
			}
		}
	}
}

// Connections that say nothing are closed soon, and hold nobody up before that.
func TestIdleConnectionsOfOneAddress(t *testing.T) {
	const speakWithin, slack = 2 * time.Second, time.Second
	r := startReflector(t, generous())
	started := time.Now()
	conns := make([]net.Conn, 16)
	for i := range conns {
		conns[i] = dial(t, r.code.Address)
	}
	open(t, r.code, tcpRequest())
	if waited := time.Since(started); waited > speakWithin {
		t.Errorf("the test master waited %v for idle connections", waited)
	}
	for _, conn := range conns {
		closedWithoutAWord(t, conn)
	}
	if took := time.Since(started); took > speakWithin+slack {
		t.Errorf("sixteen idle connections kept their places for %v", took)
	}
}
