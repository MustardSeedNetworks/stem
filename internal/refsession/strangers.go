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
	strangersPerAddress = 32
	strangersPerNetwork = 64
	maxStrangers        = 256
	ipv6NetworkBits     = 64

	// maxReported bounds the lines in the log about connections that failed, one
	// an address, each reportEvery.
	maxReported = 100
	reportEvery = time.Minute
)

// strangers are the connections that have not proved themselves yet.
//
// Nothing here locks the port or slows an address down. The secret cannot be
// guessed, so either would stop nobody but the test master, whenever a stranger
// wanted it to. What a stranger can use up is places. The oldest connection of an
// address therefore makes room for its next one, so a test master gets in unless a
// whole address's worth of others arrive in the few milliseconds it needs, at the
// very address it comes from.
type strangers struct {
	mu      sync.Mutex
	waiting []*stranger // oldest first

	reported      map[netip.Addr]struct{}
	reportedSince time.Time
}

type stranger struct {
	from netip.Addr
	conn net.Conn
	// dropped is that it had to make room for another.
	dropped bool
}

func (st *stranger) network() netip.Prefix {
	bits := st.from.BitLen()
	if st.from.Is6() {
		bits = ipv6NetworkBits
	}
	network, _ := st.from.Prefix(bits)
	return network
}

// admit gives conn a place, and takes the place of others when its address, which
// may have places, its network or all addresses together have none left.
func (s *strangers) admit(conn net.Conn, from netip.Addr, places int) *stranger {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &stranger{from: from, conn: conn}
	network := st.network()
	if len(s.waiting) < places {
		s.waiting = append(s.waiting, st)
		return st
	}
	s.makeRoom(places, func(other *stranger) bool { return other.from == from })
	s.makeRoom(max(places, strangersPerNetwork), func(other *stranger) bool { return other.network() == network })
	s.makeRoom(max(places, maxStrangers), func(*stranger) bool { return true })
	s.waiting = append(s.waiting, st)
	return st
}

// makeRoom drops connections among those that match until one more fits in places:
// the oldest one of the address that has the most.
func (s *strangers) makeRoom(places int, match func(*stranger) bool) {
	for {
		from := map[netip.Addr]int{}
		total := 0
		for _, st := range s.waiting {
			if match(st) {
				total++
				from[st.from]++
			}
		}
		if total < places {
			return
		}
		var drop *stranger
		for _, st := range s.waiting {
			if match(st) && (drop == nil || from[st.from] > from[drop.from]) {
				drop = st
			}
		}
		drop.dropped = true
		_ = drop.conn.Close()
		s.remove(drop)
	}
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
