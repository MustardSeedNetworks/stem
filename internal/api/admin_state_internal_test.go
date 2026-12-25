// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp/totp"

	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/recovery"
	"github.com/MustardSeedNetworks/roots/pkg/session"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

const (
	adminStatePassword  = "kettle-orbit-granite-velvet-42"
	adminStateRecovered = "lantern-quartz-meadow-falcon-77"
)

func adminStateEnv(t *testing.T) string {
	t.Helper()
	dataDir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dataDir)
	SeedAdminForTest(t, "operator", adminStatePassword)
	return dataDir
}

// openAuthManager is a daemon start without the rest of the daemon: the
// manager over the credential store in dataDir.
func openAuthManager(t *testing.T, dataDir string) *auth.Manager {
	t.Helper()
	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := auth.OpenStore(paths, trust)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newAuthManager(dataDir, paths, store)
	if err != nil {
		t.Fatalf("newAuthManager: %v", err)
	}
	return m
}

func enrolFactors(t *testing.T, m *auth.Manager) string {
	t.Helper()
	enrolment, err := m.BeginTOTPEnrolment("test-session")
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(enrolment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err = m.ConfirmTOTPEnrolment("test-session", m.Epoch(m.GetUsername()), code); err != nil {
		t.Fatal(err)
	}
	if err = m.AddPasskey(
		m.Epoch(m.GetUsername()),
		"Key",
		webauthn.Credential{ID: []byte{1}, PublicKey: []byte{9}},
	); err != nil {
		t.Fatal(err)
	}
	return code
}

func serveOn(s *Server, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

// countHashes makes the server count the passwords it hashes.
func countHashes(s *Server) *atomic.Int32 {
	var n atomic.Int32
	s.hashPassword = func(plaintext string) (string, error) {
		n.Add(1)
		return password.Hash(plaintext)
	}
	return &n
}

// The account and the second factors enrolled on it survive a restart.
func TestStoredAccountSurvivesARestart(t *testing.T) {
	dataDir := adminStateEnv(t)
	code := enrolFactors(t, openAuthManager(t, dataDir))

	second := openAuthManager(t, dataDir)
	if err := second.CheckPassword(context.Background(), "192.0.2.1", "operator", adminStatePassword); err != nil {
		t.Errorf("password after restart: %v", err)
	}
	if !second.TOTPEnabled() || second.VerifyTOTPCode(code) != nil {
		t.Error("the TOTP secret was lost on restart")
	}
	if !second.HasWebAuthnCredentials() {
		t.Error("the passkey was lost on restart")
	}
}

// An old credentials.json carries no second factor and is not read: the
// install starts unclaimed, and the file goes once setup claims it.
func TestLegacyCredentialFileIsNotReadAndIsRemovedOnClaim(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dataDir)
	legacy := filepath.Join(dataDir, legacyCredentialFile)
	hash := "$argon2id$v=19$m=8192,t=1,p=1$YWJjZGVmZ2hpamtsbW5vcA$aGFzaC1zdHViLWZvci10ZXN0aW5nLW9ubHkAAAAAAA"
	if err := os.WriteFile(legacy, []byte(`{"username":"admin","passwordHash":"`+hash+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	if !s.needsInitialSetup() {
		t.Fatal("an install with an old credentials.json was claimed from the file")
	}
	issued, ok := s.setupCodes.Outstanding()
	if !ok {
		t.Fatal("an unclaimed daemon issued no setup code")
	}
	code, err := os.ReadFile(issued.Path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(
		setupcode.CompleteRequest{
			Updates:  setupcode.UpdatesOff,
			Username: setupcode.DefaultUsername,
			Password: adminStateRecovered,
			Code:     string(code),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if w := serveOn(s, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusOK {
		t.Fatalf("setup = %d: %s", w.Code, w.Body.String())
	}
	if _, statErr := os.Stat(legacy); !os.IsNotExist(statErr) {
		t.Errorf("the old credentials.json survives once the store holds an account: %v", statErr)
	}
}

// A wrong or absent setup code is refused before the password policy and the
// hash run, so an unauthenticated caller cannot make the daemon hash.
func TestSetupCodeIsCheckedBeforeTheHash(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	hashes := countHashes(s)

	for _, code := range []string{"", "not-the-code"} {
		body, _ := json.Marshal(setupcode.CompleteRequest{
			Updates:  setupcode.UpdatesOff,
			Username: setupcode.DefaultUsername, Password: adminStateRecovered, Code: code,
		})
		if w := serveOn(s, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusForbidden {
			t.Errorf("code %q: status %d, want 403", code, w.Code)
		}
	}
	if n := hashes.Load(); n != 0 {
		t.Errorf("a refused setup code ran %d password hashes", n)
	}
}

// A backup of a claimed daemon restores into an empty data directory as a
// store that opens: the sealed file and its key arrive as a pair and the
// restored directory passes the private-directory check.
func TestBackupAndRestoreCarryTheCredentialStore(t *testing.T) {
	source := adminStateEnv(t)
	code := enrolFactors(t, openAuthManager(t, source))

	var archive bytes.Buffer
	if err := support.Backup(source, &archive); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	target := t.TempDir()
	if _, err := support.Restore(&archive, target, time.Now()); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	restored := openAuthManager(t, target)
	if err := restored.CheckPassword(context.Background(), "192.0.2.1", "operator", adminStatePassword); err != nil {
		t.Errorf("password login after restore: %v", err)
	}
	if restored.VerifyTOTPCode(code) != nil || !restored.HasWebAuthnCredentials() {
		t.Error("the second factors did not survive a backup and restore")
	}
}

// openRecoveryWindow does what the operator does on the host: create the
// trigger, load the login page, read the token.
func openRecoveryWindow(t *testing.T, s *Server) string {
	t.Helper()
	if err := os.WriteFile(s.recovery.TriggerPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if w := serveOn(s, http.MethodGet, "/api/v1/recovery/status", ""); w.Code != http.StatusOK {
		t.Fatalf("recovery status = %d: %s", w.Code, w.Body.String())
	}
	token, err := os.ReadFile(filepath.Join(filepath.Dir(s.recovery.TriggerPath()), recovery.TokenName))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(token))
}

func recoveryBody(t *testing.T, token, plaintext string) string {
	t.Helper()
	body, err := json.Marshal(recovery.CompleteRequest{Token: token, Password: plaintext})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// Recovery is the owner's decision of 2026-11-28: the new password and the
// loss of both second factors land together and stay lost after a restart,
// and every session issued before it ends.
func TestRecoveryClearsSecondFactorsAndSessions(t *testing.T) {
	dataDir := adminStateEnv(t)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	enrolFactors(t, s.authManager)
	before, err := s.sessions.Start("operator")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := s.sessions.IssueLocal("operator")
	if err != nil {
		t.Fatal(err)
	}

	token := openRecoveryWindow(t, s)
	if w := serveOn(
		s,
		http.MethodPost,
		"/api/v1/recovery/complete",
		recoveryBody(t, token, adminStateRecovered),
	); w.Code != http.StatusOK {
		t.Fatalf("recovery complete = %d: %s", w.Code, w.Body.String())
	}
	if s.authManager.TOTPEnabled() || s.authManager.HasWebAuthnCredentials() {
		t.Error("second factors survive recovery in the running daemon")
	}
	if _, err = s.sessions.Refresh(before.Refresh); err == nil {
		t.Error("a refresh token issued before recovery still works")
	}
	for kind, token := range map[string]string{"access": before.Access, "cli": cli.Token} {
		if _, err = s.sessions.Authenticate(token); err == nil {
			t.Errorf("a %s token issued before recovery still works", kind)
		}
	}

	_ = s.Shutdown()

	restarted := openAuthManager(t, dataDir)
	if restarted.TOTPEnabled() || restarted.HasWebAuthnCredentials() {
		t.Error("second factors came back after a restart")
	}
	if err = restarted.CheckPassword(context.Background(), "192.0.2.1", "operator", adminStateRecovered); err != nil {
		t.Errorf("recovered password after restart: %v", err)
	}
}

// What a recovery request costs and burns: a missing or wrong token is
// refused before the policy and the hash run, and a rejected password leaves
// the token usable.
func TestRecoveryRefusals(t *testing.T) {
	adminStateEnv(t)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	hashes := countHashes(s)
	post := func(token, plaintext string) int {
		return serveOn(s, http.MethodPost, "/api/v1/recovery/complete", recoveryBody(t, token, plaintext)).Code
	}

	if code := post("guess", adminStateRecovered); code != http.StatusUnauthorized {
		t.Errorf("no recovery window: status %d, want 401", code)
	}
	token := openRecoveryWindow(t, s)
	if code := post("wrong-token", adminStateRecovered); code != http.StatusUnauthorized {
		t.Errorf("wrong token: status %d, want 401", code)
	}
	if n := hashes.Load(); n != 0 {
		t.Errorf("a missing or wrong recovery token ran %d password hashes", n)
	}
	if code := post(token, "short"); code != http.StatusBadRequest {
		t.Errorf("weak password: status %d, want 400", code)
	}
	if n := hashes.Load(); n != 0 {
		t.Errorf("a password the policy rejects was hashed %d times", n)
	}
	if code := post(token, adminStateRecovered); code != http.StatusOK {
		t.Errorf("the token did not survive a rejected password and a wrong guess: %d", code)
	}
}

// TestClaimRepublishesTheCLICredential: an unclaimed daemon has no account to
// speak for, so it publishes its URL setup-pending with no CLI credential.
// Setup must publish one, or `stem test` and `stem reflect` are refused until
// the next refresh.
func TestClaimRepublishesTheCLICredential(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dataDir)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	serveTestCertificate(t, s)
	if err = s.publishConnection("https://127.0.0.1:8444"); err != nil {
		t.Fatal(err)
	}
	unclaimed, err := daemonconn.Read(dataDir)
	if err != nil || !unclaimed.SetupPending || unclaimed.Token != "" {
		t.Fatalf("unclaimed descriptor = %+v, %v; want setup-pending with no token", unclaimed, err)
	}

	issued, ok := s.setupCodes.Outstanding()
	if !ok {
		t.Fatal("no setup code")
	}
	code, err := os.ReadFile(issued.Path)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(
		setupcode.CompleteRequest{
			Updates:  setupcode.UpdatesOff,
			Username: setupcode.DefaultUsername,
			Password: adminStateRecovered,
			Code:     string(code),
		},
	)
	if w := serveOn(s, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusOK {
		t.Fatalf("setup = %d: %s", w.Code, w.Body.String())
	}

	descriptor, err := daemonconn.Read(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := s.sessions.Authenticate(descriptor.Token)
	if err != nil || claims.Kind != session.KindLocal || descriptor.SetupPending {
		t.Errorf("the published CLI credential after setup = %+v, %v; want a live local credential", claims, err)
	}
}
