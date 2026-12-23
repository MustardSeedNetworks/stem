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
	for name, from := range map[string]func(int) netip.Addr{"IPv4": v4, "IPv6": v6} {
		t.Run(name, func(t *testing.T) {
			var s strangers
			for n := range 2 * maxStrangers {
				arrive(t, &s, from(n), secured)
			}
			master := arrive(t, &s, netip.MustParseAddr("192.0.2.1"), silent)
			for n := range 2 * maxStrangers {
				arrive(t, &s, from(n), secured)
			}
			if master.dropped || !s.leave(master) {
				t.Error("the test master's only connection made room for strangers")
			}
			total := 0
			for _, held := range s.held {
				total += held
			}
			if len(s.waiting) != maxStrangers-1 || total != len(s.waiting) {
				t.Errorf("%d connections wait, and the networks hold %d", len(s.waiting), total)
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
