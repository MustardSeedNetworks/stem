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
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/recovery"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

// The whole bodies an unauthenticated caller gets once there is nothing to
// set up and before there is anything to recover.
const (
	claimedSetup      = `{"needsSetup":false}` + "\n"
	unclaimedRecovery = `{"active":false}` + "\n"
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

func setupStatus(t *testing.T, s *api.Server) setupcode.Status {
	t.Helper()
	w := serve(s, http.MethodGet, "/api/v1/setup/status", "")
	if w.Code != http.StatusOK {
		t.Fatalf("setup status = %d: %s", w.Code, w.Body.String())
	}
	var resp setupcode.Status
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode setup status: %v", err)
	}
	return resp
}

func recoveryStatus(t *testing.T, s *api.Server) recovery.Status {
	t.Helper()
	w := serve(s, http.MethodGet, "/api/v1/recovery/status", "")
	if w.Code != http.StatusOK {
		t.Fatalf("recovery status = %d: %s", w.Code, w.Body.String())
	}
	var resp recovery.Status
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
	body, err := json.Marshal(setupcode.CompleteRequest{
		Updates:  setupcode.UpdatesOff,
		Username: setupcode.DefaultUsername, Password: firstRunPassword, Code: readSetupToken(t, s),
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
	if status.DefaultUsername != setupcode.DefaultUsername {
		t.Errorf("fresh install: defaultUsername = %q, want %q", status.DefaultUsername, setupcode.DefaultUsername)
	}
	if status.ExpiresAt == nil || !status.ExpiresAt.After(time.Now()) {
		t.Errorf("fresh install: expiresAt = %v, want the outstanding code's expiry", status.ExpiresAt)
	}
	// Nothing to recover before the claim, and no step that suggests otherwise.
	if body := serve(first, http.MethodGet, "/api/v1/recovery/status", "").Body.String(); body != unclaimedRecovery {
		t.Errorf("unclaimed recovery status = %q, want exactly {\"active\":false}", body)
	}
	if code := loginStatus(first, setupcode.DefaultUsername, firstRunPassword); code != http.StatusUnauthorized {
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
	if code := loginStatus(first, setupcode.DefaultUsername, firstRunPassword); code != http.StatusOK {
		t.Fatalf("login after setup = %d, want 200", code)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "setup", "setup-code")); !os.IsNotExist(statErr) {
		t.Errorf("setup token file after setup: stat err = %v, want not-exist", statErr)
	}
	_ = first.Shutdown()

	restarted := newFirstRunServer(t)
	// A claimed daemon tells an unauthenticated caller nothing else, the
	// administrator's name included.
	if body := serve(restarted, http.MethodGet, "/api/v1/setup/status", "").Body.String(); body != claimedSetup {
		t.Fatalf("after restart: setup status = %q, want exactly {\"needsSetup\":false}", body)
	}
	if code := loginStatus(restarted, setupcode.DefaultUsername, firstRunPassword); code != http.StatusOK {
		t.Fatalf("login after restart = %d, want 200", code)
	}
	wrong := loginStatus(restarted, setupcode.DefaultUsername, "wrong-"+firstRunPassword)
	if wrong != http.StatusUnauthorized {
		t.Fatalf("wrong password after restart = %d, want 401", wrong)
	}
	body, err := json.Marshal(setupcode.CompleteRequest{
		Updates:  setupcode.UpdatesOff,
		Username: setupcode.DefaultUsername, Password: "a-second-claim-" + firstRunPassword,
	})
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

	tokenFile := filepath.Join(canonicalDataDir(t, dataDir), "setup", "setup-code")
	info, err := os.Stat(tokenFile)
	if err != nil {
		t.Fatalf("a fresh install wrote no setup token file: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("setup token file mode = %o, want 600", mode)
	}
	token := readSetupToken(t, s)

	assertStatusHidesToken(t, s, token, tokenFile)
	assertGuessesRefused(t, s, tokenFile)
	if !setupStatus(t, s).NeedsSetup {
		t.Fatal("a refused setup claimed the daemon")
	}

	// A password the policy rejects does not burn the token.
	body, err := json.Marshal(setupcode.CompleteRequest{
		Updates:  setupcode.UpdatesOff,
		Username: setupcode.DefaultUsername, Password: "short", Code: token,
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := serve(s, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code == http.StatusOK {
		t.Fatal("setup accepted a password the policy rejects")
	}
	completeSetup(t, s)
}

// canonicalDataDir is dataDir as the daemon names it in the setup code's path.
func canonicalDataDir(t *testing.T, dataDir string) string {
	t.Helper()
	// The directory is resolved (macOS's /var is a link to /private/var). Not on
	// Windows, where resolving also spells out short names such as RUNNER~1.
	if runtime.GOOS == "windows" {
		return dataDir
	}
	resolved, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func assertStatusHidesToken(t *testing.T, s *api.Server, token, tokenFile string) {
	t.Helper()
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
}

// assertGuessesRefused: a refusal names the command that reads the file.
func assertGuessesRefused(t *testing.T, s *api.Server, tokenFile string) {
	t.Helper()
	for _, guess := range []string{"", "not-the-token"} {
		guessBody, encodeErr := json.Marshal(setupcode.CompleteRequest{
			Updates:  setupcode.UpdatesOff,
			Username: setupcode.DefaultUsername, Password: firstRunPassword, Code: guess,
		})
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		w := serve(s, http.MethodPost, "/api/v1/setup/complete", string(guessBody))
		if w.Code != http.StatusForbidden {
			t.Fatalf("setup with token %q = %d, want 403", guess, w.Code)
		}
		var refusal struct {
			Hint string `json:"hint"`
		}
		if decodeErr := json.Unmarshal(w.Body.Bytes(), &refusal); decodeErr != nil {
			t.Fatalf("decode the refusal: %v", decodeErr)
		}
		if command := securedir.ReadCommand(tokenFile); !strings.Contains(refusal.Hint, command) {
			t.Errorf("hint %q does not give this host's command %q", refusal.Hint, command)
		}
	}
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
	before := recoveryStatus(t, first)
	if before.Active || before.TokenStep != nil || before.ExpiresAt != nil {
		t.Errorf("recovery status before the trigger = %+v, want inactive with no token", before)
	}
	trigger := before.TriggerStep
	if trigger == nil || *trigger != securedir.CreateStep(filepath.Join(resolved, "recovery", "recover")) {
		t.Fatalf("triggerStep = %+v, want the create step for the recovery trigger", trigger)
	}
	if err = os.WriteFile(trigger.File, nil, 0o600); err != nil {
		t.Fatalf("create recovery trigger: %v", err)
	}
	after := recoveryStatus(t, first)
	if !after.Active || after.ExpiresAt == nil || !after.ExpiresAt.After(time.Now()) {
		t.Errorf("recovery status after the trigger = %+v, want active with the token's expiry", after)
	}
	tokenStep := after.TokenStep
	if tokenStep == nil || *tokenStep != securedir.ReadStep(filepath.Join(resolved, "recovery", "recovery-token")) {
		t.Fatalf("tokenStep = %+v, want the read step for the recovery token", tokenStep)
	}
	token, err := os.ReadFile(tokenStep.File)
	if err != nil {
		t.Fatalf("read recovery token: %v", err)
	}
	const recovered = "lantern-quartz-meadow-falcon-77"
	body, err := json.Marshal(recovery.CompleteRequest{Token: strings.TrimSpace(string(token)), Password: recovered})
	if err != nil {
		t.Fatalf("encode recovery request: %v", err)
	}
	if w := serve(first, http.MethodPost, "/api/v1/recovery/complete", string(body)); w.Code != http.StatusOK {
		t.Fatalf("recovery complete = %d: %s", w.Code, w.Body.String())
	}
	_ = first.Shutdown()

	restarted := newFirstRunServer(t)
	if code := loginStatus(restarted, setupcode.DefaultUsername, recovered); code != http.StatusOK {
		t.Fatalf("recovered password after restart = %d, want 200", code)
	}
	if code := loginStatus(restarted, setupcode.DefaultUsername, firstRunPassword); code != http.StatusUnauthorized {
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

// The operator chooses updates at setup (§36), and the choice is saved with
// the claim: on is check and notify, off never calls out. A missing or
// unknown choice is a 400 on the updates field that leaves the code valid.
func TestFirstRunSetupSavesTheUpdateChoice(t *testing.T) {
	for _, tc := range []struct {
		choice setupcode.Updates
		want   update.Mode
	}{
		{choice: setupcode.UpdatesOn, want: update.ModeCheck},
		{choice: setupcode.UpdatesOff, want: update.ModeOff},
	} {
		t.Run(string(tc.choice), func(t *testing.T) {
			dataDir := unconfiguredEnv(t)
			s := newFirstRunServer(t)
			t.Cleanup(func() { _ = s.Shutdown() })
			if got := setupStatus(t, s).DefaultUpdates; got != setupcode.UpdatesOn {
				t.Fatalf("defaultUpdates = %q, want on", got)
			}
			token := readSetupToken(t, s)

			assertUpdatesChoiceRefused(t, s, dataDir, token)

			w := serve(s, http.MethodPost, "/api/v1/setup/complete", setupBody(t, tc.choice, token))
			if w.Code != http.StatusOK {
				t.Fatalf("setup with the same code = %d: %s", w.Code, w.Body.String())
			}
			settings, err := update.LoadSettings(dataDir)
			if err != nil || settings.Mode != tc.want {
				t.Fatalf("saved mode = %q (%v), want %q", settings.Mode, err, tc.want)
			}
		})
	}
}

// assertUpdatesChoiceRefused: a missing or unknown update choice is a 400 on
// the updates field that writes no settings and leaves the code valid.
func assertUpdatesChoiceRefused(t *testing.T, s *api.Server, dataDir, token string) {
	t.Helper()
	for _, bad := range []setupcode.Updates{"", "automatic"} {
		w := serve(s, http.MethodPost, "/api/v1/setup/complete", setupBody(t, bad, token))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"field":"updates"`) {
			t.Fatalf("updates %q = %d %s, want 400 on updates", bad, w.Code, w.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dataDir, update.SettingsName)); !os.IsNotExist(err) {
		t.Fatalf("a refused choice wrote the settings: %v", err)
	}
}

// setupBody is a setup request for the default administrator with the update
// choice and code given.
func setupBody(t *testing.T, updates setupcode.Updates, code string) string {
	t.Helper()
	body, err := json.Marshal(setupcode.CompleteRequest{
		Updates: updates, Username: setupcode.DefaultUsername, Password: firstRunPassword, Code: code,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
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
		body, err := json.Marshal(setupcode.CompleteRequest{
			Updates:  setupcode.UpdatesOff,
			Username: bad, Password: firstRunPassword, Code: token,
		})
		if err != nil {
			t.Fatal(err)
		}
		if w := serve(first, http.MethodPost, "/api/v1/setup/complete", string(body)); w.Code != http.StatusBadRequest {
			t.Fatalf("setup as %q = %d, want 400: %s", bad, w.Code, w.Body.String())
		}
	}

	body, err := json.Marshal(setupcode.CompleteRequest{
		Updates:  setupcode.UpdatesOff,
		Username: "netops", Password: firstRunPassword, Code: token,
	})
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
	if code := loginStatus(restarted, "netops", firstRunPassword); code != http.StatusOK {
		t.Fatalf("login as the chosen name after restart = %d, want 200", code)
	}
	if code := loginStatus(restarted, setupcode.DefaultUsername, firstRunPassword); code != http.StatusUnauthorized {
		t.Fatalf("login as the default name = %d, want 401", code)
	}
}

// A pending daemon that cannot write its setup code answers setup/status with
// the fleet's 503, naming the log and the headless claim, rather than a status
// with no step to follow.
func TestSetupStatusCodeUnwritable(t *testing.T) {
	unconfiguredEnv(t)
	s := newFirstRunServer(t)
	s.BreakSetupCodes(t)

	w := serve(s, http.MethodGet, "/api/v1/setup/status", "")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("setup status = %d %s, want 503", w.Code, w.Body)
	}
	for _, want := range []string{`"code":"unavailable"`, `"code":"setup_code_unwritten"`, "`stem setup --generate-password`"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("body = %s, want %s", w.Body, want)
		}
	}
}

// A setup code directory that cannot be prepared does not stop the daemon:
// it starts, and setup/status and setup/complete answer the fleet's 503.
func TestSetupDirUnusableStillStarts(t *testing.T) {
	dataDir := unconfiguredEnv(t)
	// A file where the private directory belongs is refused by securedir.
	if err := os.WriteFile(filepath.Join(dataDir, "setup"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := newFirstRunServer(t)

	for _, req := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/setup/status", ""},
		{http.MethodPost, "/api/v1/setup/complete", `{"code":"x","username":"admin","password":"` + firstRunPassword + `"}`},
	} {
		w := serve(s, req.method, req.path, req.body)
		if w.Code != http.StatusServiceUnavailable ||
			!strings.Contains(w.Body.String(), "`stem setup --generate-password`") {
			t.Fatalf("%s %s = %d %s, want the 503 that names `stem setup`", req.method, req.path, w.Code, w.Body)
		}
	}

	// Once the directory is repaired, the setup page's Retry works without a
	// restart.
	if err := os.Remove(filepath.Join(dataDir, "setup")); err != nil {
		t.Fatal(err)
	}
	if w := serve(s, http.MethodGet, "/api/v1/setup/status", ""); w.Code != http.StatusOK {
		t.Fatalf("setup status after the repair = %d %s, want 200", w.Code, w.Body)
	}
}
