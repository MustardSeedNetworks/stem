// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp/totp"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/session"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	fdntotp "github.com/MustardSeedNetworks/roots/pkg/totp"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const storeTestPassword = "TestPassw0rd!123"

func openStore(t *testing.T, dir string) *credstore.Store {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatalf("ProcessTrust: %v", err)
	}
	store, err := credstore.Open(dir, credstore.Options{Trust: trust})
	if err != nil {
		t.Fatalf("credstore.Open: %v", err)
	}
	return store
}

// reopenManager is a restart: a new manager over whatever the directory holds.
func reopenManager(t *testing.T, dir string) *auth.Manager {
	t.Helper()
	mgr, err := auth.NewManagerFromStore(openStore(t, dir), setupcode.DefaultUsername)
	if err != nil {
		t.Fatalf("NewManagerFromStore: %v", err)
	}
	return mgr
}

// newStoreManager builds a claimed manager over a credential store in dir.
func newStoreManager(t *testing.T, dir, username, plaintext string) *auth.Manager {
	t.Helper()
	mgr, err := auth.NewManagerFromStore(openStore(t, dir), username)
	if err != nil {
		t.Fatalf("NewManagerFromStore: %v", err)
	}
	hash, err := password.Hash(plaintext)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if err = mgr.ReplaceCredential(hash, false); err != nil {
		t.Fatalf("claim: %v", err)
	}
	return mgr
}

func addPasskey(t *testing.T, mgr *auth.Manager, credential webauthn.Credential) {
	t.Helper()
	if err := mgr.AddPasskey(
		mgr.Epoch(mgr.GetUsername()),
		"Key "+string(rune('0'+credential.ID[0])),
		credential,
	); err != nil {
		t.Fatalf("AddPasskey: %v", err)
	}
}

func usePasskey(t *testing.T, mgr *auth.Manager, credential webauthn.Credential) {
	t.Helper()
	if err := mgr.UsePasskey(credential); err != nil {
		t.Fatalf("UsePasskey: %v", err)
	}
}

func enrolTOTP(t *testing.T, mgr *auth.Manager) string {
	t.Helper()
	enrolment, err := mgr.BeginTOTPEnrolment(testSession)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(enrolment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ConfirmTOTPEnrolment(testSession, mgr.Epoch(mgr.GetUsername()), code); err != nil {
		t.Fatalf("ConfirmTOTPEnrolment: %v", err)
	}
	return code
}

func TestStore_TOTPAndPasskeysSurviveARestart(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr := newStoreManager(t, dir, "operator", storeTestPassword)
	code := enrolTOTP(t, mgr)
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}})
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{2}, PublicKey: []byte{9}})
	usePasskey(t, mgr, webauthn.Credential{
		ID: []byte{1}, PublicKey: []byte{9}, Authenticator: webauthn.Authenticator{SignCount: 7},
	})
	handle := mgr.PasskeyAccount().WebAuthnID()

	restarted := reopenManager(t, dir)

	if got := restarted.GetUsername(); got != "operator" {
		t.Errorf("username after restart = %q, want operator", got)
	}
	if err := restarted.CheckPassword(context.Background(), "192.0.2.1", "operator", storeTestPassword); err != nil {
		t.Errorf("password login after restart: %v", err)
	}
	if !restarted.TOTPEnabled() {
		t.Fatal("TOTP is off after a restart")
	}
	if err := restarted.VerifyTOTPCode(code); err != nil {
		t.Errorf("enrolled secret rejected after restart: %v", err)
	}
	if got := restarted.WebAuthnCredentialCount(); got != 2 {
		t.Fatalf("passkeys after restart = %d, want 2", got)
	}
	if !bytes.Equal(restarted.PasskeyAccount().WebAuthnID(), handle) {
		t.Error("the passkey user handle changed across a restart; stored passkeys could never match an assertion")
	}
	if _, err := restarted.ResolvePasskey([]byte{1}, handle); err != nil {
		t.Errorf("ResolvePasskey after restart: %v", err)
	}
	if got := restarted.PasskeyAccount().WebAuthnCredentials()[0].Authenticator.SignCount; got != 7 {
		t.Errorf("sign count after restart = %d, want 7: the counter is the clone defence", got)
	}
}

// Sessions are bound per account: the administrator's epoch is served for its
// name in any case, and any other name gets 0, which no session matches.
func TestStore_EpochIsPerAccount(t *testing.T) {
	t.Parallel()
	mgr := newStoreManager(t, filepath.Join(t.TempDir(), "auth"), "admin", storeTestPassword)
	epoch := mgr.Epoch("admin")
	if epoch == 0 {
		t.Fatal("Epoch(admin) = 0 for a claimed account")
	}
	for name, want := range map[string]uint64{"Admin": epoch, "operator": 0, "": 0} {
		if got := mgr.Epoch(name); got != want {
			t.Errorf("Epoch(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestStore_RecoveryClearsTheSecondFactors(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr := newStoreManager(t, dir, "admin", storeTestPassword)
	enrolTOTP(t, mgr)
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}})
	if _, err := mgr.BeginTOTPEnrolment(testSession); !errors.Is(err, fdntotp.ErrAlreadyEnrolled) {
		t.Fatalf("enrolling over an enabled factor = %v, want ErrAlreadyEnrolled", err)
	}

	recoveredHash, err := password.Hash("RecoveredPassw0rd!456")
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ReplaceCredential(recoveredHash, true); err != nil {
		t.Fatalf("recovery: %v", err)
	}

	for name, m := range map[string]*auth.Manager{"in memory": mgr, "after a restart": reopenManager(t, dir)} {
		if m.TOTPEnabled() || m.HasWebAuthnCredentials() {
			t.Errorf("%s: second factors survive recovery (totp %v, passkeys %d)",
				name, m.TOTPEnabled(), m.WebAuthnCredentialCount())
		}
		if authErr := m.CheckPassword(
			context.Background(),
			"192.0.2.1",
			"admin",
			"RecoveredPassw0rd!456",
		); authErr != nil {
			t.Errorf("%s: the recovered password does not log in: %v", name, authErr)
		}
		if authErr := m.CheckPassword(context.Background(), "192.0.2.1", "admin", storeTestPassword); authErr == nil {
			t.Errorf("%s: the old password still logs in", name)
		}
	}
}

func TestStore_SettingAPasswordKeepsTheSecondFactors(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr := newStoreManager(t, dir, "admin", storeTestPassword)
	enrolTOTP(t, mgr)
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}})
	hash, err := password.Hash("AnotherPassw0rd!789")
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ReplaceCredential(hash, false); err != nil {
		t.Fatal(err)
	}
	restarted := reopenManager(t, dir)
	if !restarted.TOTPEnabled() || restarted.WebAuthnCredentialCount() != 1 {
		t.Errorf("a password change dropped a factor (totp %v, passkeys %d)",
			restarted.TOTPEnabled(), restarted.WebAuthnCredentialCount())
	}
}

func TestStore_AStagedSecretIsNotPersisted(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr := newStoreManager(t, dir, "admin", storeTestPassword)
	enrolment, err := mgr.BeginTOTPEnrolment(testSession)
	if err != nil {
		t.Fatal(err)
	}
	// A passkey saved mid-enrolment refreshes the working copy from the store;
	// the staged secret must survive that, or the operator's code fails.
	addPasskey(t, mgr, webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}})

	restarted := reopenManager(t, dir)
	if restarted.TOTPEnabled() {
		t.Error("an unverified secret reached the store")
	}

	code, err := totp.GenerateCode(enrolment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ConfirmTOTPEnrolment(testSession, mgr.Epoch(mgr.GetUsername()), code); err != nil {
		t.Errorf("the staged secret did not survive a passkey save: %v", err)
	}
}

func TestStore_DisablingTOTPIsDurable(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr := newStoreManager(t, dir, "admin", storeTestPassword)
	enrolTOTP(t, mgr)
	if err := mgr.DisableTOTP(mgr.Epoch(mgr.GetUsername())); err != nil {
		t.Fatal(err)
	}
	if reopenManager(t, dir).TOTPEnabled() {
		t.Error("TOTP came back after a restart although it was disabled")
	}
}

func TestStore_SetupClaimsAnUnclaimedDaemonAcrossARestart(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr, err := auth.NewManagerFromStore(openStore(t, dir), setupcode.DefaultUsername)
	if err != nil {
		t.Fatal(err)
	}
	if mgr.GetPasswordHash() != "" {
		t.Fatal("a fresh store must be unclaimed")
	}
	hash, err := password.Hash(storeTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ReplaceCredential(hash, false); err != nil {
		t.Fatal(err)
	}
	restarted := reopenManager(t, dir)
	if restarted.GetPasswordHash() != hash || restarted.GetUsername() != setupcode.DefaultUsername {
		t.Errorf("claim lost across a restart: user %q, hash kept %v",
			restarted.GetUsername(), restarted.GetPasswordHash() == hash)
	}
}

func TestStore_ManagerWithoutAStoreRefusesToChangeTheAccount(t *testing.T) {
	t.Parallel()
	mgr := mustNewMemoryManager(t)
	if _, err := mgr.BeginTOTPEnrolment(testSession); !errors.Is(err, auth.ErrNoCredentialStore) {
		t.Fatalf("BeginTOTPEnrolment = %v, want ErrNoCredentialStore", err)
	}
	if mgr.TOTPEnabled() {
		t.Error("TOTP is on although it could not be stored")
	}
}

func mustNewMemoryManager(t *testing.T) *auth.Manager {
	t.Helper()
	mgr, err := auth.NewManager("admin", storeTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	return mgr
}

// TestStore_RecoveryEndsEverythingIssuedBefore: whoever held a session, the
// CLI credential or a pending sign-in, or had begun enrolling a second factor
// before recovery must not keep it. Sessions are bound to the account epoch,
// which recovery moves on durably.
func TestStore_RecoveryEndsEverythingIssuedBefore(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "auth")
	mgr, err := auth.NewManagerFromStore(openStore(t, dir), "admin")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := password.Hash(storeTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ReplaceCredential(hash, false); err != nil {
		t.Fatal(err)
	}
	sessions := newSessions(t, mgr)

	browser, err := sessions.Start("admin")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := sessions.IssueLocal("admin")
	if err != nil {
		t.Fatal(err)
	}
	pending, err := sessions.BeginSecondFactor("admin")
	if err != nil {
		t.Fatal(err)
	}
	staged, err := mgr.BeginTOTPEnrolment(testSession)
	if err != nil {
		t.Fatal(err)
	}
	before := mgr.Epoch("admin")

	recovered, err := password.Hash("RecoveredPassw0rd!456")
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ReplaceCredential(recovered, true); err != nil {
		t.Fatal(err)
	}

	assertEnded(t, sessions, browser, cli, pending)

	restarted, err := auth.NewManagerFromStore(openStore(t, dir), "")
	if err != nil {
		t.Fatal(err)
	}
	inMemory := mgr.Epoch("admin")
	if got := restarted.Epoch("admin"); got <= before || got != inMemory {
		t.Errorf("epoch after recovery = %d (in memory %d), want a durable value above %d", got, inMemory, before)
	}

	code, err := totp.GenerateCode(staged.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err = mgr.ConfirmTOTPEnrolment(
		testSession,
		mgr.Epoch(mgr.GetUsername()),
		code,
	); !errors.Is(
		err,
		fdntotp.ErrNoEnrolment,
	) {
		t.Errorf("enrolment staged before recovery confirmed after it: %v, want ErrNoEnrolment", err)
	}

	fresh, err := sessions.Start("admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sessions.Authenticate(fresh.Access); err != nil {
		t.Errorf("a session opened after recovery is refused: %v", err)
	}
}

// assertEnded checks that nothing issued before a recovery is still honoured.
func assertEnded(t *testing.T, sessions *session.Manager, browser session.Tokens, cli session.Local,
	pending session.Pending,
) {
	t.Helper()
	for kind, token := range map[string]string{"access": browser.Access, "cli": cli.Token} {
		if _, err := sessions.Authenticate(token); !errors.Is(err, session.ErrInvalidToken) {
			t.Errorf("pre-recovery %s token = %v, want ErrInvalidToken", kind, err)
		}
	}
	if _, err := sessions.Refresh(browser.Refresh); !errors.Is(err, session.ErrInvalidToken) {
		t.Errorf("pre-recovery refresh token = %v, want ErrInvalidToken", err)
	}
	if _, err := sessions.FinishSecondFactor(pending.Token, func(string) error { return nil }); !errors.Is(
		err, session.ErrInvalidToken) {
		t.Errorf("pre-recovery pending sign-in = %v, want ErrInvalidToken", err)
	}
}

// newSessions is the daemon's session manager over mgr's account epoch.
func newSessions(t *testing.T, mgr *auth.Manager) *session.Manager {
	t.Helper()
	csrfMgr := csrf.NewManager()
	t.Cleanup(csrfMgr.Stop)
	key, err := session.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := session.New(session.Config{
		Key: key, Issuer: "stem", CookiePrefix: "stem", Lifetime: 12 * time.Hour,
		Epoch: func(_ context.Context, name string) (uint64, error) { return mgr.Epoch(name), nil },
		CSRF:  csrfMgr,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sessions
}
