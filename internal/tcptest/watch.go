// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"math"
	"net"
	"sync"
	"time"
)

// watch samples a sending connection's round trip once a second.
type watch struct {
	socket  *net.TCPConn
	done    chan struct{}
	stopped sync.WaitGroup
	total   time.Duration
	window  heldWindow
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
					w.window.add(info)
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
	w.window.add(info)
	return sent{
		Buffer: held, Capped: capped, PeerWindow: w.window.mean(),
		Measured: true, Bytes: info.bytesSent, Retransmitted: info.bytesRetransmitted,
		RTTTotal: w.total, Samples: w.samples, MSS: info.mss, PathMTU: info.pathMTU, Window: sendBuffer(w.socket),
		Busy: info.busy, WindowLimited: info.windowLimited, BufferLimited: info.bufferLimited, Took: took,
	}
}

// heldWindow is the receive window over the time that it held TCP back. A window that
// was small at first and large later would look large enough on a plain average, and the
// path would get the blame.
type heldWindow struct {
	last          time.Duration // how long it had held TCP back at the last sample
	held, average float64       // seconds, and bytes over them
	latest        uint32
}

func (h *heldWindow) add(info tcpInfo) {
	h.latest = info.peerWindow
	if since := (info.windowLimited - h.last).Seconds(); since > 0 {
		h.held += since
		h.average += (float64(info.peerWindow) - h.average) * since / h.held
		h.last = info.windowLimited
	}
}

// mean is the latest window where none held TCP back.
func (h *heldWindow) mean() uint32 {
	if h.held == 0 {
		return h.latest
	}
	return uint32(min(h.average, math.MaxUint32))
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
