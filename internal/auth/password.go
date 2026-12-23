// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"context"
	"fmt"
	"os"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/passwordchange"
	"github.com/MustardSeedNetworks/roots/pkg/passwordpolicy"
	"github.com/MustardSeedNetworks/roots/pkg/session"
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

// productWords are the words, besides the username, that a Stem password must
// not be built from.
func productWords() []string { return []string{"stem", "thestem"} }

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
		UserInputs: append([]string{username}, productWords()...),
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

// ChangePassword replaces the signed-in administrator's password (roots
// passwordchange): the current password is checked through the sign-in guard,
// the new one through the fleet policy, every session ends and c's browser
// gets a new one, which the caller sets as its cookies. The breach lookup
// joins the policy only when the operator opted in with STEM_ENABLE_HIBP=1.
//
// beforeStore, when not nil, runs once the change is accepted and before it is
// stored; an error from it leaves the password as it is.
func (m *Manager) ChangePassword(
	ctx context.Context, client string, sessions *session.Manager, c session.Claims, current, next string,
	beforeStore func() error,
) (session.Tokens, error) {
	changer := &passwordchange.Changer{
		Guard:      m.guard,
		Store:      accountStore{m, beforeStore},
		Sessions:   sessions,
		UserInputs: productWords(),
		Breach:     nil,
	}
	if HIBPEnabled() {
		hibp, err := passwordpolicy.NewHIBP(hibpUserAgent, m.Claimed)
		if err != nil {
			return session.Tokens{}, fmt.Errorf("password policy: %w", err)
		}
		changer.Breach = hibp
	}
	return changer.Change(ctx, client, c, current, next)
}

// accountStore is the account as passwordchange sees it. Writes go through
// commit, so the working copy (and the epoch sessions are checked against)
// holds the new password before the caller's new session is opened.
type accountStore struct {
	m           *Manager
	beforeStore func() error
}

func (a accountStore) Account() (credstore.Account, error) {
	if a.m.store == nil {
		return credstore.Account{}, ErrNoCredentialStore
	}
	return a.m.store.Account()
}

func (a accountStore) Update(fn func(*credstore.Account) error) error {
	return a.m.commit(func(acct *credstore.Account) error {
		if err := fn(acct); err != nil || a.beforeStore == nil {
			return err
		}
		return a.beforeStore()
	})
}
