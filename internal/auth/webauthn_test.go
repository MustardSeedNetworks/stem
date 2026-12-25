// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

func TestPasskeyAccount_OpaqueHandle(t *testing.T) {
	mgr := mustNewManagerForTOTPTest(t)
	account := mgr.PasskeyAccount()
	handle := account.WebAuthnID()
	if len(handle) != 32 {
		t.Fatalf("user handle is %d bytes, want 32", len(handle))
	}
	if bytes.Contains(handle, []byte(account.WebAuthnName())) {
		t.Error("user handle must not carry the username")
	}
	if !bytes.Equal(mgr.PasskeyAccount().WebAuthnID(), handle) {
		t.Error("user handle must be stable for the manager's lifetime")
	}
	if bytes.Equal(mustNewManagerForTOTPTest(t).PasskeyAccount().WebAuthnID(), handle) {
		t.Error("each manager must draw its own random handle")
	}
}

func TestPasskeys_AddUseRenameRemove(t *testing.T) {
	mgr := mustNewManagerForTOTPTest(t)
	if mgr.HasWebAuthnCredentials() {
		t.Fatal("expected no credentials on a fresh manager")
	}
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}})
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{2}, PublicKey: []byte{9}})
	if err := mgr.AddPasskey(
		mgr.Epoch(mgr.GetUsername()), "Again",
		webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}},
	); !errors.Is(
		err,
		credstore.ErrInvalid,
	) {
		t.Fatalf("AddPasskey(duplicate) = %v, want credstore.ErrInvalid", err)
	}
	if err := mgr.AddPasskey(
		mgr.Epoch(mgr.GetUsername()), "",
		webauthn.Credential{ID: []byte{3}, PublicKey: []byte{9}},
	); !errors.Is(
		err,
		credstore.ErrInvalid,
	) {
		t.Fatalf("AddPasskey(empty name) = %v, want credstore.ErrInvalid", err)
	}
	usePasskey(t, mgr, webauthn.Credential{
		ID: []byte{1}, PublicKey: []byte{9}, Authenticator: webauthn.Authenticator{SignCount: 7},
	})
	if got := mgr.WebAuthnCredentialCount(); got != 2 {
		t.Fatalf("WebAuthnCredentialCount() = %d, want 2", got)
	}
	if stored := mgr.PasskeyAccount().WebAuthnCredentials(); stored[0].Authenticator.SignCount != 7 {
		t.Errorf("sign count = %d, want the used record's 7", stored[0].Authenticator.SignCount)
	}

	passkeys, err := mgr.Passkeys()
	if err != nil {
		t.Fatal(err)
	}
	first := passkeys[0].ID()
	if passkeys[0].LastUsedAt.IsZero() || !passkeys[1].LastUsedAt.IsZero() {
		t.Errorf(
			"last use = %v / %v, want only the used passkey stamped",
			passkeys[0].LastUsedAt,
			passkeys[1].LastUsedAt,
		)
	}
	if err = mgr.RenamePasskey(mgr.Epoch(mgr.GetUsername()), first, "Laptop"); err != nil {
		t.Fatalf("RenamePasskey: %v", err)
	}
	if err = mgr.RenamePasskey(
		mgr.Epoch(mgr.GetUsername()),
		"unknown",
		"Laptop",
	); !errors.Is(
		err,
		credstore.ErrPasskeyUnknown,
	) {
		t.Fatalf("RenamePasskey(unknown) = %v, want ErrPasskeyUnknown", err)
	}
	if err = mgr.RemovePasskey(mgr.Epoch(mgr.GetUsername()), first); err != nil {
		t.Fatalf("RemovePasskey: %v", err)
	}
	if err = mgr.RemovePasskey(mgr.Epoch(mgr.GetUsername()), first); !errors.Is(err, credstore.ErrPasskeyUnknown) {
		t.Fatalf("RemovePasskey(again) = %v, want ErrPasskeyUnknown", err)
	}
	if passkeys, err = mgr.Passkeys(); err != nil || len(passkeys) != 1 || passkeys[0].Name != "Key 2" {
		t.Fatalf("passkeys after removal = %+v, %v; want only Key 2", passkeys, err)
	}
	if got := mgr.WebAuthnCredentialCount(); got != 1 {
		t.Errorf("working copy holds %d passkeys after removal, want 1", got)
	}
}

func TestResolvePasskey(t *testing.T) {
	mgr := mustNewManagerForTOTPTest(t)
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}})
	handle := mgr.PasskeyAccount().WebAuthnID()

	tests := []struct {
		name   string
		rawID  []byte
		handle []byte
		ok     bool
	}{
		{"own credential and handle", []byte{1}, handle, true},
		{"unknown credential", []byte{2}, handle, false},
		{"foreign handle", []byte{1}, bytes.Repeat([]byte{7}, len(handle)), false},
		{"no handle", []byte{1}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, err := mgr.ResolvePasskey(tt.rawID, tt.handle)
			if !tt.ok {
				if !errors.Is(err, auth.ErrPasskeyUnknown) {
					t.Fatalf("ResolvePasskey() error = %v, want ErrPasskeyUnknown", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolvePasskey() error = %v", err)
			}
			if !bytes.Equal(user.WebAuthnID(), handle) || len(user.WebAuthnCredentials()) != 1 {
				t.Errorf("resolved %x with %d credentials", user.WebAuthnID(), len(user.WebAuthnCredentials()))
			}
		})
	}
}
