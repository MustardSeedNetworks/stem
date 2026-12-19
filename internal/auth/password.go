// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"context"
	"fmt"
	"os"

	"github.com/MustardSeedNetworks/roots/pkg/passwordpolicy"
)

const (
	// hibpEnableEnv is the operator opt-in. The check is offline unless it
	// is exactly "1", because the product makes no outbound call that an
	// operator has not enabled.
	hibpEnableEnv = "STEM_ENABLE_HIBP"
	// hibpUserAgent identifies this client to HIBP per their TOS.
	hibpUserAgent = "stem/security-check"
)

// HIBPEnabled reports whether the operator has opted in to HIBP breach
// checks via [hibpEnableEnv]. Any other value, including unset, keeps the
// check offline.
func HIBPEnabled() bool {
	return os.Getenv(hibpEnableEnv) == "1"
}

// CheckNewPassword applies the fleet password policy (roots'
// passwordpolicy) to a password about to be stored for username. Stem's part
// is the context: the words an attacker would try first, and the breach
// lookup, which is passed only when the operator opted in with
// STEM_ENABLE_HIBP=1, so by default the check makes no network request. Even
// then the lookup waits for setupComplete: the first administrator password
// gets the local checks only, since nothing calls out before setup.
func CheckNewPassword(
	ctx context.Context, candidate, username string, setupComplete func() (bool, error),
) (passwordpolicy.Result, error) {
	policy := passwordpolicy.Context{
		UserInputs: []string{username, "stem", "thestem"},
		Breach:     nil,
	}
	if HIBPEnabled() {
		hibp, err := passwordpolicy.NewHIBP(hibpUserAgent, setupComplete)
		if err != nil {
			return passwordpolicy.Result{}, fmt.Errorf("password policy: %w", err)
		}
		policy.Breach = hibp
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
