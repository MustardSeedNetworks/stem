// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// link is one direction of a path: every connection shares its rate.
type link struct {
	bitsPerSecond float64
	delay         time.Duration

	mu    sync.Mutex
	clear time.Time // when the next byte may go out
}

// arrives is when n bytes that are given to the link now have crossed it.
func (l *link) arrives(n int) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); l.clear.Before(now) {
		l.clear = now
	}
	l.clear = l.clear.Add(time.Duration(float64(n) * bitsPerByte / l.bitsPerSecond * float64(time.Second)))
	return l.clear.Add(l.delay)
}

func (l *link) carry(to, from net.Conn, first []byte) {
	type piece struct {
		data []byte
		due  time.Time
	}
	const size, inFlight = 16 << 10, 256
	pieces := make(chan piece, inFlight)
	go func() {
		defer close(pieces)
		if len(first) > 0 {
			pieces <- piece{first, l.arrives(len(first))}
		}
		for {
			buffer := make([]byte, size)
			n, err := from.Read(buffer)
			if n > 0 {
				p := piece{buffer[:n], l.arrives(n)}
				time.Sleep(time.Until(p.due.Add(-l.delay))) // The link is full until then.
				pieces <- p
			}
			if err != nil {
				return
			}
		}
	}()
	for p := range pieces {
		time.Sleep(time.Until(p.due))
		_, _ = to.Write(p.data)
	}
	_ = to.(*net.TCPConn).CloseWrite()
}

// path takes connections to address over a link of so many Mbps each way, with a round
// trip of rtt.
func path(t *testing.T, mbps float64, rtt time.Duration) func(address string) string {
	t.Helper()
	return func(address string) string {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		up := &link{bitsPerSecond: mbps * bitsPerMegabit, delay: rtt / 2}
		down := &link{bitsPerSecond: mbps * bitsPerMegabit, delay: rtt / 2}
		go func() {
			for {
				near, acceptErr := ln.Accept()
				if acceptErr != nil {
					return
				}
				go func() {
					first := make([]byte, 4096)
					n, readErr := near.Read(first)
					far, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
					if readErr != nil || dialErr != nil {
						_ = near.Close()
						return
					}
					go down.carry(near, far, nil)
					up.carry(far, near, first[:n])
				}()
			}
		}()
		return ln.Addr().String()
	}
}

// Many connections on a long path must not seem to carry more than it does because they
// were opened one after another.
func TestManyConnectionsDoNotExceedThePath(t *testing.T) {
	const streams, rate = 16, 100
	result, err := Run(t.Context(), sessionThrough(t, streams, 10*rate, path(t, rate, 100*time.Millisecond)),
		Config{BottleneckMbps: rate, Streams: streams, Seconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]Direction{"up": result.Upstream, "down": result.Downstream} {
		if d.GoodputMbps > rate*1.02 || d.GoodputMbps <= 0 {
			t.Errorf("%s: %.1f Mbps over a path of %d", name, d.GoodputMbps, rate)
		}
	}
}

// All 64 connections open well within the time they have, 100 ms away.
func TestConnectionsAreOpenedSideBySide(t *testing.T) {
	const streams, rtt = 64, 100 * time.Millisecond
	client := sessionThrough(t, streams, 1000, path(t, 1000, rtt))
	started := time.Now()
	stopped := errors.New("opened")
	_, err := together(t.Context(), client, Config{Streams: streams, Seconds: 1}, modeUp,
		func(*testStream, Config, time.Time) (transfer, error) { return transfer{}, stopped })
	if !errors.Is(err, stopped) {
		t.Fatal(err)
	}
	// Three round trips each, sixteen at a time; one after another it takes 192.
	if took := time.Since(started); took > 40*rtt {
		t.Errorf("opening %d connections took %v", streams, took)
	}
}

func TestTheSessionHasTimeForTheWholeRun(t *testing.T) {
	c := Config{Streams: 64, Seconds: 31}
	if got, least := TimeNeeded(c), 2*(openWithin+c.duration()+settleFor)+openWithin; got < least {
		t.Errorf("the session is for %v, and a run can take %v", got, least)
	}
}

// answering is a reflector that does as it is told.
type answering struct {
	address string
	key     refsession.FrameKey
}

func (a answering) Key() refsession.FrameKey { return a.key }

func (a answering) OpenStream(ctx context.Context, prepare func(syscall.RawConn) error) (net.Conn, error) {
	return (&net.Dialer{Control: func(_, _ string, raw syscall.RawConn) error { return prepare(raw) }}).
		DialContext(ctx, "tcp", a.address)
}

func reflectorThat(t *testing.T, serve func(stream net.Conn, h header, key refsession.FrameKey)) answering {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	a := answering{address: ln.Addr().String(), key: refsession.FrameKey{7}}
	go func() {
		for {
			stream, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				defer func() { _ = stream.Close() }()
				if h, headerErr := readHeader(stream); headerErr == nil {
					serve(stream, h, a.key)
				}
			}()
		}
	}()
	return a
}

func TestATransferThatBrokeIsNoResult(t *testing.T) {
	broken := reflectorThat(t, func(stream net.Conn, h header, key refsession.FrameKey) {
		n, _ := io.Copy(io.Discard, stream)
		_ = writeReport(stream, key, h, received{Bytes: uint64(n), Broken: true})
	})
	_, err := together(t.Context(), broken, Config{Streams: 1}, modeUp, upload)
	if !errors.Is(err, errBroken) {
		t.Errorf("err = %v, want errBroken", err)
	}
}

// The report that ends a download is neither data nor time.
func TestTheReportIsNotPartOfTheTransfer(t *testing.T) {
	const part, apart, late = 1000, 50 * time.Millisecond, 400 * time.Millisecond
	slow := reflectorThat(t, func(stream net.Conn, h header, key refsession.FrameKey) {
		_, _ = stream.Write(make([]byte, part))
		time.Sleep(apart)
		_, _ = stream.Write(make([]byte, part))
		time.Sleep(late)
		_ = writeReport(stream, key, h, sent{Written: 2 * part})
	})
	moved, err := together(t.Context(), slow, Config{Streams: 1, Seconds: 1}, modeDown, download)
	if err != nil {
		t.Fatal(err)
	}
	if got := moved[0].received; got.Bytes != 2*part || got.First != part || got.Took >= late {
		t.Errorf("%+v, want %d bytes that took about %v", got, 2*part, apart)
	}
}

// The echo is held to the session's rate like everything else the reflector sends.
func TestTheEchoIsPaced(t *testing.T) {
	const rate, size = 1, 64 << 10 // half a second's worth
	conn, err := open(t.Context(), session(t, 1, rate), modeEcho, Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err = conn.begin(settleFor); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	go func() { _, _ = conn.Write(make([]byte, size)) }()
	if _, err = io.ReadFull(conn, make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took < 300*time.Millisecond {
		t.Errorf("%d bytes came back in %v at %d Mbps", size, took, rate)
	}
}

// The test's connections leave from the interface that was chosen.
func TestTheDialerIsOnTheInterface(t *testing.T) {
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback == 0 {
			continue
		}
		dialer, dialerErr := Dialer(iface.Name, "127.0.0.1:3842")
		if dialerErr != nil {
			t.Fatal(dialerErr)
		}
		if from, ok := dialer.LocalAddr.(*net.TCPAddr); !ok || !from.IP.IsLoopback() {
			t.Errorf("connections leave from %v, want %s's address", dialer.LocalAddr, iface.Name)
		}
		return
	}
	t.Skip("no loopback interface")
}

// An interface can be in several networks: from an address in another one the reflector
// may have no way back.
func TestConnectionsLeaveFromTheAddressInTheReflectorsNetwork(t *testing.T) {
	t.Parallel()
	addresses := func(all ...string) []net.Addr {
		var list []net.Addr
		for _, one := range all {
			ip, network, err := net.ParseCIDR(one)
			if err != nil {
				t.Fatal(err)
			}
			list = append(list, &net.IPNet{IP: ip, Mask: network.Mask})
		}
		return list
	}
	for name, tt := range map[string]struct {
		has   []net.Addr
		from  string // "" leaves it to the system
		found bool
	}{
		"in the second network":     {addresses("10.0.0.1/24", "192.0.2.1/29"), "192.0.2.1", true},
		"in the first network":      {addresses("192.0.2.1/29", "10.0.0.1/24"), "192.0.2.1", true},
		"in both, one within":       {addresses("192.0.0.1/16", "192.0.2.1/29"), "192.0.2.1", true},
		"behind a router":           {addresses("10.0.0.1/24", "10.1.0.1/24"), "", true},
		"two in the same network":   {addresses("192.0.2.1/29", "192.0.2.3/29"), "192.0.2.1", true},
		"with an IPv6 address only": {addresses("fe80::1/64"), "", false},
		"without an address":        {nil, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			from, found := sourceFor(netip.MustParseAddr("192.0.2.2"), tt.has)
			got := ""
			if from.IsValid() {
				got = from.String()
			}
			if got != tt.from || found != tt.found {
				t.Errorf("from %q, %t; want %q, %t", got, found, tt.from, tt.found)
			}
		})
	}
}

// slowToOpen lets each connection in after a while.
type slowToOpen struct{ takes time.Duration }

func (slowToOpen) Key() refsession.FrameKey { return refsession.FrameKey{} }

func (s slowToOpen) OpenStream(ctx context.Context, _ func(syscall.RawConn) error) (net.Conn, error) {
	select {
	case <-time.After(s.takes):
		return &net.TCPConn{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// The session's time counts one limit for opening a direction's connections, however
// many there are.
func TestOpeningAllConnectionsHasOneLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := time.Now()
		_, err := together(
			t.Context(),
			slowToOpen{6 * time.Second},
			Config{Streams: 4 * openAtOnce, Seconds: 1},
			modeUp,
			func(*testStream, Config, time.Time) (transfer, error) { return transfer{}, nil },
		)
		if took := time.Since(started); !errors.Is(err, context.DeadlineExceeded) || took != openWithin {
			t.Errorf("four rounds of 6 s ended after %v with %v, want %v", took, err, openWithin)
		}
	})
}
