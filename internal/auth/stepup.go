// SPDX-License-Identifier: BUSL-1.1

package auth

// Step-up: a signed-in administrator re-enters the password before an action
// that changes the host rather than stem's own configuration (ADR-0013). The
// mechanism is foundation's pkg/stepup; this binds it to the account's
// password and the login guard, so a wrong password counts toward the same
// lock as a failed sign-in.

import (
	"context"
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/session"
	"github.com/MustardSeedNetworks/foundation/pkg/stepup"
)

// StepUp checks plaintext against the administrator's password for the
// browser session c and returns a single-use token for one guarded request,
// and when it stops being accepted. Refusals are stepup.ErrBrowserOnly or the
// guard's lockout.ErrInvalidCredentials, lockout.ErrLocked or
// lockout.ErrBusy. A correct password does not clear the failure count; the
// next completed sign-in does.
func (m *Manager) StepUp(
	ctx context.Context,
	client string,
	c session.Claims,
	plaintext string,
) (string, time.Time, error) {
	m.mu.RLock()
	hash := string(m.passwordHash)
	store := m.stepUps
	m.mu.RUnlock()

	token, expires, err := store.Grant(ctx, client, c, hash, plaintext)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("step-up: %w", err)
	}
	return token, expires, nil
}

// StepUps holds the outstanding grants that guarded routes redeem.
func (m *Manager) StepUps() *stepup.Store {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.stepUps
}
