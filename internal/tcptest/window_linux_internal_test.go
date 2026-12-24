// SPDX-License-Identifier: BUSL-1.1

//go:build linux

package tcptest

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// Whatever the system makes of the window during a transfer, it is back at what was
// asked for after each read.
func TestTheWindowIsHeldDuringTheTransfer(t *testing.T) {
	const window, moved = 16 << 10, 128 << 10
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		sender, dialErr := (&net.Dialer{}).DialContext(t.Context(), "tcp", ln.Addr().String())
		if dialErr != nil {
			return
		}
		_, _ = sender.Write(make([]byte, moved))
		_ = sender.Close()
	}()
	conn, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	socket := tcpOf(conn)
	if err = onSocket(socket, func(fd int) error { return setWindow(fd, window) }); err != nil {
		t.Fatal(err)
	}
	limit := func() int {
		now := 0
		if limitErr := onSocket(socket, func(fd int) error {
			var getErr error
			now, getErr = unix.GetsockoptInt(fd, unix.IPPROTO_TCP, unix.TCP_WINDOW_CLAMP)
			return getErr
		}); limitErr != nil {
			t.Error(limitErr)
		}
		return now
	}
	hold := holding(socket, window)
	got, _, err := receive(conn, time.Now(), func() error {
		// Linux does this by itself, depending on the frames that arrive.
		if raiseErr := onSocket(socket, func(fd int) error {
			return unix.SetsockoptInt(fd, unix.IPPROTO_TCP, unix.TCP_WINDOW_CLAMP, 2*window)
		}); raiseErr != nil {
			return raiseErr
		}
		if holdErr := hold(); holdErr != nil {
			return holdErr
		}
		if now := limit(); now != window {
			t.Errorf("the window's limit is %d, want %d", now, window)
		}
		return nil
	})
	if err != nil || got.Bytes != moved {
		t.Errorf("%+v, %v; want all %d bytes", got, err, moved)
	}
	if _, err = conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Errorf("after the end: %v", err)
	}
}

// A reflector that got less of a window than was asked for ends the test.
func TestTheReflectorsWindowIsChecked(t *testing.T) {
	const window = 64 << 10
	short := reflectorThat(t, func(stream net.Conn, h header, key refsession.FrameKey) {
		n, _ := io.Copy(io.Discard, stream)
		_ = writeReport(stream, key, h, received{Bytes: uint64(n), Window: window / 2})
	})
	_, err := together(t.Context(), short, Config{Streams: 1, Window: window}, modeUp, upload)
	limited, ok := errors.AsType[*WindowError](err)
	if !ok || !limited.Reflector || limited.Allowed != window/2 {
		t.Errorf("err = %v, want the reflector's window", err)
	}
}

// Whatever the routes say, the test's connections stay on the interface.
func TestTheDialerIsBoundToTheInterface(t *testing.T) {
	dialer, err := Dialer("lo", "127.0.0.1:3842")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	conn, err := dialer.DialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	bound := ""
	if err = onSocket(tcpOf(conn), func(fd int) error {
		var getErr error
		bound, getErr = unix.GetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE)
		return getErr
	}); err != nil || bound != "lo" {
		t.Errorf("bound to %q, %v; want lo", bound, err)
	}
}
