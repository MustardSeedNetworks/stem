// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"context"
	"net"
	"syscall"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// Serve is the reflector's end of one test stream.
func Serve(ctx context.Context, session *refsession.Session, stream net.Conn) {
	socket := tcpOf(stream)
	h, err := readHeader(stream)
	if err != nil || socket == nil {
		return
	}
	if h.window > 0 && onSocket(socket, func(fd int) error { return setWindow(fd, h.window) }) != nil {
		return
	}
	switch h.mode {
	case modeEcho:
		echo(ctx, session, stream)
	case modeUp:
		got, _, readErr := receive(stream, session.Started, holding(socket, h.window))
		session.Received.Add(got.Bytes)
		got.Window, got.Broken = receiveBuffer(socket), readErr != nil
		_ = writeReport(stream, session.Key, h, got)
	case modeDown:
		figures, sendErr := send(stream, socket, time.Duration(h.seconds)*time.Second, func(n uint64) error {
			// Counted before its time, a piece would be too much for the session's rate.
			if paceErr := session.Pace(ctx, n); paceErr != nil {
				return paceErr
			}
			session.Sent.Add(n)
			return nil
		})
		if sendErr == nil {
			_ = writeReport(stream, session.Key, h, figures)
		}
	}
}

// echo returns what the baseline sends, at no more than the session's rate.
func echo(ctx context.Context, session *refsession.Session, stream net.Conn) {
	var buffer [1 << 10]byte
	for {
		n, err := stream.Read(buffer[:])
		if err != nil || n <= 0 {
			return
		}
		moved := uint64(n)
		if session.Pace(ctx, moved) != nil {
			return
		}
		session.Received.Add(moved)
		if _, err = stream.Write(buffer[:n]); err != nil {
			return
		}
		session.Sent.Add(moved)
	}
}

// tcpOf is the TCP connection under a test stream.
func tcpOf(stream net.Conn) *net.TCPConn {
	if wrapped, ok := stream.(interface{ NetConn() net.Conn }); ok {
		stream = wrapped.NetConn()
	}
	socket, _ := stream.(*net.TCPConn)
	return socket
}

// holding keeps the receiving end of a connection to the window that was set, or is
// nil when none was.
func holding(conn *net.TCPConn, window uint32) func() error {
	if window == 0 {
		return nil
	}
	return func() error {
		return onSocket(conn, func(fd int) error { return holdWindow(fd, window) })
	}
}

// onSocket runs f on conn's descriptor.
func onSocket(conn syscall.Conn, f func(fd int) error) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	return control(raw, f)
}

func control(raw syscall.RawConn, f func(fd int) error) error {
	var failed error
	if err := raw.Control(func(fd uintptr) { failed = f(int(fd)) }); err != nil {
		return err
	}
	return failed
}
