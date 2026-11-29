// Package auth provides JWT authentication helpers.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/credstore"
	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
	"github.com/MustardSeedNetworks/foundation/pkg/password"
	"github.com/MustardSeedNetworks/foundation/pkg/totp"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/golang-jwt/jwt/v5"
)

var (
	// ErrInvalidToken signals the JWT could not be parsed.
	ErrInvalidToken = errors.New("invalid token")
	// ErrTokenExpired indicates the token expired.
	ErrTokenExpired = errors.New("token expired")
	// ErrTokenRevoked indicates the token has been revoked/logged out.
	ErrTokenRevoked = errors.New("token has been revoked")

	// ErrWrongTokenType reports a token presented where its kind is not
	// accepted — a refresh token used to authenticate an API request, or an
	// access token offered for exchange. The kinds have deliberately
	// different lifetimes; accepting one for the other collapses that.
	ErrWrongTokenType = errors.New("token is not valid for this use")
	// ErrMissingCredentials indicates a credential given with one half missing.
	ErrMissingCredentials = errors.New(
		"incomplete credentials: set both STEM_AUTH_USERNAME and STEM_AUTH_PASSWORD, " +
			"or neither to set the password through first-run setup in the web UI",
	)
	// ErrPasswordHashFailed indicates the password hash routine failed.
	ErrPasswordHashFailed = errors.New("failed to hash password")
	// ErrSecretGenerationFailed indicates random bytes could not be generated.
	ErrSecretGenerationFailed = errors.New("failed to generate JWT secret")
)

const (
	// AccessTokenDuration is the default lifetime for access tokens (15 minutes).
	AccessTokenDuration = 15 * time.Minute
	// RefreshTokenDuration is the lifetime for refresh tokens (7 days).
	RefreshTokenDuration = 7 * 24 * time.Hour

	jwtSecretLength = 32
	tokenIDLength   = 16

	// defaultIssuer is the JWT issuer string. Used by the access-token
	// generator and the Wave-3 mfa_pending token generator alike.
	defaultIssuer = "The Stem"

	// FirstRunUsername is the administrator an unconfigured daemon offers
	// for claiming through first-run setup (#1282).
	FirstRunUsername = "admin"
)

// Claims represents the custom portion of the JWT payload.
type Claims struct {
	jwt.RegisteredClaims

	Username  string `json:"username"`
	TokenType string `json:"token_type"`
	// Epoch is the credential store's account epoch when the token was
	// issued. Recovery bumps the stored epoch, so every token issued before
	// it is refused, across restarts too.
	Epoch uint64 `json:"epoch"`
}

// Token kinds. Each has its own lifetime and its own valid use, and
// validateTokenOfType is what keeps them from being swapped (#1169).
// TokenTypeCLI is declared in clitoken.go with the credential it names.
const (
	// TokenTypeAccess authenticates API requests for a browser session.
	TokenTypeAccess = "access"

	// TokenTypeRefresh may only be exchanged for a fresh access token.
	TokenTypeRefresh = "refresh"
)

// Manager issues and validates JWT tokens.
type Manager struct {
	mu             sync.RWMutex
	jwtSecret      []byte
	sessionTimeout time.Duration
	username       string
	passwordHash   []byte
	issuer         string
	blacklist      *TokenBlacklist
	randReader     io.Reader
	// passkeyHandle is the account's opaque WebAuthn user handle, passkeys
	// its complete credential records, and totpEnabled whether a TOTP secret
	// is stored. store holds them and the password hash durably (store.go);
	// these fields are the working copy.
	passkeyHandle []byte
	passkeys      []webauthn.Credential
	totpEnabled   bool
	epoch         uint64
	store         *credstore.Store
	// commitMu orders changes to the store and the refresh of the working
	// copy that follows each one.
	commitMu sync.Mutex
	// totp enrols and checks the second factor against the store, through
	// the Manager so the working copy follows every change (totp.go).
	totp *totp.Authenticator
	// guard is the account lockout and the cap on concurrent password
	// hashes, in front of every password and second-factor check.
	guard *lockout.Guard
}

// NewManager creates an auth manager for a credential given in plain text,
// as STEM_AUTH_USERNAME / STEM_AUTH_PASSWORD supply it.
// Returns ErrMissingCredentials if username or password is empty.
func NewManager(jwtSecret string, sessionTimeout time.Duration, username, plaintext string) (*Manager, error) {
	// Require explicit credentials - no defaults allowed.
	if username == "" || plaintext == "" {
		return nil, ErrMissingCredentials
	}

	hash, err := password.Hash(plaintext)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPasswordHashFailed, err)
	}
	return NewManagerFromHash(jwtSecret, sessionTimeout, username, hash)
}

// NewManagerFromHash creates an auth manager for an already-hashed
// credential. An empty passwordHash is an unclaimed daemon: every login is
// refused, since [password.Verify] accepts no empty record, until first-run
// setup stores a credential through [Manager.SetCredential].
func NewManagerFromHash(
	jwtSecret string,
	sessionTimeout time.Duration,
	username, passwordHash string,
) (*Manager, error) {
	secret := jwtSecret
	if secret == "" {
		var err error
		secret, err = GenerateJWTSecret()
		if err != nil {
			return nil, err
		}
	}

	if sessionTimeout <= 0 {
		sessionTimeout = AccessTokenDuration
	}

	guard, err := lockout.New(lockoutConfig())
	if err != nil {
		return nil, fmt.Errorf("login guard: %w", err)
	}

	m := &Manager{
		mu:             sync.RWMutex{},
		jwtSecret:      []byte(secret),
		sessionTimeout: sessionTimeout,
		username:       username,
		passwordHash:   []byte(passwordHash),
		issuer:         defaultIssuer,
		blacklist:      NewTokenBlacklist(),
		randReader:     rand.Reader,
		passkeyHandle:  newPasskeyHandle(),
		passkeys:       nil,
		totpEnabled:    false,
		epoch:          0,
		store:          nil,
		commitMu:       sync.Mutex{},
		totp:           nil,
		guard:          guard,
	}
	m.totp = totp.New(managerStore{m}, DefaultTOTPIssuer, nil)
	return m, nil
}

// Stop stops the manager's background goroutines.
// Should be called when the manager is no longer needed.
func (m *Manager) Stop() {
	if m.blacklist != nil {
		m.blacklist.Stop()
	}
}

// Authenticate validates credentials and emits a signed JWT token. client
// identifies the caller the way the per-address rate limiter does.
func (m *Manager) Authenticate(ctx context.Context, client, username, plaintext string) (string, error) {
	if err := m.checkPassword(ctx, client, username, plaintext); err != nil {
		return "", err
	}
	return m.generateToken(username)
}

// checkPassword is the one password check behind every login path. It returns
// nil for a match, or one of lockout.ErrBusy, lockout.ErrLocked and
// lockout.ErrInvalidCredentials; see [lockout.Guard.CheckPassword].
func (m *Manager) checkPassword(ctx context.Context, client, username, plaintext string) error {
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

// ValidateToken parses and validates a JWT token.
// Returns ErrTokenRevoked if the token has been revoked via logout.
// ValidateToken validates a credential presented to authenticate an API
// request. Only the kinds that may do so are accepted — a browser session
// and the local CLI — so a refresh token, which lives far longer, cannot be
// replayed as an access token (#1169).
func (m *Manager) ValidateToken(ctx context.Context, tokenString string) (*Claims, error) {
	return m.validateTokenOfType(ctx, tokenString, TokenTypeAccess, TokenTypeCLI)
}

// ValidateRefreshToken validates a credential offered for exchange at the
// refresh endpoint. The mirror image of ValidateToken: only a refresh token
// qualifies, so an access or CLI token cannot mint fresh sessions forever.
func (m *Manager) ValidateRefreshToken(ctx context.Context, tokenString string) (*Claims, error) {
	return m.validateTokenOfType(ctx, tokenString, TokenTypeRefresh)
}

// validateTokenOfType verifies signature, expiry and revocation, then
// refuses any token whose kind is not in accepted. An unknown or absent
// kind matches nothing and is refused with it: the default fails closed.
func (m *Manager) validateTokenOfType(
	_ context.Context,
	tokenString string,
	accepted ...string,
) (*Claims, error) {
	claims := new(Claims)
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return m.signingKey(), nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrTokenExpired
		}
		return nil, fmt.Errorf("parse token: %w", ErrInvalidToken)
	}

	if !token.Valid {
		return nil, ErrInvalidToken
	}

	// Check if token has been revoked, one at a time by logout or all at
	// once by a recovery that moved the account epoch on.
	if claims.ID != "" && m.blacklist.IsBlacklisted(claims.ID) {
		return nil, ErrTokenRevoked
	}
	if claims.Epoch != m.currentEpoch() {
		return nil, ErrTokenRevoked
	}

	if !slices.Contains(accepted, claims.TokenType) {
		return nil, fmt.Errorf("%w: %q", ErrWrongTokenType, claims.TokenType)
	}

	return claims, nil
}

func (m *Manager) generateToken(username string) (string, error) {
	return m.generateTokenWithType(username, TokenTypeAccess, m.sessionTimeout)
}

func (m *Manager) generateTokenWithType(username, tokenType string, duration time.Duration) (string, error) {
	now := time.Now()

	// Generate unique token ID for revocation support.
	tokenID, err := m.generateTokenID()
	if err != nil {
		return "", fmt.Errorf("generate token ID: %w", err)
	}

	claims := &Claims{
		Username:  username,
		TokenType: tokenType,
		Epoch:     m.currentEpoch(),
		Audience:  jwt.ClaimStrings(nil),
		ExpiresAt: jwt.NewNumericDate(now.Add(duration)),
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Issuer:    m.issuer,
		Subject:   username,
		ID:        tokenID,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.signingKey())
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// generateTokenID creates a unique identifier for tokens.
func (m *Manager) generateTokenID() (string, error) {
	bytes := make([]byte, tokenIDLength)
	_, err := io.ReadFull(m.randReader, bytes)
	if err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func (m *Manager) signingKey() []byte {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.jwtSecret
}

func (m *Manager) currentEpoch() uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.epoch
}

// authenticator returns the TOTP authenticator. Recovery replaces it, so it
// is read under the lock.
func (m *Manager) authenticator() *totp.Authenticator {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.totp
}

// SessionDuration returns the configured token lifetime.
func (m *Manager) SessionDuration() time.Duration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessionTimeout
}

// SetRandReader sets the random reader for token ID generation.
// This is primarily useful for testing to inject error conditions.
func (m *Manager) SetRandReader(r io.Reader) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.randReader = r
}

// RevokeToken adds a token to the blacklist, invalidating it for future use.
// This is used for logout functionality.
func (m *Manager) RevokeToken(claims *Claims) {
	if claims == nil || claims.ID == "" {
		return
	}
	expiresAt := time.Now().Add(m.sessionTimeout)
	if claims.ExpiresAt != nil {
		expiresAt = claims.ExpiresAt.Time
	}
	m.blacklist.Add(claims.ID, expiresAt)
}

// GenerateRefreshToken creates a long-lived refresh token for the user.
func (m *Manager) GenerateRefreshToken(username string) (string, error) {
	return m.generateTokenWithType(username, TokenTypeRefresh, RefreshTokenDuration)
}

// RefreshAccessToken validates a refresh token and issues a new access token.
// Returns ErrInvalidToken if the token is not a valid refresh token.
func (m *Manager) RefreshAccessToken(ctx context.Context, refreshToken string) (string, error) {
	claims, err := m.ValidateRefreshToken(ctx, refreshToken)
	if err != nil {
		return "", err
	}

	return m.generateToken(claims.Username)
}

// AuthenticateWithRefresh validates credentials and returns both access and refresh tokens.
// It does not clear the failed-login count: when a second factor follows, the
// login is not complete yet, and clearing here would let a caller who knows the
// password guess codes without limit.
func (m *Manager) AuthenticateWithRefresh(
	ctx context.Context,
	client, username, plaintext string,
) (string, string, error) {
	if err := m.checkPassword(ctx, client, username, plaintext); err != nil {
		return "", "", err
	}

	accessToken, err := m.generateToken(username)
	if err != nil {
		return "", "", err
	}

	refreshToken, err := m.GenerateRefreshToken(username)
	if err != nil {
		return "", "", err
	}

	return accessToken, refreshToken, nil
}

// GenerateJWTSecret returns a new 256-bit base64url JWT secret.
func GenerateJWTSecret() (string, error) {
	return GenerateJWTSecretFrom(rand.Reader)
}

// GenerateJWTSecretFrom returns a new 256-bit base64url JWT secret using the provided reader.
// This is useful for testing to inject error conditions.
func GenerateJWTSecretFrom(r io.Reader) (string, error) {
	bytes := make([]byte, jwtSecretLength)
	read, err := io.ReadFull(r, bytes)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSecretGenerationFailed, err)
	}
	if read != jwtSecretLength {
		return "", fmt.Errorf("%w: incomplete read", ErrSecretGenerationFailed)
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}
