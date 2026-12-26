//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"

	"golang.org/x/sys/unix"
)

// usualSourcePort is the UDP port a test sends from, unless another program has it.
const usualSourcePort = 12345

// sourcePort is a UDP port that no other program on this computer gets while it is held.
// The answers to a test are told from those of another one here by it.
type sourcePort struct {
	conn   net.PacketConn
	number uint16
}

func holdSourcePort(ctx context.Context) (*sourcePort, error) {
	conn, err := listenUnread(ctx, usualSourcePort)
	if errors.Is(err, unix.EADDRINUSE) {
		conn, err = listenUnread(ctx, 0)
	}
	if err != nil {
		return nil, fmt.Errorf("open a UDP port to send from: %w", err)
	}
	address, err := netip.ParseAddrPort(conn.LocalAddr().String())
	if err != nil {
		return nil, errors.Join(fmt.Errorf("read the UDP port to send from: %w", err), conn.Close())
	}
	return &sourcePort{conn: conn, number: address.Port()}, nil
}

func (p *sourcePort) release() {
	_ = p.conn.Close()
}

// listenUnread opens a UDP port whose socket takes nothing in: the answers are read off the
// line, and would otherwise be queued a second time.
func listenUnread(ctx context.Context, port int) (net.PacketConn, error) {
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var filterErr error
		drop := [1]unix.SockFilter{{Code: unix.BPF_RET | unix.BPF_K}}
		err := raw.Control(func(fd uintptr) {
			filterErr = unix.SetsockoptSockFprog(int(fd), unix.SOL_SOCKET, unix.SO_ATTACH_FILTER,
				&unix.SockFprog{Len: uint16(len(drop)), Filter: &drop[0]})
		})
		return errors.Join(err, filterErr)
	}}
	return config.ListenPacket(ctx, "udp4", fmt.Sprintf(":%d", port))
}
