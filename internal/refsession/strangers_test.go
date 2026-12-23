// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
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
const keepOpen = 512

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

// faraway passes connections on to address over a path with a round trip of rtt. A
// connection reaches the other end together with what it says first.
func faraway(t *testing.T, address string, rtt time.Duration) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	carry := func(to, from net.Conn) {
		type piece struct {
			data []byte
			due  time.Time
		}
		pieces := make(chan piece, 64)
		go func() {
			defer close(pieces)
			for {
				buffer := make([]byte, 4096)
				n, readErr := from.Read(buffer)
				pieces <- piece{buffer[:n], time.Now().Add(rtt / 2)}
				if readErr != nil {
					return
				}
			}
		}()
		for p := range pieces {
			time.Sleep(time.Until(p.due))
			_, _ = to.Write(p.data)
		}
		_ = to.Close()
	}
	go func() {
		for {
			near, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				first := make([]byte, 4096)
				n, readErr := near.Read(first)
				time.Sleep(rtt / 2)
				far, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
				if readErr != nil || dialErr != nil {
					_ = near.Close()
					return
				}
				_, _ = far.Write(first[:n])
				go carry(near, far)
				carry(far, near)
			}()
		}
	}()
	return ln.Addr().String()
}

// The test master is 20 ms away and the stranger is not, at the same address.
func TestAStrangerCannotKeepAFarTestMasterOut(t *testing.T) {
	for name, says := range map[string][]byte{"saying nothing": nil, "beginning, then stalls": {0x16}} {
		t.Run(name, func(t *testing.T) {
			r := startReflector(t, generous())
			code := r.code
			code.Address = faraway(t, code.Address, 20*time.Millisecond)
			stop := hammer(t, refill(says)(r.code.Address))
			time.Sleep(300 * time.Millisecond)
			for range 5 {
				started := time.Now()
				_ = open(t, code, tcpRequest()).Close()
				r.endedFor(t, refsession.ReasonFinished)
				t.Logf("in after %v", time.Since(started).Round(time.Millisecond))
			}
			stop()
		})
	}
}

// fromMany makes every connection but the test master's come from another address.
type fromMany struct {
	*twoHosts

	next atomic.Uint32
}

type fromAddress struct {
	net.Conn

	address netip.AddrPort
}

func (c fromAddress) RemoteAddr() net.Addr { return net.TCPAddrFromAddrPort(c.address) }

func (l *fromMany) Accept() (net.Conn, error) {
	conn, err := l.twoHosts.Accept()
	if elsewhere, ok := conn.(fromElsewhere); ok {
		const hosts = 300
		n := l.next.Add(1) % hosts
		host := netip.AddrFrom4([4]byte{198, 51, byte(n >> 8), byte(n)})
		return fromAddress{elsewhere.Conn, netip.AddrPortFrom(host, 4000)}, nil
	}
	return conn, err
}

func TestManyAddressesCannotKeepTheTestMasterOut(t *testing.T) {
	for name, says := range map[string][]byte{"saying nothing": nil, "beginning, then stalls": {0x16}} {
		t.Run(name, func(t *testing.T) {
			l := listenForTwoHosts(t, "127.0.0.1:0")
			r := serveOn(t, &fromMany{twoHosts: l}, generous(), nil)
			code := r.code
			code.Address = faraway(t, code.Address, 20*time.Millisecond)
			stop := hammer(t, refill(says)(l.other.Addr().String()))
			time.Sleep(300 * time.Millisecond)
			for range 5 {
				started := time.Now()
				_ = open(t, code, tcpRequest()).Close()
				r.endedFor(t, refsession.ReasonFinished)
				t.Logf("in after %v", time.Since(started).Round(time.Millisecond))
			}
			stop()
		})
	}
}

// shaking finishes handshakes with the reflector at address, perSecond of them, and
// says nothing after that. It returns a function that tells how many it finished.
func shaking(t *testing.T, r *reflector, address string, perSecond int) func() int64 {
	t.Helper()
	code := r.code
	code.Address = address
	var finished atomic.Int64
	due := time.NewTicker(time.Second / time.Duration(perSecond))
	t.Cleanup(due.Stop)
	var mu sync.Mutex
	var open []net.Conn
	hammer(t, func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-due.C:
		}
		conn, err := refsession.ShakeHandsForTest(ctx, code)
		if err != nil {
			return
		}
		finished.Add(1)
		mu.Lock()
		defer mu.Unlock()
		if open = append(open, conn); len(open) > 4*keepOpen {
			_ = open[0].Close()
			open = open[1:]
		}
	})
	return finished.Load
}

// fill waits until strangers have taken all the places of one address, or all there
// are, and returns how long that took.
func fill(t *testing.T, r *reflector, everywhere bool) time.Duration {
	t.Helper()
	const patience, look = 20 * time.Second, 10 * time.Millisecond
	started := time.Now()
	for {
		most, all := r.WaitingForTest()
		if all >= refsession.PlacesForTest || (!everywhere && most >= refsession.PlacesPerAddressForTest) {
			return time.Since(started)
		}
		if time.Since(started) > patience {
			t.Skipf("this computer is too slow to fill the places: %d at one address, %d in all", most, all)
		}
		time.Sleep(look)
	}
}

// Strangers who finish the handshake get as far as the test master does before its
// secret. They hold a place for a second, not for the five that they may take.
func TestFinishedHandshakesCannotKeepTheTestMasterOut(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rtt       time.Duration
		elsewhere bool // from 300 other addresses, not the test master's own
		perSecond int
	}{
		{"its own address, 5 ms away", 5 * time.Millisecond, false, 160},
		{"its own address, 20 ms away", 20 * time.Millisecond, false, 160},
		{"its own address, 300 ms away", 300 * time.Millisecond, false, 160},
		{"300 addresses, 20 ms away", 20 * time.Millisecond, true, 1000},
		{"300 addresses, 300 ms away", 300 * time.Millisecond, true, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := listenForTwoHosts(t, "127.0.0.1:0")
			r := serveOn(t, &fromMany{twoHosts: l}, generous(), nil)
			address := r.code.Address
			if tc.elsewhere {
				address = l.other.Addr().String()
			}
			finished := shaking(t, r, address, tc.perSecond)
			took := fill(t, r, tc.elsewhere)
			t.Logf("%.0f handshakes a second", float64(finished())/took.Seconds())
			code := r.code
			code.Address = faraway(t, r.code.Address, tc.rtt)
			for range 4 {
				started := time.Now()
				_ = open(t, code, tcpRequest()).Close()
				r.endedFor(t, refsession.ReasonFinished)
				t.Logf("in after %v", time.Since(started).Round(time.Millisecond))
			}
		})
	}
}

// A hello that never ends is cut off, not kept until the time is up.
func TestAnEndlessHelloIsCutOff(t *testing.T) {
	r := startReflector(t, generous())
	conn := dial(t, r.code.Address)
	const record = 8 << 10
	hello := make([]byte, 5+record)
	copy(hello, []byte{0x16, 3, 1, record >> 8, 0, 1, 0, 0xea, 0x60}) // a client hello of 60,000 bytes
	started := time.Now()
	for range 4 {
		if _, err := conn.Write(hello); err != nil {
			break
		}
		copy(hello[5:9], []byte{0, 0, 0, 0})
	}
	closedWithoutAWord(t, conn)
	if took := time.Since(started); took > time.Second {
		t.Errorf("the connection was kept for %v", took)
	}
}

// relay passes connections on to address. It closes those that refuse says no to, by
// the first byte they send, and gives change, if set, the first answer on each test
// stream.
func relay(t *testing.T, address string, refuse func(first byte) bool, change func(answer []byte)) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	pass := func(near net.Conn) {
		defer func() { _ = near.Close() }()
		buffer := make([]byte, 4096)
		n, readErr := near.Read(buffer)
		if readErr != nil || refuse(buffer[0]) {
			return
		}
		far, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
		if dialErr != nil {
			return
		}
		defer func() { _ = far.Close() }()
		stream := buffer[0] == 'S'
		_, _ = far.Write(buffer[:n])
		go func() {
			answer := make([]byte, 4096)
			got, answerErr := far.Read(answer)
			if answerErr != nil {
				_ = near.Close()
				return
			}
			if stream && change != nil {
				change(answer[:got])
			}
			_, _ = near.Write(answer[:got])
			_, _ = io.Copy(near, far)
			_ = near.Close()
		}()
		_, _ = io.Copy(far, near)
	}
	go func() {
		for {
			near, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go pass(near)
		}
	}()
	return ln.Addr().String()
}

// dropping closes the first drops test streams once they have sent their token, as a
// reflector with no place left does.
func dropping(t *testing.T, address string, drops int32) string {
	t.Helper()
	var left atomic.Int32
	left.Store(drops)
	return relay(t, address, func(first byte) bool { return first == 'S' && left.Add(-1) >= 0 }, nil)
}

// middle changes the first answer on each test stream.
func middle(t *testing.T, address string, change func(answer []byte)) string {
	t.Helper()
	return relay(t, address, func(byte) bool { return false }, change)
}

func TestAStreamThatWasDroppedIsOpenedAgain(t *testing.T) {
	for drops, opens := range map[int32]bool{0: true, 1: true, 2: false} {
		r := startReflector(t, generous())
		code := r.code
		code.Address = dropping(t, code.Address, drops)
		client := open(t, code, tcpRequest())
		stream, err := client.OpenStream(t.Context(), nil)
		if (err == nil) != opens {
			t.Errorf("after %d drops: %v", drops, err)
		}
		if err == nil {
			_, _ = stream.Write([]byte("x"))
			var back [1]byte
			if _, err = io.ReadFull(stream, back[:]); err != nil || back[0] != 'x' {
				t.Errorf("after %d drops the stream gave %q, %v", drops, back, err)
			}
			_ = stream.Close()
		}
	}
}
