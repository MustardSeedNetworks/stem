// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func readTCPInfo(conn *net.TCPConn) (tcpInfo, bool) {
	var info *unix.TCPInfo
	err := onSocket(conn, func(fd int) error {
		var infoErr error
		info, infoErr = unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO)
		return infoErr
	})
	// Bytes_sent came with Linux 4.19, the last of the fields used here.
	if err != nil || (info.Bytes_sent == 0 && info.Data_segs_out > 0) {
		return tcpInfo{}, false
	}
	return tcpInfo{
		rtt:                time.Duration(info.Rtt) * time.Microsecond,
		lowestRTT:          time.Duration(info.Min_rtt) * time.Microsecond,
		busy:               microseconds(info.Busy_time),
		windowLimited:      microseconds(info.Rwnd_limited),
		bufferLimited:      microseconds(info.Sndbuf_limited),
		bytesSent:          info.Bytes_sent,
		bytesRetransmitted: info.Bytes_retrans,
		mss:                info.Snd_mss,
		pathMTU:            info.Pmtu,
		peerWindow:         info.Snd_wnd,
		outstanding:        uint64(info.Unacked) + uint64(info.Notsent_bytes),
	}, true
}

func microseconds(n uint64) time.Duration {
	const longest = math.MaxInt64 / int64(time.Microsecond)
	if n > uint64(longest) {
		return math.MaxInt64
	}
	return time.Duration(n) * time.Microsecond
}

// setWindow gives a connection's end a window of this many bytes: the receive
// window it advertises and the buffer it sends from.
func setWindow(fd int, window uint32) error {
	for _, option := range []struct{ level, name int }{
		{unix.SOL_SOCKET, unix.SO_RCVBUF},
		{unix.SOL_SOCKET, unix.SO_SNDBUF},
		{unix.IPPROTO_TCP, unix.TCP_WINDOW_CLAMP},
	} {
		if err := unix.SetsockoptInt(fd, option.level, option.name, int(window)); err != nil {
			return err
		}
	}
	return nil
}

// holdWindow sets the limit of the receive window again when the system has changed it.
// Linux works it out anew from the receive buffer as soon as it has seen how large the
// arriving frames are, and then allows more than was asked for.
func holdWindow(fd int, window uint32) error {
	now, err := unix.GetsockoptInt(fd, unix.IPPROTO_TCP, unix.TCP_WINDOW_CLAMP)
	if err != nil || now == int(window) {
		return err
	}
	return unix.SetsockoptInt(fd, unix.IPPROTO_TCP, unix.TCP_WINDOW_CLAMP, int(window))
}

// rawBuffer is a socket buffer's size in the system's own count.
func rawBuffer(conn *net.TCPConn, option int) uint32 {
	var size int
	if onSocket(conn, func(fd int) error {
		var err error
		size, err = unix.GetsockoptInt(fd, unix.SOL_SOCKET, option)
		return err
	}) != nil {
		return 0
	}
	return modtypes.SafeIntToUint32(size)
}

// buffer is a socket buffer's size as it was asked for: Linux doubles it, for its
// own bookkeeping, and reports it doubled. It is smaller than asked when the
// system's limit is.
func buffer(conn *net.TCPConn, option int) uint32 {
	const doubled = 2
	return rawBuffer(conn, option) / doubled
}

// heldBuffer is the send buffer's size, and whether it has reached the most that the
// system gives a connection. Linux makes it larger as the connection speeds up, so on a
// path that is slow for another reason it stays below that.
func heldBuffer(conn *net.TCPConn) (uint32, bool) {
	size := rawBuffer(conn, unix.SO_SNDBUF)
	limits, err := os.ReadFile("/proc/sys/net/ipv4/tcp_wmem") // least, first and most
	if err != nil {
		return size, false
	}
	const last, decimal, bits = 2, 10, 32
	fields := strings.Fields(string(limits))
	if len(fields) <= last {
		return size, false
	}
	most, err := strconv.ParseUint(fields[last], decimal, bits)
	return size, err == nil && uint64(size) >= most
}

func sendBuffer(conn *net.TCPConn) uint32    { return buffer(conn, unix.SO_SNDBUF) }
func receiveBuffer(conn *net.TCPConn) uint32 { return buffer(conn, unix.SO_RCVBUF) }

// bindToDevice keeps a connection on one interface, whatever the routes say.
func bindToDevice(fd int, iface string) error { return unix.BindToDevice(fd, iface) }
