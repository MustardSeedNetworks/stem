// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/passwordpolicy"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// suffixOf returns the 35-char uppercase SHA-1 suffix for a password,
// matching what HIBP would expect us to look for.
func suffixOf(t *testing.T, password string) string {
	t.Helper()
	sum := sha1.Sum([]byte(password))
	return strings.ToUpper(hex.EncodeToString(sum[:]))[auth.HibpPrefixLen:]
}

func testChecker(url string) auth.HIBPChecker {
	return auth.HIBPChecker{Endpoint: url, Client: &http.Client{Timeout: 2 * time.Second}}
}

func TestHIBPChecker_Count(t *testing.T) {
	t.Parallel()
	const password = "P@ssw0rd-known-breach"

	tests := []struct {
		name      string
		handler   http.HandlerFunc
		endpoint  string
		wantCount int
		wantErr   error
	}{
		{
			name: "found",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("User-Agent"); got != auth.HibpUserAgent {
					t.Errorf("User-Agent = %q", got)
				}
				_, _ = fmt.Fprintf(w, "%s:42\r\nFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF:1\r\n", suffixOf(t, password))
			},
			wantCount: 42,
		},
		{
			name: "not found",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA:1\r\n")
			},
		},
		{
			name: "server error",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "boom", http.StatusServiceUnavailable)
			},
			wantErr: auth.ErrHIBPUnavailable,
		},
		{name: "unreachable", endpoint: "http://127.0.0.1:1/", wantErr: auth.ErrHIBPUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			endpoint := tt.endpoint
			if tt.handler != nil {
				srv := httptest.NewServer(tt.handler)
				t.Cleanup(srv.Close)
				endpoint = srv.URL + "/"
			}
			count, err := testChecker(endpoint).Count(t.Context(), password)
			if !errors.Is(err, tt.wantErr) || count != tt.wantCount {
				t.Errorf("Count = %d, %v; want %d, %v", count, err, tt.wantCount, tt.wantErr)
			}
		})
	}
}

// TestCheckNewPassword_OfflineByDefault verifies the policy makes no breach
// lookup unless the operator opts in: unset and every value other than "1".
// A lookup that ran would report either BreachChecked or BreachErr.
func TestCheckNewPassword_OfflineByDefault(t *testing.T) {
	for _, value := range []string{"", "0", "true", "yes", " 1"} {
		t.Setenv("STEM_ENABLE_HIBP", value)
		res, err := auth.CheckNewPassword(t.Context(), "violet-harbour-lantern-73", "admin")
		if err != nil {
			t.Fatalf("STEM_ENABLE_HIBP=%q: %v", value, err)
		}
		if res.BreachChecked || res.BreachErr != nil {
			t.Errorf("STEM_ENABLE_HIBP=%q: a breach lookup ran", value)
		}
	}
}

func TestCheckNewPassword_Policy(t *testing.T) {
	t.Setenv("STEM_ENABLE_HIBP", "")
	tests := []struct {
		name     string
		password string
		wantErr  error
	}{
		{name: "strong passphrase", password: "violet-harbour-lantern-73"},
		{name: "too short", password: "Sh0rt!pw", wantErr: passwordpolicy.ErrTooShort},
		{name: "too long", password: strings.Repeat("x", 1025), wantErr: passwordpolicy.ErrTooLong},
		{name: "long but guessable", password: "passwordpassword", wantErr: passwordpolicy.ErrTooWeak},
		{name: "built from the product name", password: "stemstemstem1", wantErr: passwordpolicy.ErrTooWeak},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := auth.CheckNewPassword(t.Context(), tt.password, "admin")
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("CheckNewPassword(%q) = %v, want %v", tt.password, err, tt.wantErr)
			}
		})
	}
}

func TestHIBPEnabled(t *testing.T) {
	t.Setenv("STEM_ENABLE_HIBP", "")
	if auth.HIBPEnabled() {
		t.Error("HIBP must be disabled when unset")
	}
	t.Setenv("STEM_ENABLE_HIBP", "1")
	if !auth.HIBPEnabled() {
		t.Error("HIBP must be enabled by STEM_ENABLE_HIBP=1")
	}
}
