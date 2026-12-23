// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"math"
	"net"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// watch samples a sending connection's round trip once a second.
type watch struct {
	socket  *net.TCPConn
	done    chan struct{}
	stopped sync.WaitGroup
	total   time.Duration
	windows uint64 // the sum of the receive windows
	samples int
}

func newWatch(socket *net.TCPConn) *watch {
	w := &watch{socket: socket, done: make(chan struct{})}
	w.stopped.Go(func() {
		ticker := time.NewTicker(sampleEvery)
		defer ticker.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-ticker.C:
				if info, ok := readTCPInfo(w.socket); ok {
					w.total += info.rtt
					w.windows += uint64(info.peerWindow)
					w.samples++
				}
			}
		}
	})
	return w
}

// stop ends the sampling and returns what TCP counted.
func (w *watch) stop(started time.Time) sent {
	close(w.done)
	w.stopped.Wait()
	took := time.Since(started)
	info, ok := readTCPInfo(w.socket)
	if !ok {
		return sent{Took: took}
	}
	held, capped := heldBuffer(w.socket)
	window := (w.windows + uint64(info.peerWindow)) / uint64(modtypes.SafeIntToUint32(w.samples+1))
	return sent{
		Buffer: held, Capped: capped, PeerWindow: uint32(min(window, math.MaxUint32)),
		Measured: true, Bytes: info.bytesSent, Retransmitted: info.bytesRetransmitted,
		RTTTotal: w.total, Samples: w.samples, MSS: info.mss, PathMTU: info.pathMTU, Window: sendBuffer(w.socket),
		Busy: info.busy, WindowLimited: info.windowLimited, BufferLimited: info.bufferLimited, Took: took,
	}
}

// waitDelivered returns once everything written is acknowledged, or after
// settleFor, so that the counts cover all of it.
func waitDelivered(socket *net.TCPConn) {
	const poll = 5 * time.Millisecond
	for until := time.Now().Add(settleFor); time.Now().Before(until); time.Sleep(poll) {
		if info, ok := readTCPInfo(socket); !ok || info.outstanding == 0 {
			return
		}
	}
}

// tcpInfo is what the operating system says of a connection.
type tcpInfo struct {
	rtt, lowestRTT, busy, windowLimited, bufferLimited time.Duration

	bytesSent, bytesRetransmitted uint64
	mss, pathMTU, peerWindow      uint32
	outstanding                   uint64 // bytes and segments not yet acknowledged
}
