// SPDX-License-Identifier: BUSL-1.1

// Package apitoken keeps the API tokens an administrator created: who a
// request with one is, and what it may do. The token itself is shown once,
// when it is created. The store keeps only its SHA-256, which is enough for
// 256 random bits: there is nothing to guess, so no slow hash is needed.
package apitoken

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

const (
	// Prefix starts every API token, so one is recognised wherever it turns
	// up: in a header, in a leaked file, or in a log that must lose it.
	Prefix = "stem_pat_"

	// DirName is the store's own directory under the data directory. A backup
	// leaves it out and an update's rollback leaves it alone, so a revoked
	// token stays revoked.
	DirName = "api-tokens"

	// RelPath is the token file, slash-separated and relative to the data
	// directory.
	RelPath = DirName + "/" + fileName

	// MaxTokens bounds the store.
	MaxTokens = 50

	// MaxNameLength bounds a token's name, in characters.
	MaxNameLength = 64

	fileName     = "tokens.json"
	fileFormat   = 1
	maxFileBytes = 1 << 20

	secretBytes = 32
	idBytes     = 8
	// shownSecret is how much of the secret stays readable, to tell two
	// tokens apart. It leaves 240 unknown bits.
	shownSecret = 4

	// lastUsedStep is how often a token's last use is written down.
	lastUsedStep = 10 * time.Minute

	// MaxRunAge is how long a run token can last. One that never expired would
	// be, once leaked, a standing traffic generator.
	MaxRunAge = 365 * 24 * time.Hour
	// clockSlack forgives a client whose clock is ahead when it asks for the
	// longest a run token can last.
	clockSlack = time.Hour
)

var (
	// ErrInvalid refuses a token that was never issued or has been revoked.
	ErrInvalid = errors.New("API token is not valid")
	// ErrExpired refuses a token past its expiry.
	ErrExpired = errors.New("API token has expired")
	// ErrNotFound reports an ID no token has.
	ErrNotFound = errors.New("no such API token")
	// ErrFull refuses a token past MaxTokens.
	ErrFull = errors.New("too many API tokens")
	// ErrName refuses a name for a new token.
	ErrName = errors.New("API token name is empty, too long or not plain text")
	// ErrScope refuses a scope for a new token.
	ErrScope = errors.New("API token scope is not read or run")
	// ErrExpiry refuses an expiry for a new token.
	ErrExpiry = errors.New("API token expiry is not in the future")
	// ErrRunExpiry refuses a run token without an expiry within MaxRunAge.
	ErrRunExpiry = errors.New("API token with the run scope must expire within 365 days")
	// ErrNameTaken refuses the name of a token that is in force.
	ErrNameTaken = errors.New("API token name is in use")
	// ErrUnusable reports a token file this version cannot use. Every token is
	// refused until it is dealt with.
	ErrUnusable = errors.New("the API token file cannot be used")
)

// Scope is what a token may do.
type Scope string

const (
	// Read lets a token read results, the run history and live state.
	Read Scope = "read"
	// Run lets a token start and stop runs, and read.
	Run Scope = "run"
)

// Allows reports whether a token with scope s may do what needs required.
func (s Scope) Allows(required Scope) bool {
	switch s {
	case Run:
		return required == Run || required == Read
	case Read:
		return required == Read
	default:
		return false
	}
}

// Token describes an API token. It never carries the token itself.
type Token struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Scope Scope  `json:"scope" jsonschema:"enum=read,enum=run"`
	// Hint is the start of the token, to recognise it by.
	Hint      string    `json:"hint"`
	CreatedAt time.Time `json:"createdAt"`
	// ExpiresAt is absent for a token that does not expire.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
	// LastUsedAt is accurate to about ten minutes, and absent until first use.
	LastUsedAt time.Time `json:"lastUsedAt,omitzero"`
}

func (t Token) expired(now time.Time) bool {
	return !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt)
}

type storedToken struct {
	Token

	SHA256 string `json:"sha256"`
}

type tokenFile struct {
	Format int           `json:"format"`
	Tokens []storedToken `json:"tokens"`
}

// Store is the tokens of one data directory. It is safe for concurrent use.
type Store struct {
	dir   string
	trust securedir.Options
	now   func() time.Time

	mu       sync.Mutex
	tokens   []storedToken
	unusable error
	// useNoted is when each token's last use was noted, saved or not.
	useNoted map[string]time.Time
}

// Open reads the tokens kept under dataDir, which must be absolute. The Store
// it returns always answers: with an error it refuses every token.
func Open(dataDir string, trust securedir.Options) (*Store, error) {
	s := &Store{dir: filepath.Join(dataDir, DirName), trust: trust, now: time.Now, useNoted: map[string]time.Time{}}
	s.tokens, s.unusable = s.load()
	return s, s.unusable
}

func (s *Store) load() ([]storedToken, error) {
	dir, err := securedir.Canonical(s.dir, s.trust)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	s.dir = dir
	if err = securedir.Ensure(s.dir, s.trust); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	file, err := securedir.OpenFile(s.path(), os.O_RDONLY, s.trust)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	var content tokenFile
	if err = json.Unmarshal(data, &content); err != nil {
		return nil, fmt.Errorf("%w: %s is damaged: %w", ErrUnusable, s.path(), err)
	}
	if content.Format != fileFormat {
		return nil, fmt.Errorf("%w: %s has format %d and this version reads format %d",
			ErrUnusable, s.path(), content.Format, fileFormat)
	}
	return content.Tokens, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, fileName) }

// saveLocked replaces the file with tokens, and adopts them only once they
// are on disk: a change that would not survive a restart did not happen. The
// file is replaced in one step: securedir writes a new one beside it, flushes
// that and renames it over the old one, so a crash leaves one or the other.
func (s *Store) saveLocked(tokens []storedToken) error {
	data, err := json.Marshal(tokenFile{Format: fileFormat, Tokens: tokens})
	if err != nil {
		return fmt.Errorf("encode the API tokens: %w", err)
	}
	if err = securedir.WriteFile(s.path(), data, s.trust); err != nil {
		return fmt.Errorf("write the API tokens: %w", err)
	}
	s.tokens = tokens
	return nil
}

// Create issues a token and returns it with its description. This is the only
// time the token itself exists here. A zero expiresAt never expires, which only
// a read token may do. A name is free again once its token has expired.
func (s *Store) Create(name string, scope Scope, expiresAt time.Time) (string, Token, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength ||
		strings.ContainsFunc(name, func(r rune) bool { return r == utf8.RuneError || !unicode.IsPrint(r) }) {
		return "", Token{}, ErrName
	}
	if scope != Read && scope != Run {
		return "", Token{}, ErrScope
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if !expiresAt.IsZero() && !expiresAt.After(now) {
		return "", Token{}, ErrExpiry
	}
	if scope == Run && (expiresAt.IsZero() || expiresAt.After(now.Add(MaxRunAge+clockSlack))) {
		return "", Token{}, ErrRunExpiry
	}
	if s.unusable != nil {
		return "", Token{}, s.unusable
	}
	if slices.ContainsFunc(s.tokens, func(t storedToken) bool {
		return strings.EqualFold(t.Name, name) && !t.expired(now)
	}) {
		return "", Token{}, ErrNameTaken
	}
	if len(s.tokens) >= MaxTokens {
		return "", Token{}, ErrFull
	}
	secret, err := randomHex(secretBytes)
	if err != nil {
		return "", Token{}, err
	}
	id, err := randomHex(idBytes)
	if err != nil {
		return "", Token{}, err
	}
	plaintext := Prefix + secret
	token := Token{
		ID: id, Name: name, Scope: scope, Hint: plaintext[:len(Prefix)+shownSecret], CreatedAt: now,
	}
	if !expiresAt.IsZero() {
		token.ExpiresAt = expiresAt.UTC()
	}
	stored := append(slices.Clone(s.tokens), storedToken{Token: token, SHA256: hashOf(plaintext)})
	if err = s.saveLocked(stored); err != nil {
		return "", Token{}, err
	}
	return plaintext, token, nil
}

// Authenticate returns the token plaintext is, or [ErrInvalid], [ErrExpired]
// or [ErrUnusable].
func (s *Store) Authenticate(plaintext string) (Token, error) {
	hash := []byte(hashOf(plaintext))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable != nil {
		return Token{}, s.unusable
	}
	at := slices.IndexFunc(s.tokens, func(t storedToken) bool {
		return subtle.ConstantTimeCompare([]byte(t.SHA256), hash) == 1
	})
	if at < 0 {
		return Token{}, ErrInvalid
	}
	token := s.tokens[at].Token
	if token.expired(s.now()) {
		return Token{}, ErrExpired
	}
	return token, nil
}

// NoteUse records that the token with the given ID was used now. It writes at
// most once in ten minutes, a write that failed included: every request waits
// for the store, and one that cannot be written must not slow each of them.
func (s *Store) NoteUse(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(id)
	if at < 0 {
		return
	}
	now := s.now().UTC()
	noted := s.useNoted[id]
	if last := s.tokens[at].LastUsedAt; last.After(noted) {
		noted = last
	}
	if now.Sub(noted) < lastUsedStep {
		return
	}
	s.useNoted[id] = now
	used := slices.Clone(s.tokens)
	used[at].LastUsedAt = now
	if err := s.saveLocked(used); err != nil {
		// The token is good; only the record of its use is missing.
		logging.Warn("the last use of an API token was not saved", "tokenId", id, "error", err)
	}
}

// Left returns how long the token with the given ID will still be accepted, 0
// for one that does not expire, or why it is not: [ErrInvalid] or [ErrExpired].
func (s *Store) Left(id string) (time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.indexLocked(id)
	if at < 0 || s.unusable != nil {
		return 0, ErrInvalid
	}
	token, now := s.tokens[at], s.now()
	switch {
	case token.expired(now):
		return 0, ErrExpired
	case token.ExpiresAt.IsZero():
		return 0, nil
	default:
		return token.ExpiresAt.Sub(now), nil
	}
}

func (s *Store) indexLocked(id string) int {
	return slices.IndexFunc(s.tokens, func(t storedToken) bool { return t.ID == id })
}

// List describes every token, newest first.
func (s *Store) List() ([]Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable != nil {
		return nil, s.unusable
	}
	list := make([]Token, 0, len(s.tokens))
	for _, t := range slices.Backward(s.tokens) {
		list = append(list, t.Token)
	}
	return list, nil
}

// Revoke deletes the token with the given ID and returns what it was.
func (s *Store) Revoke(id string) (Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable != nil {
		return Token{}, s.unusable
	}
	at := s.indexLocked(id)
	if at < 0 {
		return Token{}, ErrNotFound
	}
	token := s.tokens[at].Token
	return token, s.saveLocked(slices.Delete(slices.Clone(s.tokens), at, at+1))
}

// RevokeAll deletes every token and returns how many there were. It also
// replaces a file this version cannot use, whose tokens another version might
// have accepted.
func (s *Store) RevokeAll() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := len(s.tokens)
	if count == 0 && s.unusable == nil {
		return 0, nil
	}
	if s.unusable != nil {
		if err := securedir.Ensure(s.dir, s.trust); err != nil {
			return 0, fmt.Errorf("%w: %w", ErrUnusable, err)
		}
	}
	if err := s.saveLocked(nil); err != nil {
		return 0, err
	}
	s.unusable = nil
	return count, nil
}

func hashOf(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate an API token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
