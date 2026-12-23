// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// Config is one run of the test.
type Config struct {
	// BottleneckMbps is the rate of the slowest link on the path, on the wire:
	// the line rate, or the rate the service is sold at.
	BottleneckMbps float64
	Streams        int
	Seconds        uint32 // each way
	Window         uint32 // bytes at each end; 0 leaves it to the operating system
	Limits         Limits
}

// Limits are the operator's. RFC 6349 has none, and a zero is not judged.
type Limits struct {
	MaxTransferTimeRatio float64
	MinEfficiencyPct     float64
	MaxBufferDelayPct    float64
}

// Streams opens the connections of a paired session.
type Streams interface {
	// Key signs what the reflector reports.
	Key() refsession.FrameKey
	OpenStream(ctx context.Context, prepare func(syscall.RawConn) error) (net.Conn, error)
}

func (c Config) duration() time.Duration { return time.Duration(c.Seconds) * time.Second }

// StreamsNeeded is how many connections a run opens: one for the baseline, then
// the streams of each direction.
func StreamsNeeded(streams int) int { return 1 + 2*streams }

const (
	// openAtOnce is how many connections of a direction are being opened at a time.
	openAtOnce = 16
	// openWithin is how long opening all of them may take. Each needs three round
	// trips, for its token, to connect and to be let in, so 64 of them take twelve.
	openWithin = 20 * time.Second
)

// TimeNeeded is the longest a run can take.
func TimeNeeded(c Config) time.Duration {
	return openWithin + settleFor + 2*(openWithin+c.duration()+2*settleFor)
}

// Dialer makes connections to reflector, an address and a port, on iface alone where the
// operating system can hold them to it. That is Linux, the one system that sends test
// frames. They leave from iface's address in the reflector's network, or from the one that
// the system chooses when it has none there.
func Dialer(iface, reflector string) (*net.Dialer, error) {
	device, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, fmt.Errorf("read the test interface: %w", err)
	}
	addresses, err := device.Addrs()
	if err != nil {
		return nil, fmt.Errorf("read the test interface's address: %w", err)
	}
	to, err := netip.ParseAddrPort(reflector)
	if err != nil {
		return nil, fmt.Errorf("read the reflector's address: %w", err)
	}
	from, found := sourceFor(to.Addr(), addresses)
	if !found {
		return nil, fmt.Errorf("the test interface %s: %w", iface, ErrNoAddress)
	}
	dialer := &net.Dialer{Control: func(_, _ string, raw syscall.RawConn) error {
		return control(raw, func(fd int) error { return bindToDevice(fd, iface) })
	}}
	if from.IsValid() {
		dialer.LocalAddr = net.TCPAddrFromAddrPort(netip.AddrPortFrom(from, 0))
	}
	return dialer, nil
}

// sourceFor is the address of an interface in the smallest of its networks that has to in
// it, the zero one when none has. It reports false without any IPv4 address.
func sourceFor(to netip.Addr, addresses []net.Addr) (netip.Addr, bool) {
	var from netip.Addr
	found, smallest := false, -1
	for _, address := range addresses {
		network, err := netip.ParsePrefix(address.String())
		if err != nil || !network.Addr().Is4() {
			continue
		}
		found = true
		if network.Contains(to.Unmap()) && network.Bits() > smallest {
			from, smallest = network.Addr(), network.Bits()
		}
	}
	return from, found
}

// ErrNoAddress is an interface that no connection can be made from.
var ErrNoAddress = errors.New("it has no IPv4 address")

// WindowError is a window the operating system at one end does not allow.
type WindowError struct {
	Wanted, Allowed uint32
	Reflector       bool
}

func (e *WindowError) Error() string {
	end := "this computer"
	if e.Reflector {
		end = "the reflector"
	}
	return fmt.Sprintf("%s allows a TCP window of at most %d bytes, not %d", end, e.Allowed, e.Wanted)
}

// Run measures the baseline round trip, then each direction by itself.
func Run(ctx context.Context, streams Streams, config Config) (*Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	baseline, err := baselineRTT(ctx, streams)
	if err != nil {
		return nil, fmt.Errorf("measure the baseline round trip: %w", err)
	}
	result := &Result{
		BaselineRTTMs: ms(baseline), BottleneckMbps: config.BottleneckMbps, Streams: config.Streams,
		WindowBytes: config.Window, Limits: config.Limits, Method: method,
	}
	for _, way := range []struct {
		name string
		mode mode
		run  func(*testStream, Config, time.Time) (transfer, error)
		into *Direction
	}{
		{"to the reflector", modeUp, upload, &result.Upstream},
		{"from the reflector", modeDown, download, &result.Downstream},
	} {
		moved, wayErr := together(ctx, streams, config, way.mode, way.run)
		if wayErr != nil {
			return nil, fmt.Errorf("send %s: %w", way.name, wayErr)
		}
		*way.into = direction(moved, baseline, config)
	}
	result.mark()
	return result, nil
}

// transfer is one connection's, from both its ends.
type transfer struct {
	sent     sent
	received received
}

// together runs a direction over all of its connections. It opens every one of them
// first, so that they start at the same moment and none has the path to itself.
func together(
	ctx context.Context, streams Streams, config Config, m mode,
	run func(*testStream, Config, time.Time) (transfer, error),
) ([]transfer, error) {
	ready := make([]*testStream, config.Streams)
	defer func() {
		for _, s := range ready {
			if s != nil {
				_ = s.Close()
			}
		}
	}()
	opening, opened := context.WithTimeout(ctx, openWithin)
	defer opened()
	err := each(opening, config.Streams, openAtOnce, func(ctx context.Context, i int) error {
		var openErr error
		ready[i], openErr = open(ctx, streams, m, config)
		return openErr
	})
	if err != nil {
		return nil, err
	}
	moved, origin := make([]transfer, config.Streams), time.Now()
	return moved, each(ctx, config.Streams, config.Streams, func(ctx context.Context, i int) error {
		stop := context.AfterFunc(ctx, func() { _ = ready[i].Conn.Close() })
		defer stop()
		var runErr error
		moved[i], runErr = run(ready[i], config, origin)
		return runErr
	})
}

// each calls do for 0 to n-1, atOnce of them at a time, until one fails, and returns
// that failure.
func each(ctx context.Context, n, atOnce int, do func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var all sync.WaitGroup
	places := make(chan struct{}, atOnce)
	for i := range n {
		all.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			if ctx.Err() != nil {
				return
			}
			if err := do(ctx, i); err != nil {
				cancel(err) // the first failure is the cause; the rest follow from it
			}
		})
	}
	all.Wait()
	return context.Cause(ctx)
}

// testStream is a connection that the reflector let in and that says next what it is
// for.
type testStream struct {
	net.Conn

	socket *net.TCPConn
	header header
	key    refsession.FrameKey
}

// begin says what the stream is for, and gives it that long.
func (s *testStream) begin(limit time.Duration) error {
	return errors.Join(s.SetDeadline(time.Now().Add(limit)), s.header.write(s))
}

var errNotTCP = errors.New("the test stream is not a TCP connection")

func open(ctx context.Context, streams Streams, m mode, config Config) (*testStream, error) {
	seconds := config.Seconds
	if m != modeDown {
		seconds = 0
	}
	h, err := newHeader(m, seconds, config.Window)
	if err != nil {
		return nil, err
	}
	conn, err := streams.OpenStream(ctx, func(raw syscall.RawConn) error {
		if h.window == 0 {
			return nil
		}
		return control(raw, func(fd int) error { return setWindow(fd, h.window) })
	})
	if err != nil {
		return nil, err
	}
	socket := tcpOf(conn)
	if socket == nil {
		_ = conn.Close()
		return nil, errNotTCP
	}
	return &testStream{Conn: conn, socket: socket, header: h, key: streams.Key()}, nil
}

// baselineRTT is the lowest of a number of round trips with nothing else on the
// connection, as RFC 6349 section 3.2.1 takes it.
func baselineRTT(ctx context.Context, streams Streams) (time.Duration, error) {
	const (
		trips = 20
		apart = 10 * time.Millisecond
	)
	opening, cancel := context.WithTimeout(ctx, openWithin)
	defer cancel()
	conn, err := open(opening, streams, modeEcho, Config{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err = conn.begin(settleFor); err != nil {
		return 0, err
	}
	lowest := time.Duration(0)
	for i := range trips {
		var b [1]byte
		started := time.Now()
		if _, err = conn.Write([]byte{byte(i)}); err != nil {
			return 0, err
		}
		if _, err = io.ReadFull(conn, b[:]); err != nil {
			return 0, err
		}
		if took := time.Since(started); lowest == 0 || took < lowest {
			lowest = took
		}
		// TCP's own figure leaves out the time the two programs took.
		if info, ok := readTCPInfo(conn.socket); ok && info.lowestRTT > 0 {
			lowest = min(lowest, info.lowestRTT)
		}
		time.Sleep(apart)
	}
	return lowest, nil
}

func upload(conn *testStream, config Config, _ time.Time) (transfer, error) {
	err := conn.begin(config.duration() + 2*settleFor)
	if err != nil {
		return transfer{}, err
	}
	var t transfer
	if t.sent, err = send(conn, conn.socket, config.duration(), nil); err != nil {
		return transfer{}, err
	}
	if err = conn.socket.CloseWrite(); err != nil {
		return transfer{}, err
	}
	_, tail, err := receive(conn, time.Time{}, nil)
	if err != nil {
		return transfer{}, err
	}
	if _, err = parseReport(tail, conn.key, conn.header, &t.received); err != nil {
		return transfer{}, err
	}
	if t.received.Broken {
		return transfer{}, errBroken
	}
	if t.received.Bytes != t.sent.Written {
		return transfer{}, errAltered
	}
	return t, windowsAllowed(config.Window, t.sent.Window, t.received.Window, false)
}

func download(conn *testStream, config Config, origin time.Time) (transfer, error) {
	if err := conn.begin(config.duration() + 2*settleFor); err != nil {
		return transfer{}, err
	}
	got, tail, err := receive(conn, origin, holding(conn.socket, config.Window))
	if err != nil {
		return transfer{}, err
	}
	t := transfer{received: got}
	report, err := parseReport(tail, conn.key, conn.header, &t.sent)
	switch {
	case errors.Is(err, errAltered):
		return transfer{}, err
	case err != nil || report < 0:
		return transfer{}, errBroken
	}
	t.received.without(uint64(report))
	if t.received.Bytes != t.sent.Written {
		return transfer{}, errAltered
	}
	t.received.Window = receiveBuffer(conn.socket)
	return t, windowsAllowed(config.Window, t.sent.Window, t.received.Window, true)
}

var errBroken = errors.New("the connection failed before the transfer was complete")

// windowsAllowed says whether both ends had the window asked for. An operating
// system with a lower limit takes the limit and says nothing.
func windowsAllowed(wanted, sender, receiver uint32, reflectorSends bool) error {
	switch {
	case wanted == 0:
		return nil
	case sender < wanted:
		return &WindowError{Wanted: wanted, Allowed: sender, Reflector: reflectorSends}
	case receiver < wanted:
		return &WindowError{Wanted: wanted, Allowed: receiver, Reflector: !reflectorSends}
	default:
		return nil
	}
}
