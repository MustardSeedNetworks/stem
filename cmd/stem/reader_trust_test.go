// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"os/user"
	"slices"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
)

func TestTrustServiceAccountAddsItForItsStateDirectoryOnly(t *testing.T) {
	t.Parallel()
	account := func(uid string) func(string) (*user.User, error) {
		return func(name string) (*user.User, error) {
			if name != serviceAccount {
				return nil, user.UnknownUserError(name)
			}
			return &user.User{Uid: uid}, nil
		}
	}
	missing := func(name string) (*user.User, error) { return nil, user.UnknownUserError(name) }
	tests := []struct {
		name   string
		dir    string
		lookup func(string) (*user.User, error)
		want   []int
	}{
		{"credential store", "/var/lib/stem/auth", account("990"), []int{990}},
		{"the state directory itself", "/var/lib/stem", account("990"), []int{990}},
		{"a sibling with the same prefix", "/var/lib/stemx/auth", account("990"), nil},
		{"an escape through ..", "/var/lib/stem/../other/auth", account("990"), nil},
		{"a user's data directory", "/home/op/.stem/auth", account("990"), nil},
		{"a relative directory", "auth", account("990"), nil},
		{"no service account", "/var/lib/stem/auth", missing, nil},
		{"an unreadable uid", "/var/lib/stem/auth", account("S-1-5-18"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := trustServiceAccount(tt.dir, securedir.Options{}, tt.lookup).ExtraTrustedUIDs
			if !slices.Equal(got, tt.want) {
				t.Errorf("trustServiceAccount(%q) trusts %v, want %v", tt.dir, got, tt.want)
			}
		})
	}
}

// The caller's own extra UIDs survive, and its slice is not written through.
func TestTrustServiceAccountKeepsTheCallersTrust(t *testing.T) {
	t.Parallel()
	callers := make([]int, 1, 2)
	callers[0] = 7
	trust := securedir.Options{ExtraTrustedUIDs: callers, Files: []string{"f"}}
	lookup := func(string) (*user.User, error) { return &user.User{Uid: "990"}, nil }

	got := trustServiceAccount("/var/lib/stem/auth", trust, lookup)
	if !slices.Equal(got.ExtraTrustedUIDs, []int{7, 990}) || !slices.Equal(got.Files, []string{"f"}) {
		t.Fatalf("got %+v", got)
	}
	if spare := callers[:2]; spare[1] == 990 {
		t.Fatal("the caller's backing array was written through")
	}
}

func TestReaderTrustLeavesOtherDirectoriesAlone(t *testing.T) {
	t.Parallel()
	got := readerTrust(t.TempDir(), securedir.Options{})
	if len(got.ExtraTrustedUIDs) != 0 {
		t.Fatalf("a temporary directory gained trusted owners %v", got.ExtraTrustedUIDs)
	}
}
