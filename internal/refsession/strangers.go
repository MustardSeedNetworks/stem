// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	// How many connections may be saying who they are at once: from one address,
	// from one IPv6 network of the size a host commonly has to itself, and in all.
	strangersPerAddress = 256
	strangersPerNetwork = 256
	maxStrangers        = 1024
	ipv6NetworkBits     = 64

	// maxReported bounds the lines in the log about connections that failed, one
	// an address, each reportEvery.
	maxReported = 100
	reportEvery = time.Minute
)

// progress is how far a connection has come towards proving itself.
type progress int

const (
	silent  progress = iota
	spoke            // it sent a first byte
	secured          // it finished the TLS handshake
)

// strangers are the connections that have not proved themselves yet.
//
// Nothing here locks the port or slows an address down. The secret cannot be
// guessed, so either would stop nobody but the test master, whenever a stranger
// wanted it to. What a stranger can use up is places. When there is none left, the
// connection that has come the least far makes room, and the oldest of those. A test
// master is as far as it can be within a round trip or two and then sends its secret
// at once, so it gets in, on a retry at worst.
type strangers struct {
	mu      sync.Mutex
	waiting []*stranger // oldest first

	reported      map[netip.Addr]struct{}
	reportedSince time.Time
}

type stranger struct {
	from    netip.Addr
	network netip.Prefix // the hosts that count as one, for IPv6
	conn    net.Conn
	come    progress
	// dropped is that it had to make room for another.
	dropped bool
}

func networkOf(address netip.Addr) netip.Prefix {
	bits := address.BitLen()
	if address.Is6() {
		bits = ipv6NetworkBits
	}
	network, _ := address.Prefix(bits)
	return network
}

// admit gives conn a place, and takes the place of others when its address, which
// may have places, its network or all addresses together have none left.
func (s *strangers) admit(conn net.Conn, from netip.Addr, places int) *stranger {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &stranger{from: from, network: networkOf(from), conn: conn}
	if len(s.waiting) >= places {
		s.makeRoom(places, func(other *stranger) bool { return other.from == from })
		s.makeRoom(max(places, strangersPerNetwork), func(other *stranger) bool { return other.network == st.network })
		s.makeRoom(max(places, maxStrangers), func(*stranger) bool { return true })
	}
	s.waiting = append(s.waiting, st)
	return st
}

// makeRoom drops connections among those that match until one more fits in places.
func (s *strangers) makeRoom(places int, match func(*stranger) bool) {
	for {
		total, drop := 0, (*stranger)(nil)
		for _, st := range s.waiting { // oldest first
			if match(st) {
				total++
				if drop == nil || st.come < drop.come {
					drop = st
				}
			}
		}
		if total < places {
			return
		}
		drop.dropped = true
		_ = drop.conn.Close()
		s.remove(drop)
	}
}

// reached records how far st has come.
func (s *strangers) reached(st *stranger, come progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.come = come
}

func (s *strangers) remove(st *stranger) {
	if i := slices.Index(s.waiting, st); i >= 0 {
		s.waiting = slices.Delete(s.waiting, i, i+1)
	}
}

// leave frees st's place, and says whether it still had one.
func (s *strangers) leave(st *stranger) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(st)
	return !st.dropped
}

// report says whether the log should have a line for st, which did not prove itself.
func (s *strangers) report(st *stranger, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.reportedSince) > reportEvery {
		s.reported, s.reportedSince = map[netip.Addr]struct{}{}, now
	}
	if _, already := s.reported[st.from]; already || st.dropped || len(s.reported) >= maxReported {
		return false
	}
	s.reported[st.from] = struct{}{}
	return true
}
