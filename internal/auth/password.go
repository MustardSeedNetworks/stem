// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"context"
	"fmt"

	"github.com/MustardSeedNetworks/foundation/pkg/passwordpolicy"
)

// CheckNewPassword applies the fleet password policy (foundation's
// passwordpolicy) to a password about to be stored for username. Stem's part
// is the context: the words an attacker would try first, and the breach
// lookup, which is passed only when the operator opted in with
// STEM_ENABLE_HIBP=1, so by default the check makes no network request.
func CheckNewPassword(ctx context.Context, candidate, username string) (passwordpolicy.Result, error) {
	policy := passwordpolicy.Context{
		UserInputs: []string{username, "stem", "thestem"},
		Breach:     nil,
	}
	if HIBPEnabled() {
		policy.Breach = NewHIBPChecker()
	}
	res, err := passwordpolicy.Check(ctx, candidate, policy)
	if err != nil {
		return res, fmt.Errorf("password policy: %w", err)
	}
	return res, nil
}

// GetPasswordHash returns the current password hash (for config saving).
func (m *Manager) GetPasswordHash() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return string(m.passwordHash)
}

// GetUsername returns the configured username.
func (m *Manager) GetUsername() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.username
}
