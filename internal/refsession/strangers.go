// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	// strangersPerAddress is how many connections of one address may be saying who
	// they are at once, and maxStrangers how many of all addresses.
	strangersPerAddress = 3
	maxStrangers        = 64

	// A connection that is still saying who it is gives its place up only after
	// this long, or no two test masters behind one address would get through.
	busyFor = time.Second

	// An address may fail this often in a minute before each further failure
	// keeps its place for holdFailure, which is all the guesses it gets.
	freeFailures  = 5
	failureWindow = time.Minute
	holdFailure   = 2 * time.Second

	// maxFailing bounds what is remembered of addresses that failed.
	maxFailing = 4096

	// One host commonly has a whole IPv6 network of this size to itself.
	ipv6HostBits = 64
)

// strangers are the connections that have not proved themselves yet.
//
// Nothing here locks the port. The secret cannot be guessed, so a lock would stop
// nobody but the test master, whenever a stranger wanted it to. What a stranger can
// use up is places, so each address has few of its own, and a new connection takes
// the place of one that says nothing instead of being turned away.
type strangers struct {
	mu      sync.Mutex
	waiting map[netip.Prefix][]*stranger // oldest first
	total   int
	failing map[netip.Prefix]*failures
	// proven are the addresses a test master has come from. Whoever shares one, as
	// behind one NAT, must not be able to keep it out by failing.
	proven map[netip.Prefix]bool
}

type stranger struct {
	from  netip.Prefix
	conn  net.Conn
	since time.Time
	// spoke is that it has begun to say who it is.
	spoke bool
	// held is a failure that keeps its place, so that its address cannot try again
	// sooner.
	held bool
	gone chan struct{}
}

type failures struct {
	since time.Time
	count int
}

func newStrangers() *strangers {
	return &strangers{
		waiting: map[netip.Prefix][]*stranger{}, failing: map[netip.Prefix]*failures{}, proven: map[netip.Prefix]bool{},
	}
}

func hostOf(peer netip.Addr) netip.Prefix {
	bits := peer.BitLen()
	if peer.Is6() {
		bits = ipv6HostBits
	}
	host, _ := peer.Prefix(bits)
	return host
}

// admit gives conn a place among its address's, of which there are places, or
// returns nil when all of them are in use.
func (s *strangers) admit(conn net.Conn, peer netip.Addr, places int, now time.Time) *stranger {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := hostOf(peer)
	if own := s.waiting[from]; len(own) >= places {
		oldest := oldestIdle(own, now)
		if oldest == nil {
			return nil
		}
		s.evict(oldest)
	}
	if s.total >= maxStrangers {
		s.evict(s.mostWaiting())
	}
	st := &stranger{from: from, conn: conn, since: now, gone: make(chan struct{})}
	s.waiting[from] = append(s.waiting[from], st)
	s.total++
	return st
}

func oldestIdle(own []*stranger, now time.Time) *stranger {
	for _, st := range own {
		if !st.held && (!st.spoke || now.Sub(st.since) > busyFor) {
			return st
		}
	}
	return nil
}

// mostWaiting is the oldest connection of the address that has the most.
func (s *strangers) mostWaiting() *stranger {
	var most []*stranger
	for _, own := range s.waiting {
		if len(own) > len(most) {
			most = own
		}
	}
	return most[0]
}

// speaks marks st as saying who it is.
func (s *strangers) speaks(st *stranger) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.spoke = true
}

// prove frees the place of a connection that gave the secret, and remembers where
// it came from. Only a holder of the secret can add to what is remembered.
func (s *strangers) prove(st *stranger) {
	s.mu.Lock()
	s.proven[st.from] = true
	s.mu.Unlock()
	s.leave(st)
}

// leave frees st's place, if it still has one.
func (s *strangers) leave(st *stranger) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-st.gone:
	default:
		s.remove(st)
	}
}

// evict closes a connection whose place somebody else needs.
func (s *strangers) evict(st *stranger) {
	s.remove(st)
	_ = st.conn.Close()
}

func (s *strangers) remove(st *stranger) {
	own := s.waiting[st.from]
	for i, other := range own {
		if other == st {
			own = append(own[:i:i], own[i+1:]...)
			break
		}
	}
	if len(own) == 0 {
		delete(s.waiting, st.from)
	} else {
		s.waiting[st.from] = own
	}
	s.total--
	close(st.gone)
}

// failed records that st did not prove itself. first is whether this is the
// address's first failure in a while, and so worth a line in the log. A failure too
// many holds st's place until holdFailure is over or somebody needs it.
func (s *strangers) failed(st *stranger, now time.Time) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.failing[st.from]
	if f == nil || now.Sub(f.since) > failureWindow {
		if len(s.failing) >= maxFailing {
			clear(s.failing)
		}
		f = &failures{since: now}
		s.failing[st.from] = f
	}
	f.count++
	st.held = f.count > freeFailures && !s.proven[st.from]
	return f.count == 1, st.held
}
