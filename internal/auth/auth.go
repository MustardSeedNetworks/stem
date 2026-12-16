// Package auth is stem's administrator account: the password, the second
// factors and the login guard in front of them. Sessions, cookies and the
// local CLI credential are foundation pkg/session's; this package says who
// may open one.
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
	"github.com/MustardSeedNetworks/foundation/pkg/password"
	"github.com/MustardSeedNetworks/foundation/pkg/stepup"
	"github.com/MustardSeedNetworks/foundation/pkg/totp"
	"github.com/go-webauthn/webauthn/webauthn"
)

var (
	// ErrMissingCredentials indicates a username or password that is empty.
	ErrMissingCredentials = errors.New("both a username and a password are required")
	// ErrPasswordHashFailed indicates the password hash routine failed.
	ErrPasswordHashFailed = errors.New("failed to hash password")
)

// FirstRunUsername is the administrator an unconfigured daemon offers for
// claiming through first-run setup (#1282).
const FirstRunUsername = "admin"

// Manager holds the administrator account and checks logins against it.
type Manager struct {
	mu           sync.RWMutex
	username     string
	passwordHash []byte
	// passkeyHandle is the account's opaque WebAuthn user handle, passkeys
	// its complete credential records, and totpEnabled whether a TOTP secret
	// is stored. store holds them and the password hash durably (store.go);
	// these fields are the working copy.
	passkeyHandle []byte
	passkeys      []webauthn.Credential
	totpEnabled   bool
	// epoch is the credential store's account epoch. Sessions are bound to
	// it, so recovery or a password change ends every one opened before.
	epoch uint64
	store *credstore.Store
	// commitMu orders changes to the store and the refresh of the working
	// copy that follows each one.
	commitMu sync.Mutex
	// totp enrols and checks the second factor against the store, through
	// the Manager so the working copy follows every change (totp.go).
	totp *totp.Authenticator
	// guard is the account lockout and the cap on concurrent password
	// hashes, in front of every password and second-factor check.
	guard *lockout.Guard
	// stepUps holds the password step-up grants (stepup.go), checked
	// through guard.
	stepUps *stepup.Store
}

// NewManager creates an auth manager, with no credential store, for a
// credential given in plain text. Returns ErrMissingCredentials if username
// or password is empty.
func NewManager(username, plaintext string) (*Manager, error) {
	// Require explicit credentials - no defaults allowed.
	if username == "" || plaintext == "" {
		return nil, ErrMissingCredentials
	}

	hash, err := password.Hash(plaintext)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPasswordHashFailed, err)
	}
	return NewManagerFromHash(username, hash)
}

// NewManagerFromHash creates an auth manager for an already-hashed
// credential. An empty passwordHash is an unclaimed daemon: every login is
// refused, since [password.Verify] accepts no empty record, until first-run
// setup stores a credential through [Manager.Claim].
func NewManagerFromHash(username, passwordHash string) (*Manager, error) {
	guard, err := lockout.New(lockoutConfig())
	if err != nil {
		return nil, fmt.Errorf("login guard: %w", err)
	}

	m := &Manager{
		mu:            sync.RWMutex{},
		username:      username,
		passwordHash:  []byte(passwordHash),
		passkeyHandle: newPasskeyHandle(),
		passkeys:      nil,
		totpEnabled:   false,
		epoch:         0,
		store:         nil,
		commitMu:      sync.Mutex{},
		totp:          nil,
		guard:         guard,
		stepUps:       stepup.New(guard, nil),
	}
	m.totp = totp.New(managerStore{m}, DefaultTOTPIssuer, nil)
	return m, nil
}

// CheckPassword is the one password check behind every login path. client
// identifies the caller the way the per-address rate limiter does. It returns
// nil for a match, or one of lockout.ErrBusy, lockout.ErrLocked and
// lockout.ErrInvalidCredentials; see [lockout.Guard.CheckPassword]. It does
// not clear the failed-login count: when a second factor follows, the login
// is not complete yet, and clearing here would let a caller who knows the
// password guess codes without limit.
func (m *Manager) CheckPassword(ctx context.Context, client, username, plaintext string) error {
	m.mu.RLock()
	storedHash := string(m.passwordHash)
	m.mu.RUnlock()

	if err := m.guard.CheckPassword(ctx, client, m.IsAccount(username), storedHash, plaintext); err != nil {
		return fmt.Errorf("check password: %w", err)
	}
	return nil
}

// IsAccount reports, in constant time and ignoring case, whether username
// names the administrator account. A submitted username that does not is
// never logged: people type their password into the username field.
func (m *Manager) IsAccount(username string) bool {
	m.mu.RLock()
	stored := m.username
	m.mu.RUnlock()
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(username)), []byte(strings.ToLower(stored))) == 1
}

// Epoch is the epoch sessions for account are bound to; 0 for an unclaimed
// daemon or a name that is not the administrator account, which no session
// matches.
func (m *Manager) Epoch(account string) uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(account)), []byte(strings.ToLower(m.username))) != 1 {
		return 0
	}
	return m.epoch
}

// authenticator returns the TOTP authenticator. Recovery replaces it, so it
// is read under the lock.
func (m *Manager) authenticator() *totp.Authenticator {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.totp
}
