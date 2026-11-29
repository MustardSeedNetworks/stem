// SPDX-License-Identifier: BUSL-1.1

package auth_test

// The lockout mechanism (slot accounting, the hashing gate, the dummy hash)
// is foundation's and tested there. These tests pin stem's wiring: its
// limits, which account counts, and the login paths that pass through it.

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const (
	lockoutPassword = "kettle-orbit-granite-velvet-42"
	lockoutClient   = "192.0.2.1"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newLockoutManager(t *testing.T) (*auth.Manager, *fakeClock) {
	t.Helper()
	m, err := auth.NewManager("secret", time.Minute, "admin", lockoutPassword)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(m.Stop)
	clock := &fakeClock{now: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)}
	auth.SetClockForTest(m, clock.Now)
	return m, clock
}

func failLogins(t *testing.T, m *auth.Manager, username string, n int) {
	t.Helper()
	for range n {
		_, _, err := m.AuthenticateWithRefresh(t.Context(), lockoutClient, username, "wrong-password-entirely")
		if !errors.Is(err, lockout.ErrInvalidCredentials) && !errors.Is(err, lockout.ErrLocked) {
			t.Fatalf("wrong password: got %v, want ErrInvalidCredentials or ErrLocked", err)
		}
	}
}

// locked reports whether the account refuses a login attempt now.
func locked(m *auth.Manager) bool {
	release, ok := m.BeginLoginAttempt()
	if ok {
		release(true)
	}
	return !ok
}

func TestLockout_LocksAfterMaxFailuresThenRefusesCorrectPassword(t *testing.T) {
	t.Parallel()
	m, _ := newLockoutManager(t)

	failLogins(t, m, "admin", auth.MaxFailedLogins-1)
	if locked(m) {
		t.Fatal("locked before the failure threshold")
	}
	if _, _, err := m.AuthenticateWithRefresh(t.Context(), lockoutClient, "admin", lockoutPassword); err != nil {
		t.Fatalf("correct password before the threshold: %v", err)
	}

	failLogins(t, m, "admin", 1)
	if _, _, err := m.AuthenticateWithRefresh(
		t.Context(), lockoutClient, "admin", lockoutPassword,
	); !errors.Is(err, lockout.ErrLocked) {
		t.Fatalf("correct password while locked: got %v, want ErrLocked", err)
	}
	if _, err := m.Authenticate(
		t.Context(),
		lockoutClient,
		"admin",
		lockoutPassword,
	); !errors.Is(
		err,
		lockout.ErrLocked,
	) {
		t.Fatalf("Authenticate while locked: got %v, want ErrLocked", err)
	}
}

func TestLockout_LastsLockoutDurationThenRelocksOnNextFailure(t *testing.T) {
	t.Parallel()
	m, clock := newLockoutManager(t)
	failLogins(t, m, "admin", auth.MaxFailedLogins)

	clock.Advance(auth.LockoutDuration - time.Second)
	if !locked(m) {
		t.Fatal("lock expired early")
	}
	clock.Advance(2 * time.Second)
	if locked(m) {
		t.Fatal("lock did not expire")
	}
	failLogins(t, m, "admin", 1)
	if !locked(m) {
		t.Fatal("one failure after expiry must re-lock")
	}
}

func TestLockout_WhatClearsTheLock(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		clear func(t *testing.T, m *auth.Manager)
	}{
		{name: "completed login", clear: func(_ *testing.T, m *auth.Manager) { m.ResetLoginFailures() }},
		{
			name: "password set through setup or recovery",
			clear: func(t *testing.T, m *auth.Manager) {
				t.Helper()
				if err := m.ReplaceCredential(m.GetPasswordHash(), false); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newStoreManager(t, filepath.Join(t.TempDir(), "auth"), "admin", lockoutPassword)
			failLogins(t, m, "admin", auth.MaxFailedLogins)
			tt.clear(t, m)
			if _, _, err := m.AuthenticateWithRefresh(
				t.Context(),
				lockoutClient,
				"admin",
				lockoutPassword,
			); err != nil {
				t.Fatalf("login after the lock was cleared: %v", err)
			}
		})
	}
}

func TestLockout_AccountsThatNeverLock(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		hash     string
		username string
	}{
		{name: "unknown username", hash: "claimed", username: "someone-else"},
		{name: "unclaimed daemon", hash: "", username: "admin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var m *auth.Manager
			if tt.hash == "" {
				var err error
				if m, err = auth.NewManagerFromHash("secret", time.Minute, "admin", ""); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(m.Stop)
			} else {
				m, _ = newLockoutManager(t)
			}
			failLogins(t, m, tt.username, auth.MaxFailedLogins*3)
			if locked(m) {
				t.Fatal("the account locked")
			}
		})
	}
}

func TestLockout_SecondFactorAttemptsShareTheLimit(t *testing.T) {
	t.Parallel()
	m, _ := newLockoutManager(t)
	for range auth.MaxFailedLogins {
		release, ok := m.BeginLoginAttempt()
		if !ok {
			t.Fatal("refused before the limit")
		}
		release(false)
	}
	if _, _, err := m.AuthenticateWithRefresh(
		t.Context(), lockoutClient, "admin", lockoutPassword,
	); !errors.Is(err, lockout.ErrLocked) {
		t.Fatalf("wrong codes did not lock password logins: %v", err)
	}
}

// TestLockout_PerClientHashCap pins stem's MaxVerifiesPerClient: a client
// holding that many hashes is refused at once, and another client is not.
func TestLockout_PerClientHashCap(t *testing.T) {
	t.Parallel()
	m, _ := newLockoutManager(t)
	entered := make(chan struct{})
	hold := make(chan struct{})
	auth.SetLockoutForTest(m, func(c *lockout.Config) {
		c.Verify = func(string, string) (bool, error) {
			entered <- struct{}{}
			<-hold
			return false, nil
		}
	})

	var wg sync.WaitGroup
	for range auth.MaxVerifiesPerClient {
		wg.Go(func() {
			_, _ = m.Authenticate(context.Background(), "198.51.100.1", "nobody", "x")
		})
		<-entered
	}
	if _, err := m.Authenticate(t.Context(), "198.51.100.1", "nobody", "x"); !errors.Is(err, lockout.ErrBusy) {
		t.Errorf("over the per-client cap: got %v, want ErrBusy", err)
	}
	wg.Go(func() {
		_, _ = m.Authenticate(context.Background(), "198.51.100.2", "nobody", "x")
	})
	<-entered
	close(hold)
	wg.Wait()
}

func TestMFAPendingToken_RevokedAfterUse(t *testing.T) {
	t.Parallel()
	m, _ := newLockoutManager(t)
	token, err := m.GenerateMFAPendingToken("admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.ValidateMFAPendingToken(t.Context(), token); err != nil {
		t.Fatalf("fresh token: %v", err)
	}
	m.RevokeMFAPendingToken(token)
	if _, err = m.ValidateMFAPendingToken(t.Context(), token); !errors.Is(err, auth.ErrMFATokenInvalid) {
		t.Fatalf("revoked token: got %v, want ErrMFATokenInvalid", err)
	}
}
