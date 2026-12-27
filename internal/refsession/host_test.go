// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// freePort is a loopback address that nothing listens on, which the host opens,
// closes and opens again.
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func newHost(t *testing.T, store *pairing.Store, address string) (*refsession.Host, *journal) {
	t.Helper()
	j := &journal{ended: make(chan refsession.Reason, 8)}
	host := refsession.NewHost(refsession.HostConfig{
		Limits: generous(), Observer: j,
		Stream: func(context.Context, *refsession.Session, net.Conn) {},
		Store:  store,
		Listen: func(ctx context.Context) (net.Listener, error) {
			return (&net.ListenConfig{}).Listen(ctx, "tcp", address)
		},
		Failed: func(err error) { t.Errorf("the listener failed: %v", err) },
	})
	t.Cleanup(host.Close)
	return host, j
}

func listening(t *testing.T, address string) bool {
	t.Helper()
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func TestThePortIsOpenOnlyWhilePaired(t *testing.T) {
	address := freePort(t)
	host, _ := newHost(t, newStore(t), address)
	if err := host.Resume(t.Context()); err != nil || host.Status().Paired || listening(t, address) {
		t.Fatalf("never paired: Resume = %v, status %+v", err, host.Status())
	}
	code, err := host.Pair(t.Context(), address, 0)
	if err != nil {
		t.Fatal(err)
	}
	open(t, code, tcpRequest())
	if status := host.Status(); !status.Paired || status.Session == nil || status.Fingerprint != code.Fingerprint {
		t.Errorf("status in a session = %+v", status)
	}
	if err = host.Unpair(); err != nil {
		t.Fatal(err)
	}
	if listening(t, address) || host.Status().Paired {
		t.Error("the port is open, or the pairing kept, after pairing was turned off")
	}
}

func TestReplacingTheCodeEndsTheSessionAndTheOldCode(t *testing.T) {
	address := freePort(t)
	host, journal := newHost(t, newStore(t), address)
	old, err := host.Pair(t.Context(), address, 0)
	if err != nil {
		t.Fatal(err)
	}
	client := open(t, old, tcpRequest())
	code, err := host.Pair(t.Context(), address, 0)
	if err != nil {
		t.Fatal(err)
	}
	<-client.Done()
	if why := <-journal.ended; why != refsession.ReasonRevoked {
		t.Errorf("the session ended for %q, want revoked", why)
	}
	if _, err = refsession.Open(t.Context(), old, tcpRequest()); !errors.Is(err, refsession.ErrOtherReflector) {
		t.Errorf("the old code: %v, want ErrOtherReflector", err)
	}
	open(t, code, tcpRequest())
}

func TestAPairingSurvivesARestart(t *testing.T) {
	address, store := freePort(t), newStore(t)
	before, journal := newHost(t, store, address)
	code, err := before.Pair(t.Context(), address, 0)
	if err != nil {
		t.Fatal(err)
	}
	client := open(t, code, tcpRequest())
	before.Close()
	<-client.Done()
	// Told that the pairing was revoked, the user would make a new code for nothing.
	if why := <-journal.ended; why != refsession.ReasonIdle || client.Why() != why {
		t.Errorf("the session ended for %q and the test master was told %q, want idle", why, client.Why())
	}
	if listening(t, address) {
		t.Fatal("a stopped daemon still listens")
	}
	after, _ := newHost(t, store, address)
	if err = after.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	open(t, code, tcpRequest())
}

// The request that turned pairing on ends long before the pairing does.
func TestThePortOutlivesTheRequestThatOpenedIt(t *testing.T) {
	address := freePort(t)
	host, _ := newHost(t, newStore(t), address)
	request, done := context.WithCancel(t.Context())
	code, err := host.Pair(request, address, 0)
	if err != nil {
		t.Fatal(err)
	}
	done()
	open(t, code, tcpRequest())
}

// A port somebody else has must not leave a pairing that cannot be used.
func TestAPortInUseLeavesNoPairing(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	store := newStore(t)
	host, _ := newHost(t, store, ln.Addr().String())
	if _, err = host.Pair(t.Context(), ln.Addr().String(), 0); err == nil {
		t.Fatal("paired on a port that was in use")
	}
	if _, err = store.Load(); !errors.Is(err, pairing.ErrNotPaired) || host.Status().Paired {
		t.Errorf("a pairing was kept: %v", err)
	}
}

// The operator's limit is kept with the pairing, so a restart does not lift it.
func TestAnOperatorsRateLimitIsKept(t *testing.T) {
	limited := newStore(t)
	_, _, err := limited.Create("192.0.2.10:3842", 50)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := limited.Load()
	if err != nil {
		t.Fatal(err)
	}
	if kept.MaxMbps != 50 {
		t.Errorf("limit after a restart = %g Mbps, want 50", kept.MaxMbps)
	}
}
