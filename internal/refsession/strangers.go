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
	ipv6SiteBits        = 48

	// maxReported bounds the lines in the log about connections that failed, one
	// an address, each reportEvery.
	maxReported = 100
	reportEvery = time.Minute

	// secretWithin is how long after its handshake a connection may take to send the
	// secret before it counts for no more than a silent one.
	secretWithin = time.Second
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
// wanted it to. What a stranger can use up is places. When its address or network has
// none left, the connection that has come the least far makes room, and the oldest of
// those. When there is none left at all, that one is taken from the network that holds
// the most, and among equals from the site that does: whoever has a whole IPv6 site can
// put each connection in a network of its own. A test master sends its secret together
// with the end of its handshake, so one that finishes the handshake and then says
// nothing counts as the least far soon.
//
// That leaves two ways to keep the test master out, both by finishing handshakes
// without a pause. One takes more of them than strangersPerAddress within secretWithin,
// at its own address or in its own /64 on IPv6. The other takes as many as
// maxStrangers, spread so thin that no one holds more than the test master does: from
// more than maxStrangers addresses or sites, or networks of its own site. How soon
// either wins against a test master's retries depends on how far away it is.
type strangers struct {
	mu      sync.Mutex
	waiting []*stranger // oldest first
	// How many of them each network and each site has.
	inNetwork, inSite map[netip.Prefix]int

	reported      map[netip.Addr]struct{}
	reportedSince time.Time
}

type stranger struct {
	from    netip.Addr
	network netip.Prefix // the hosts that count as one, for IPv6
	site    netip.Prefix // the networks that one owner commonly has, for IPv6
	conn    net.Conn
	come    progress
	since   time.Time // when it came so far
	// dropped is that it had to make room for another.
	dropped bool
}

// worth is how far st has come, for deciding who makes room.
func (st *stranger) worth(now time.Time) progress {
	if st.come == secured && now.Sub(st.since) > secretWithin {
		return silent
	}
	return st.come
}

// block is the block of addresses that address is in: ipv6Bits long for IPv6, and only
// itself for IPv4.
func block(address netip.Addr, ipv6Bits int) netip.Prefix {
	bits := address.BitLen()
	if address.Is6() {
		bits = ipv6Bits
	}
	prefix, _ := address.Prefix(bits)
	return prefix
}

// admit gives conn a place, and takes the place of others when its address, which
// may have places, its network or all addresses together have none left.
func (s *strangers) admit(conn net.Conn, from netip.Addr, places int) *stranger {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &stranger{from: from, network: block(from, ipv6NetworkBits), site: block(from, ipv6SiteBits), conn: conn}
	now := time.Now()
	if s.inNetwork[st.network] >= places {
		s.makeRoom(places, now, func(other *stranger) bool { return other.from == from })
		s.makeRoom(
			max(places, strangersPerNetwork),
			now,
			func(other *stranger) bool { return other.network == st.network },
		)
	}
	for len(s.waiting) >= max(places, maxStrangers) {
		most, mostInSite := 0, 0
		for _, other := range s.waiting {
			held, inSite := s.inNetwork[other.network], s.inSite[other.site]
			if held > most || (held == most && inSite > mostInSite) {
				most, mostInSite = held, inSite
			}
		}
		drop, _ := s.leastFar(now, func(other *stranger) bool {
			return s.inNetwork[other.network] == most && s.inSite[other.site] == mostInSite
		})
		s.drop(drop)
	}
	if s.inNetwork == nil {
		s.inNetwork, s.inSite = map[netip.Prefix]int{}, map[netip.Prefix]int{}
	}
	s.waiting = append(s.waiting, st)
	s.count(st, 1)
	return st
}

// makeRoom drops connections among those that match until one more fits in places.
func (s *strangers) makeRoom(places int, now time.Time, match func(*stranger) bool) {
	for {
		drop, total := s.leastFar(now, match)
		if total < places {
			return
		}
		s.drop(drop)
	}
}

// leastFar is the connection to drop first among those that match, and how many do.
func (s *strangers) leastFar(now time.Time, match func(*stranger) bool) (*stranger, int) {
	var least *stranger
	total := 0
	for _, st := range s.waiting { // oldest first
		if match(st) {
			total++
			if least == nil || st.worth(now) < least.worth(now) {
				least = st
			}
		}
	}
	return least, total
}

func (s *strangers) drop(st *stranger) {
	st.dropped = true
	_ = st.conn.Close()
	s.remove(st)
}

// reached records how far st has come.
func (s *strangers) reached(st *stranger, come progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.come, st.since = come, time.Now()
}

func (s *strangers) remove(st *stranger) {
	if i := slices.Index(s.waiting, st); i >= 0 {
		s.waiting = slices.Delete(s.waiting, i, i+1)
		s.count(st, -1)
	}
}

// count adds n to what st's network and site hold.
func (s *strangers) count(st *stranger, n int) {
	add := func(held map[netip.Prefix]int, prefix netip.Prefix) {
		if held[prefix] += n; held[prefix] == 0 {
			delete(held, prefix)
		}
	}
	add(s.inNetwork, st.network)
	add(s.inSite, st.site)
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
