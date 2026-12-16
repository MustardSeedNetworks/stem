// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

// firstRunPassword clears the layered password policy (length, zxcvbn).
const firstRunPassword = "kettle-orbit-granite-velvet-42"

// unconfiguredEnv is a fresh install (#1282): nothing in the data directory.
func unconfiguredEnv(t *testing.T) string {
	t.Helper()
	dataDir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dataDir)
	return dataDir
}

func newFirstRunServer(t *testing.T) *api.Server {
	t.Helper()
	s, err := api.NewServer(api.ListenAddr{Port: 8444}, ifapproval.Own(filepath.Join(t.TempDir(), ifapproval.FileName)))
	if err != nil {
		t.Fatalf("NewServer() on a fresh install: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	return s
}

func serve(s *api.Server, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func loginStatus(s *api.Server, username, password string) int {
	return serve(s, http.MethodPost, "/api/v1/auth/login",
		fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)).Code
}

func setupStatus(t *testing.T, s *api.Server) api.SetupStatusResponse {
	t.Helper()
	w := serve(s, http.MethodGet, "/api/v1/setup/status", "")
	if w.Code != http.StatusOK {
		t.Fatalf("setup status = %d: %s", w.Code, w.Body.String())
	}
	var resp api.SetupStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode setup status: %v", err)
	}
	return resp
}

func recoveryStatus(t *testing.T, s *api.Server) api.RecoveryStatusResponse {
	t.Helper()
	w := serve(s, http.MethodGet, "/api/v1/recovery/status", "")
	if w.Code != http.StatusOK {
		t.Fatalf("recovery status = %d: %s", w.Code, w.Body.String())
	}
	var resp api.RecoveryStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode recovery status: %v", err)
	}
	return resp
}

// readSetupToken reads the token the way an operator does: from the file
// setup/status names.
func readSetupToken(t *testing.T, s *api.Server) string {
	t.Helper()
	step := setupStatus(t, s).SetupCodeStep
	if step == nil {
		t.Fatal("setup status names no setup code step")
	}
	data, err := os.ReadFile(step.File)
	if err != nil {
		t.Fatalf("read setup token: %v", err)
	}
	return strings.TrimSpace(string(data))
}

func completeSetup(t *testing.T, s *api.Server) {
	t.Helper()
	body, err := json.Marshal(api.SetupCompleteRequest{
		Username: auth.FirstRunUsername, Password: firstRunPassword, SetupToken: readSetupToken(t, s),
	})
	if err != nil {
		t.Fatalf("encode setup request: %v", err)
	}
	w := serve(s, http.MethodPost, "/api/v1/setup/complete", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("setup complete = %d: %s", w.Code, w.Body.String())
	}
}

// TestFirstRunSetupSurvivesRestart is #1282's contract: a daemon with no
// credentials anywhere starts, serves the setup page, refuses every login
// until an operator claims it, and the claimed credential is still the one
// that works after a restart.
func TestFirstRunSetupSurvivesRestart(t *testing.T) {
	dataDir := unconfiguredEnv(t)
	first := newFirstRunServer(t)

	status := setupStatus(t, first)
	if !status.NeedsSetup {
		t.Fatal("fresh install: needsSetup = false, want true")
	}
	if status.Username != auth.FirstRunUsername {
		t.Errorf("fresh install: username = %q, want %q", status.Username, auth.FirstRunUsername)
	}
	if code := loginStatus(first, auth.FirstRunUsername, firstRunPassword); code != http.StatusUnauthorized {
		t.Fatalf("login before setup = %d, want 401: an unclaimed daemon has no usable credential", code)
	}

	completeSetup(t, first)

	for _, name := range []string{"credentials.sealed", "credential.key"} {
		info, err := os.Stat(filepath.Join(dataDir, "auth", name))
		if err != nil {
			t.Fatalf("credential store after setup: %v", err)
		}
		if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != 0o600 {
			t.Errorf("%s mode = %o, want 600", name, mode)
		}
	}
	if code := loginStatus(first, auth.FirstRunUsername, firstRunPassword); code != http.StatusOK {
		t.Fatalf("login after setup = %d, want 200", code)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "setup", "setup-code")); !os.IsNotExist(statErr) {
		t.Errorf("setup token file after setup: stat err = %v, want not-exist", statErr)
	}
	_ = first.Shutdown()

	restarted := newFirstRunServer(t)
	if setupStatus(t, restarted).NeedsSetup {
		t.Fatal("after restart: needsSetup = true, the completed setup was lost")
	}
	if code := loginStatus(restarted, auth.FirstRunUsername, firstRunPassword); code != http.StatusOK {
		t.Fatalf("login after restart = %d, want 200", code)
	}
	wrong := loginStatus(restarted, auth.FirstRunUsername, "wrong-"+firstRunPassword)
	if wrong != http.StatusUnauthorized {
		t.Fatalf("wrong password after restart = %d, want 401", wrong)
	}
	body, err := json.Marshal(
		api.SetupCompleteRequest{Username: auth.FirstRunUsername, Password: "a-second-claim-" + firstRunPassword},
	)
	if err != nil {
		t.Fatalf("encode setup request: %v", err)
	}
	if w := serve(restarted, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusConflict {
		t.Fatalf("second setup after restart = %d, want 409", w.Code)
	}
}

// TestSetupTokenNeverServed: setup/status answers any network peer, so it
// names the token file and never carries the token. Only a caller that can
// read the file completes setup.
func TestSetupTokenNeverServed(t *testing.T) {
	dataDir := unconfiguredEnv(t)
	s := newFirstRunServer(t)

	// The setup code's directory is canonicalised, so compare against the
	// resolved data directory (macOS's /var is a link to /private/var).
	resolved, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(resolved, "setup", "setup-code")
	info, err := os.Stat(tokenFile)
	if err != nil {
		t.Fatalf("a fresh install wrote no setup token file: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("setup token file mode = %o, want 600", mode)
	}
	token := readSetupToken(t, s)

	for range 2 {
		w := serve(s, http.MethodGet, "/api/v1/setup/status", "")
		if strings.Contains(w.Body.String(), token) {
			t.Fatalf("setup status leaks the setup token: %s", w.Body.String())
		}
		var fields map[string]any
		if decodeErr := json.Unmarshal(w.Body.Bytes(), &fields); decodeErr != nil {
			t.Fatalf("decode setup status: %v", decodeErr)
		}
		if _, ok := fields["setupToken"]; ok {
			t.Fatalf("setup status has a setupToken field: %s", w.Body.String())
		}
		if got, want := setupStatus(t, s).SetupCodeStep, securedir.ReadStep(tokenFile); !reflect.DeepEqual(got, &want) {
			t.Errorf("setupCodeStep = %+v, want %+v", got, want)
		}
	}

	for _, guess := range []string{"", "not-the-token"} {
		guessBody, encodeErr := json.Marshal(api.SetupCompleteRequest{
			Username: auth.FirstRunUsername, Password: firstRunPassword, SetupToken: guess,
		})
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		if w := serve(s, http.MethodPost, "/api/v1/setup/complete", string(guessBody)); w.Code != http.StatusForbidden {
			t.Fatalf("setup with token %q = %d, want 403", guess, w.Code)
		}
	}
	if !setupStatus(t, s).NeedsSetup {
		t.Fatal("a refused setup claimed the daemon")
	}

	// A password the policy rejects does not burn the token.
	body, err := json.Marshal(
		api.SetupCompleteRequest{Username: auth.FirstRunUsername, Password: "short", SetupToken: token},
	)
	if err != nil {
		t.Fatal(err)
	}
	if w := serve(s, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code == http.StatusOK {
		t.Fatal("setup accepted a password the policy rejects")
	}
	completeSetup(t, s)
}

// TestRecoveredPasswordSurvivesRestart: a password reset through the
// recovery flow is written to the same store, so a restart does not revert
// to the forgotten one.
func TestRecoveredPasswordSurvivesRestart(t *testing.T) {
	dataDir := unconfiguredEnv(t)
	first := newFirstRunServer(t)
	completeSetup(t, first)

	// The daemon names files under the resolved data directory (macOS's /var
	// is a link to /private/var).
	resolved, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	trigger := recoveryStatus(t, first).TriggerStep
	if trigger == nil || *trigger != securedir.CreateStep(filepath.Join(resolved, "recovery", "recover")) {
		t.Fatalf("triggerStep = %+v, want the create step for the recovery trigger", trigger)
	}
	if err = os.WriteFile(trigger.File, nil, 0o600); err != nil {
		t.Fatalf("create recovery trigger: %v", err)
	}
	tokenStep := recoveryStatus(t, first).TokenStep
	if tokenStep == nil || *tokenStep != securedir.ReadStep(filepath.Join(resolved, "recovery", "recovery-token")) {
		t.Fatalf("tokenStep = %+v, want the read step for the recovery token", tokenStep)
	}
	token, err := os.ReadFile(tokenStep.File)
	if err != nil {
		t.Fatalf("read recovery token: %v", err)
	}
	const recovered = "lantern-quartz-meadow-falcon-77"
	body, err := json.Marshal(api.RecoveryCompleteRequest{Token: strings.TrimSpace(string(token)), Password: recovered})
	if err != nil {
		t.Fatalf("encode recovery request: %v", err)
	}
	if w := serve(first, http.MethodPost, "/api/v1/recovery/complete", string(body)); w.Code != http.StatusOK {
		t.Fatalf("recovery complete = %d: %s", w.Code, w.Body.String())
	}
	_ = first.Shutdown()

	restarted := newFirstRunServer(t)
	if code := loginStatus(restarted, auth.FirstRunUsername, recovered); code != http.StatusOK {
		t.Fatalf("recovered password after restart = %d, want 200", code)
	}
	if code := loginStatus(restarted, auth.FirstRunUsername, firstRunPassword); code != http.StatusUnauthorized {
		t.Fatalf("forgotten password after restart = %d, want 401", code)
	}
}

// TestCredentialSourceRefusals covers the starts that must fail rather than
// fall back to an unclaimed daemon anyone on the network could take.
func TestCredentialSourceRefusals(t *testing.T) {
	// claimedThenBroken claims a daemon through setup and stops it, so the
	// store holds an account that the test then damages.
	claimedThenBroken := func(t *testing.T) string {
		t.Helper()
		dataDir := unconfiguredEnv(t)
		first := newFirstRunServer(t)
		completeSetup(t, first)
		_ = first.Shutdown()
		return filepath.Join(dataDir, "auth")
	}

	t.Run("damaged store", func(t *testing.T) {
		storeDir := claimedThenBroken(t)
		if err := os.WriteFile(
			filepath.Join(storeDir, "credentials.sealed"),
			[]byte("{not sealed"),
			0o600,
		); err != nil {
			t.Fatalf("write damaged store: %v", err)
		}
		if _, err := api.NewServer(
			api.ListenAddr{Port: 8444},
			ifapproval.Own(filepath.Join(t.TempDir(), ifapproval.FileName)),
		); err == nil {
			t.Fatal("NewServer() over a damaged credential store succeeded; want a refusal, not first-run setup")
		}
	})

	t.Run("store without its key", func(t *testing.T) {
		storeDir := claimedThenBroken(t)
		if err := os.Remove(filepath.Join(storeDir, "credential.key")); err != nil {
			t.Fatalf("remove the key: %v", err)
		}
		if _, err := api.NewServer(
			api.ListenAddr{Port: 8444},
			ifapproval.Own(filepath.Join(t.TempDir(), ifapproval.FileName)),
		); err == nil {
			t.Fatal("NewServer() over a store with no key succeeded; want a refusal, not first-run setup")
		}
	})
}

// TestEnvironmentCredentialsAreNotRead: the environment-password bootstrap is
// gone. A fresh install with STEM_AUTH_USERNAME / STEM_AUTH_PASSWORD set still
// comes up unclaimed, and those credentials do not log in.
func TestEnvironmentCredentialsAreNotRead(t *testing.T) {
	unconfiguredEnv(t)
	t.Setenv("STEM_AUTH_USERNAME", "envuser")
	t.Setenv("STEM_AUTH_PASSWORD", "envpass-"+firstRunPassword)
	s := newFirstRunServer(t)
	if !setupStatus(t, s).NeedsSetup {
		t.Fatal("a fresh install was claimed from the environment")
	}
	if code := loginStatus(s, "envuser", "envpass-"+firstRunPassword); code != http.StatusUnauthorized {
		t.Fatalf("environment credential login = %d, want 401", code)
	}
}

// The operator names the administrator at setup. The chosen name signs in,
// the default does not, and the name survives a restart. A refused name is a
// 400 that leaves the setup code valid; it is checked after the code, so a
// caller without the code learns nothing about it.
func TestFirstRunSetupChoosesUsername(t *testing.T) {
	unconfiguredEnv(t)
	first := newFirstRunServer(t)
	token := readSetupToken(t, first)

	for _, bad := range []string{"", "net ops"} {
		body, err := json.Marshal(
			api.SetupCompleteRequest{Username: bad, Password: firstRunPassword, SetupToken: token},
		)
		if err != nil {
			t.Fatal(err)
		}
		if w := serve(first, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusBadRequest {
			t.Fatalf("setup as %q = %d, want 400: %s", bad, w.Code, w.Body.String())
		}
	}

	body, err := json.Marshal(
		api.SetupCompleteRequest{Username: "netops", Password: firstRunPassword, SetupToken: token},
	)
	if err != nil {
		t.Fatal(err)
	}
	if w := serve(first, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusOK {
		t.Fatalf("setup as netops with the same code = %d: %s", w.Code, w.Body.String())
	}
	if code := loginStatus(first, "netops", firstRunPassword); code != http.StatusOK {
		t.Fatalf("login as the chosen name = %d, want 200", code)
	}
	_ = first.Shutdown()

	// A restarted daemon has fresh rate limits, so the default name's refusal
	// is a 401 and not the limiter's 429.
	restarted := newFirstRunServer(t)
	if got := setupStatus(t, restarted).Username; got != "netops" {
		t.Errorf("after restart: username = %q, want netops", got)
	}
	if code := loginStatus(restarted, auth.FirstRunUsername, firstRunPassword); code != http.StatusUnauthorized {
		t.Fatalf("login as the default name = %d, want 401", code)
	}
}
