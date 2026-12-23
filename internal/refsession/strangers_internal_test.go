// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

// arrive gives a connection from address a place, as far as come.
func arrive(t *testing.T, s *strangers, address netip.Addr, come progress) *stranger {
	t.Helper()
	ours, theirs := net.Pipe()
	t.Cleanup(func() { _, _ = ours.Close(), theirs.Close() })
	st := s.admit(ours, address, strangersPerAddress)
	s.reached(st, come)
	return st
}

// With every place taken by handshakes that just finished, the network that has the
// most makes room, so one that has little keeps its place however little it has said.
func TestTheLargestNetworkMakesRoom(t *testing.T) {
	const networks = 300
	v4 := func(n int) netip.Addr {
		return netip.AddrFrom4([4]byte{10, 0, byte(n % networks >> 8), byte(n % networks)})
	}
	v6 := func(n int) netip.Addr { // a new address each time, in one of 300 networks
		return netip.AddrFrom16(
			[16]byte{
				0x20,
				1,
				13: byte(n >> 16),
				14: byte(n >> 8),
				15: byte(n),
				6:  byte(n % networks >> 8),
				7:  byte(n % networks),
			},
		)
	}
	site := func(n int) netip.Addr { // a network of its own each time, all in one site
		return netip.AddrFrom16([16]byte{0x20, 1, 6: byte(n >> 8), 7: byte(n)})
	}
	for name, from := range map[string]func(int) netip.Addr{"IPv4": v4, "IPv6": v6, "an IPv6 site": site} {
		t.Run(name, func(t *testing.T) {
			var s strangers
			for n := range 2 * maxStrangers {
				arrive(t, &s, from(n), secured)
			}
			master := arrive(t, &s, netip.MustParseAddr("192.0.2.1"), silent)
			master6 := arrive(t, &s, netip.MustParseAddr("2001:db8:9::1"), silent)
			for n := range 2 * maxStrangers {
				arrive(t, &s, from(n), secured)
			}
			if !s.leave(master) || !s.leave(master6) {
				t.Error("the test master's only connection made room for strangers")
			}
			if len(s.waiting) != maxStrangers-2 {
				t.Errorf("%d connections wait", len(s.waiting))
			}
			for len(s.waiting) > 0 {
				s.leave(s.waiting[0])
			}
			if len(s.inNetwork)+len(s.inSite) != 0 {
				t.Errorf("nobody waits, and the networks hold %v and %v", s.inNetwork, s.inSite)
			}
		})
	}
}

// At one address, a handshake that finished a while ago and brought no secret makes
// room before one that has only begun.
func TestAStalledHandshakeMakesRoomFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s strangers
		address := netip.MustParseAddr("192.0.2.1")
		stalled := arrive(t, &s, address, secured)
		time.Sleep(secretWithin + time.Millisecond)
		begun := arrive(t, &s, address, spoke)
		for range strangersPerAddress - 2 {
			arrive(t, &s, address, secured)
		}
		arrive(t, &s, address, silent)
		if !stalled.dropped || begun.dropped {
			t.Errorf(
				"stalled dropped = %v, begun dropped = %v; want only the stalled one",
				stalled.dropped,
				begun.dropped,
			)
		}
	})
}

// A connection that was dropped has not used its token, or its retry would fail.
func TestADroppedStreamKeepsItsToken(t *testing.T) {
	master := netip.MustParseAddr("192.0.2.1")
	s := NewServer(nil, ServerConfig{Observer: nobody{}})
	control, _ := net.Pipe()
	session, _ := s.begin(t.Context(), control, master, Request{Test: TestTCP, Duration: time.Minute, Streams: 1})
	issued, err := session.issue()
	if err != nil {
		t.Fatal(err)
	}
	st := arrive(t, s.strangers, master, spoke)
	s.strangers.drop(st)
	ours, theirs := net.Pipe()
	go func() { _, _ = theirs.Write(append([]byte{streamPreface}, issued[:]...)) }()
	s.admitStream(ours, st, func() { t.Error("a dropped connection was trusted") })
	if !session.redeem(issued) {
		t.Error("the dropped connection used up its token")
	}
}
