// SPDX-License-Identifier: BUSL-1.1

package apitoken_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
)

func startTime() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

func open(t *testing.T, dataDir string) (*apitoken.Store, error) {
	t.Helper()
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return apitoken.Open(dataDir, trust)
}

func mustOpen(t *testing.T, dataDir string) *apitoken.Store {
	t.Helper()
	s, err := open(t, dataDir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func create(t *testing.T, s *apitoken.Store, scope apitoken.Scope) (string, apitoken.Token) {
	t.Helper()
	plaintext, token, err := s.Create("ci", scope, time.Time{})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return plaintext, token
}

func tokenPath(dataDir string) string {
	return filepath.Join(dataDir, apitoken.DirName, "tokens.json")
}

func TestATokenIsShownOnceAndKeptAsAHash(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	plaintext, token := create(t, mustOpen(t, dir), apitoken.Read)

	secret, ok := strings.CutPrefix(plaintext, apitoken.Prefix)
	if !ok || len(secret) != 64 {
		t.Fatalf("token has %d characters after its prefix, want 64 (256 bits in hex)", len(secret))
	}
	data, err := os.ReadFile(tokenPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) || strings.Contains(string(data), secret[4:36]) {
		t.Error("the file holds the token")
	}
	if !strings.HasPrefix(plaintext, token.Hint) || len(token.Hint) != len(apitoken.Prefix)+4 {
		t.Errorf("hint %q", token.Hint)
	}
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(tokenPath(dir))
		if statErr != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("file mode %v, %v; want 0600", info.Mode(), statErr)
		}
	}
	if again, _ := create(t, mustOpen(t, dir), apitoken.Read); again == plaintext {
		t.Error("two tokens are the same")
	}
}

func TestATokenSurvivesARestartUntilItIsRevoked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	plaintext, token := create(t, mustOpen(t, dir), apitoken.Run)

	s := mustOpen(t, dir)
	got, err := s.Authenticate(plaintext)
	if err != nil || got.ID != token.ID || got.Scope != apitoken.Run {
		t.Fatalf("after a restart: %+v, %v", got, err)
	}
	if _, err = s.Revoke(token.ID); err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]*apitoken.Store{"at once": s, "after a restart": mustOpen(t, dir)} {
		if _, err = store.Authenticate(plaintext); !errors.Is(err, apitoken.ErrInvalid) {
			t.Errorf("revoked, %s: %v, want ErrInvalid", name, err)
		}
	}
	if _, err = s.Revoke(token.ID); !errors.Is(err, apitoken.ErrNotFound) {
		t.Errorf("second Revoke = %v, want ErrNotFound", err)
	}
}

func TestOnlyTheWholeTokenIsAccepted(t *testing.T) {
	t.Parallel()
	s := mustOpen(t, t.TempDir())
	plaintext, token := create(t, s, apitoken.Read)
	for _, wrong := range []string{
		"", apitoken.Prefix, token.Hint, token.ID, plaintext[:len(plaintext)-1], plaintext + "0",
		strings.TrimPrefix(plaintext, apitoken.Prefix), strings.ToUpper(plaintext),
	} {
		if _, err := s.Authenticate(wrong); !errors.Is(err, apitoken.ErrInvalid) {
			t.Errorf("a %d-character variant: %v, want ErrInvalid", len(wrong), err)
		}
	}
}

func TestExpiry(t *testing.T) {
	t.Parallel()
	s := mustOpen(t, t.TempDir())
	start := startTime()
	now := start
	s.SetClock(func() time.Time { return now })
	if _, _, err := s.Create("late", apitoken.Read, start); !errors.Is(err, apitoken.ErrExpiry) {
		t.Errorf("an expiry of now: %v, want ErrExpiry", err)
	}
	plaintext, _, err := s.Create("ci", apitoken.Read, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	now = start.Add(time.Hour - time.Nanosecond)
	if _, err = s.Authenticate(plaintext); err != nil {
		t.Errorf("just before its expiry: %v", err)
	}
	now = start.Add(time.Hour)
	if _, err = s.Authenticate(plaintext); !errors.Is(err, apitoken.ErrExpired) {
		t.Errorf("at its expiry: %v, want ErrExpired", err)
	}
}

func TestLastUseIsRecordedInSteps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := mustOpen(t, dir)
	start := startTime()
	now := start
	s.SetClock(func() time.Time { return now })
	plaintext, _ := create(t, s, apitoken.Read)
	used := func() time.Time {
		t.Helper()
		if _, err := s.Authenticate(plaintext); err != nil {
			t.Fatal(err)
		}
		list, err := mustOpen(t, dir).List()
		if err != nil {
			t.Fatal(err)
		}
		return list[0].LastUsedAt
	}
	if got := used(); !got.Equal(start) {
		t.Errorf("first use recorded as %s", got)
	}
	now = start.Add(9 * time.Minute)
	if got := used(); !got.Equal(start) {
		t.Errorf("a use nine minutes later wrote %s", got)
	}
	now = start.Add(10 * time.Minute)
	if got := used(); !got.Equal(now) {
		t.Errorf("a use ten minutes later left %s", got)
	}
}

func TestCreateRefusesWhatItCannotName(t *testing.T) {
	t.Parallel()
	s := mustOpen(t, t.TempDir())
	for _, name := range []string{"", "  ", "a\nb", "a\x1b[31m", strings.Repeat("é", 65), "\xff"} {
		if _, _, err := s.Create(name, apitoken.Read, time.Time{}); !errors.Is(err, apitoken.ErrName) {
			t.Errorf("name %q: %v, want ErrName", name, err)
		}
	}
	if _, _, err := s.Create(strings.Repeat("é", 64), apitoken.Read, time.Time{}); err != nil {
		t.Errorf("a 64-character name: %v", err)
	}
	for _, scope := range []apitoken.Scope{"", "admin", "READ", "read,run"} {
		if _, _, err := s.Create("ci", scope, time.Time{}); !errors.Is(err, apitoken.ErrScope) {
			t.Errorf("scope %q: %v, want ErrScope", scope, err)
		}
	}
}

func TestScopes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		have, need apitoken.Scope
		want       bool
	}{
		{apitoken.Read, apitoken.Read, true},
		{apitoken.Read, apitoken.Run, false},
		{apitoken.Run, apitoken.Read, true},
		{apitoken.Run, apitoken.Run, true},
		{apitoken.Run, "", false},
		{apitoken.Run, "browser", false},
		{"", apitoken.Read, false},
		{"admin", apitoken.Read, false},
	} {
		if got := tc.have.Allows(tc.need); got != tc.want {
			t.Errorf("%q.Allows(%q) = %v", tc.have, tc.need, got)
		}
	}
}

func TestTheStoreIsBounded(t *testing.T) {
	t.Parallel()
	s := mustOpen(t, t.TempDir())
	for range apitoken.MaxTokens {
		create(t, s, apitoken.Read)
	}
	if _, _, err := s.Create("one more", apitoken.Read, time.Time{}); !errors.Is(err, apitoken.ErrFull) {
		t.Errorf("token %d: %v, want ErrFull", apitoken.MaxTokens+1, err)
	}
}

// assertUnusable checks a store whose file cannot be used: openErr is what
// opening it said.
func assertUnusable(t *testing.T, s *apitoken.Store, openErr error, plaintext string) {
	t.Helper()
	if !errors.Is(openErr, apitoken.ErrUnusable) {
		t.Fatalf("Open = %v, want ErrUnusable", openErr)
	}
	if _, err := s.Authenticate(plaintext); !errors.Is(err, apitoken.ErrUnusable) {
		t.Errorf("Authenticate = %v, want ErrUnusable", err)
	}
	if _, _, err := s.Create("ci", apitoken.Read, time.Time{}); !errors.Is(err, apitoken.ErrUnusable) {
		t.Errorf("Create = %v, want ErrUnusable", err)
	}
}

// A file this version cannot read refuses everything, is not overwritten by a
// new token, and is replaced only when every token is revoked.
func TestAFileItCannotUseRefusesEveryToken(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(string) string{
		"newer format": func(s string) string { return strings.Replace(s, `"format":1`, `"format":2`, 1) },
		"no format":    func(s string) string { return strings.Replace(s, `"format":1,`, "", 1) },
		"damaged":      func(s string) string { return s[:len(s)/2] },
		"empty":        func(string) string { return "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			plaintext, _ := create(t, mustOpen(t, dir), apitoken.Run)
			original, err := os.ReadFile(tokenPath(dir))
			if err != nil {
				t.Fatal(err)
			}
			changed := change(string(original))
			if err = os.WriteFile(tokenPath(dir), []byte(changed), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := open(t, dir)
			assertUnusable(t, s, err, plaintext)
			if after, _ := os.ReadFile(tokenPath(dir)); string(after) != changed {
				t.Error("the unusable file was changed")
			}
			if _, err = s.RevokeAll(); err != nil {
				t.Fatalf("RevokeAll: %v", err)
			}
			if _, err = mustOpen(t, dir).Authenticate(plaintext); !errors.Is(err, apitoken.ErrInvalid) {
				t.Errorf("after RevokeAll: %v, want ErrInvalid", err)
			}
		})
	}
}

func TestRevokeAll(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := mustOpen(t, dir)
	first, _ := create(t, s, apitoken.Read)
	second, _ := create(t, s, apitoken.Run)
	if n, err := s.RevokeAll(); err != nil || n != 2 {
		t.Fatalf("RevokeAll = %d, %v; want 2", n, err)
	}
	for _, store := range []*apitoken.Store{s, mustOpen(t, dir)} {
		for _, token := range []string{first, second} {
			if _, err := store.Authenticate(token); !errors.Is(err, apitoken.ErrInvalid) {
				t.Errorf("Authenticate = %v, want ErrInvalid", err)
			}
		}
	}
}
