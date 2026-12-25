// SPDX-License-Identifier: BUSL-1.1

package auth

// The administrator account outlives the process. The Manager keeps a working
// copy of it for the login path, and every change goes to roots'
// credstore first: a password, a TOTP secret or a passkey that reached only
// memory would be gone at the next restart or upgrade, which is the defect
// this store exists to close. The copy is replaced by what the store
// committed, never by what the caller asked for.

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/totp"
)

// ErrNoCredentialStore is returned by a change to the account on a Manager
// built without a store. Only tests build one; the daemon always has a store.
var ErrNoCredentialStore = errors.New("manager has no credential store")

// NewManagerFromStore creates the daemon's auth manager over a credential
// store. An account in the store is the administrator, whatever
// unclaimedUsername says; an empty store is an unclaimed daemon, offered for
// first-run setup under unclaimedUsername.
func NewManagerFromStore(store *credstore.Store, unclaimedUsername string) (*Manager, error) {
	m, err := NewManagerFromHash(unclaimedUsername, "")
	if err != nil {
		return nil, err
	}
	m.store = store
	acct, err := store.Account()
	switch {
	case err == nil:
		m.apply(acct)
	case !errors.Is(err, credstore.ErrUnclaimed):
		return nil, fmt.Errorf("load the administrator account: %w", err)
	}
	return m, nil
}

// Claimed reports whether first-run setup is complete: the store holds the
// administrator. A Manager without a store is never claimed.
func (m *Manager) Claimed() (bool, error) {
	if m.store == nil {
		return false, ErrNoCredentialStore
	}
	claimed, err := m.store.Claimed()
	if err != nil {
		return false, fmt.Errorf("read the credential store: %w", err)
	}
	return claimed, nil
}

// commit applies change to the stored account and then refreshes the working
// copy from the committed result. commitMu keeps two changes from refreshing
// the copy out of order.
func (m *Manager) commit(change func(*credstore.Account) error) error {
	return m.commitWith(func(s *credstore.Store) error { return s.Update(change) })
}

// commitWith is commit for one of the store's own writes (Claim,
// ResetPassword).
func (m *Manager) commitWith(write func(*credstore.Store) error) error {
	if m.store == nil {
		return ErrNoCredentialStore
	}
	m.commitMu.Lock()
	defer m.commitMu.Unlock()
	if err := write(m.store); err != nil {
		return fmt.Errorf("store the administrator account: %w", err)
	}
	acct, err := m.store.Account()
	if err != nil {
		return fmt.Errorf("reload the administrator account: %w", err)
	}
	m.apply(acct)
	return nil
}

// apply replaces the working copy with a committed account. A TOTP secret that
// is staged but not yet verified lives in the authenticator, not the account,
// so a passkey sign-in during enrolment does not discard it.
func (m *Manager) apply(acct credstore.Account) {
	creds := make([]webauthn.Credential, len(acct.Passkeys))
	for i, p := range acct.Passkeys {
		creds[i] = p.Credential
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.username = acct.Username
	m.passwordHash = []byte(acct.PasswordHash)
	m.passkeyHandle = bytes.Clone(acct.UserHandle)
	m.passkeys = creds
	m.totpEnabled = acct.TOTPSecret != ""
	m.epoch = acct.Epoch
}

// ReplaceCredential stores a new password hash for the administrator, which is
// how setup claims the daemon and how recovery takes it back. Recovery passes
// recovery=true, and the TOTP secret and every passkey go in the same write:
// whoever holds the recovery token has the filesystem, and the second factors
// were enrolled by someone who may no longer hold them. The store moves the
// account epoch on, which ends every session issued before (pkg/session checks
// it on every request),
// and a TOTP enrolment staged before the recovery is discarded, so whoever
// began it cannot finish it afterwards. The failed-login count is cleared.
func (m *Manager) ReplaceCredential(passwordHash string, recovery bool) error {
	var err error
	if recovery {
		err = m.commitWith(func(s *credstore.Store) error { return s.ResetPassword(passwordHash) })
	} else {
		username := m.GetUsername()
		err = m.commit(func(a *credstore.Account) error {
			a.Username, a.PasswordHash = username, passwordHash
			return nil
		})
	}
	if err != nil {
		return err
	}
	if recovery {
		m.mu.Lock()
		m.totp = totp.New(managerStore{m}, DefaultTOTPIssuer, nil)
		m.mu.Unlock()
	}
	m.guard.Reset()
	return nil
}

// Claim stores the administrator account on an unclaimed daemon: the write
// behind first-run setup. A claimed daemon is refused with credstore.ErrClaimed,
// so of two racing setups only one wins. The failed-login count is cleared.
func (m *Manager) Claim(username, passwordHash string) error {
	if err := m.commitWith(func(s *credstore.Store) error { return s.Claim(username, passwordHash) }); err != nil {
		return err
	}
	m.guard.Reset()
	return nil
}

// AddPasskey stores a newly registered credential under name. A name the
// store refuses (empty, control characters, too long) is credstore.ErrInvalid.
// Here and in the other changes a session makes, epoch is that session's: once
// it has ended, the change is credstore.ErrSessionEnded.
func (m *Manager) AddPasskey(epoch uint64, name string, credential webauthn.Credential) error {
	return m.commitWith(func(s *credstore.Store) error {
		_, err := s.AddPasskey(epoch, name, credential, time.Now().UTC())
		return err
	})
}

// UsePasskey records a sign-in with the credential: its updated counter and
// flags, and the time it was used.
func (m *Manager) UsePasskey(credential webauthn.Credential) error {
	return m.commitWith(func(s *credstore.Store) error { return s.UsePasskey(credential, time.Now().UTC()) })
}

// Passkeys lists the account's passkeys for the account settings page.
func (m *Manager) Passkeys() ([]credstore.Passkey, error) {
	if m.store == nil {
		return nil, ErrNoCredentialStore
	}
	acct, err := m.store.Account()
	if err != nil {
		return nil, fmt.Errorf("read the administrator account: %w", err)
	}
	return acct.Passkeys, nil
}

// RenamePasskey renames the passkey whose ID is id: credstore.ErrPasskeyUnknown
// when there is none, credstore.ErrInvalid for a name it refuses.
func (m *Manager) RenamePasskey(epoch uint64, id, name string) error {
	return m.commitWith(func(s *credstore.Store) error { return s.RenamePasskey(epoch, id, name) })
}

// RemovePasskey deletes the passkey whose ID is id. The last one may go: the
// password remains a way in.
func (m *Manager) RemovePasskey(epoch uint64, id string) error {
	return m.commitWith(func(s *credstore.Store) error { return s.RemovePasskey(epoch, id) })
}
