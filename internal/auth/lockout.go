// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
)

// Stem's login limits. The mechanism is foundation's pkg/lockout; the numbers
// are stem's policy and match seed's: five consecutive failures lock the
// account for fifteen minutes. The per-client token bucket in
// internal/api/ratelimit still applies in front of this; the lockout is what
// stops a guess spread across many addresses.
//
// Password hashing is a 64 MiB Argon2id derivation, so concurrent hashes are
// capped too: two per client address, refused at once over that, and eight in
// all (512 MiB resident worst case), waiting up to two seconds for a slot.
const (
	// MaxFailedLogins is the number of consecutive failed logins that lock
	// the administrator account.
	MaxFailedLogins = 5
	// LockoutDuration is how long a locked account refuses password logins.
	LockoutDuration = 15 * time.Minute
	// MaxVerifiesPerClient is the concurrent hashes one client address may hold.
	MaxVerifiesPerClient = 2
	// MaxConcurrentVerifies is the global backstop, sized for 512 MiB worst case.
	MaxConcurrentVerifies = 8

	verifyWait = 2 * time.Second
)

// lockoutConfig is stem's policy for the login guard. Now and Verify are nil
// in production, which selects [time.Now] and [password.Verify].
func lockoutConfig() lockout.Config {
	return lockout.Config{
		MaxFailures:           MaxFailedLogins,
		LockDuration:          LockoutDuration,
		MaxVerifiesPerClient:  MaxVerifiesPerClient,
		MaxConcurrentVerifies: MaxConcurrentVerifies,
		VerifyWait:            verifyWait,
		Now:                   nil,
		Verify:                nil,
	}
}

// BeginLoginAttempt is the gate in front of a second-factor check, which the
// password check does not cover. See [lockout.Guard.BeginAttempt].
func (m *Manager) BeginLoginAttempt() (func(success bool), bool) {
	return m.guard.BeginAttempt()
}

// HashGuarded runs fn, which derives a password hash outside a login (setup,
// recovery), under the login's per-client and global hashing caps. It returns
// lockout.ErrBusy, without calling fn, when no slot is free.
func (m *Manager) HashGuarded(ctx context.Context, client string, fn func() error) error {
	if err := m.guard.Hash(ctx, client, fn); err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	return nil
}

// ResetLoginFailures clears the failure count and any lock. A completed login
// resets it, and so does a password set through setup or recovery, which
// already proved control of the host.
func (m *Manager) ResetLoginFailures() {
	m.guard.Reset()
}
