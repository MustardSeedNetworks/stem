//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"fmt"
	"net"
	"testing"
	"time"
)

func TestEachTestHoldsASourcePortOfItsOwn(t *testing.T) {
	hold := func() *sourcePort {
		t.Helper()
		port, err := holdSourcePort(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(port.release)
		return port
	}
	first, second := hold(), hold()
	if first.number == second.number || second.number == usualSourcePort {
		t.Fatalf("two tests at once send from ports %d and %d", first.number, second.number)
	}

	// An answer is not queued a second time, for a socket that nobody reads.
	conn, err := net.Dial("udp4", fmt.Sprintf("127.0.0.1:%d", second.number))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err = conn.Write([]byte("answer")); err != nil {
		t.Fatal(err)
	}
	if err = second.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if n, _, readErr := second.conn.ReadFrom(make([]byte, 16)); readErr == nil {
		t.Errorf("the held port took in %d bytes", n)
	}
}
