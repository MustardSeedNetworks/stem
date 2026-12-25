// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

func ask(t *testing.T, code pairing.Code) (refsession.State, error) {
	t.Helper()
	return refsession.CheckFrom(t.Context(), &net.Dialer{}, code)
}

func TestACheckSaysHowTheReflectorIs(t *testing.T) {
	r := startReflector(t, generous())
	got, err := ask(t, r.code)
	want := refsession.State{
		Running: true, LinkMbps: 2500, MaxMbps: 1000, Address: "127.0.0.1",
		Profile: "custom", Filter: "y1564", Port: 4000, OUI: "00:11:22",
	}
	if err != nil || got != want {
		t.Errorf("CheckFrom = %+v, %v, want %+v", got, err, want)
	}
	if events := r.journal.all(); len(events) != 0 || r.Current() != nil {
		t.Errorf("a check left %v and the session %v", events, r.Current())
	}
}

// Whoever looks after a list of devices must not disturb the test running on one.
func TestACheckLeavesTheSessionAlone(t *testing.T) {
	r := startReflector(t, generous())
	client := open(t, r.code, tcpRequest())
	session := r.Current()
	if _, err := ask(t, r.code); err != nil {
		t.Fatal(err)
	}
	if r.Current() != session {
		t.Error("the check took the place of the session")
	}
	if _, err := client.OpenStream(t.Context(), nil); err != nil {
		t.Errorf("the session no longer works: %v", err)
	}
}

func TestACheckTellsAStrangerNothing(t *testing.T) {
	r := startReflector(t, generous())
	got, err := ask(t, r.wrongCode())
	refusedFor(t, err, refsession.ReasonCredentials)
	if got != (refsession.State{}) {
		t.Errorf("SECURITY: a wrong secret is told %+v", got)
	}
	if events := r.journal.begun(); !slices.Equal(events, []string{"forbidden"}) {
		t.Errorf("SECURITY: a wrong secret in a check is reported as %v, want forbidden", events)
	}
}

func TestACheckDoesNotGiveItsSecretToAnotherReflector(t *testing.T) {
	r, other := startReflector(t, generous()), startReflector(t, generous())
	code := r.code
	code.Address = other.code.Address
	if _, err := ask(t, code); !errors.Is(err, refsession.ErrOtherReflector) {
		t.Errorf("CheckFrom = %v, want ErrOtherReflector", err)
	}
}

func TestChecksAtOnceAreAnsweredOneAfterTheOther(t *testing.T) {
	r := startReflector(t, generous())
	const checks = 5
	started, failed := time.Now(), atomic.Int32{}
	done := make(chan struct{})
	for range checks {
		go func() {
			if _, err := refsession.CheckFrom(context.WithoutCancel(t.Context()), &net.Dialer{}, r.code); err != nil {
				failed.Add(1)
			}
			done <- struct{}{}
		}()
	}
	for range checks {
		<-done
	}
	if n := failed.Load(); n != 0 {
		t.Errorf("%d of %d checks got no answer", n, checks)
	}
	if took := time.Since(started); took < (checks-1)*refsession.CheckEveryForTest {
		t.Errorf("%d checks were answered in %v", checks, took)
	}
}

func TestACheckAfterThePairingWasReplaced(t *testing.T) {
	r := startReflector(t, generous())
	r.Revoke()
	_, err := ask(t, r.code)
	refusedFor(t, err, refsession.ReasonRevoked)
}
