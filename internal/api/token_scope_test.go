// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/report"
)

// tokenRoutesAllowed is every route and method an API token opens, and the
// scope it takes. Adding a line is a security decision: the route table test
// fails for a route that opens to a token and is not here.
func tokenRoutesAllowed() map[string]apitoken.Scope {
	return map[string]apitoken.Scope{
		"GET /api/v1/stats":                  apitoken.Read,
		"GET /api/v1/interfaces":             apitoken.Read,
		"GET /api/v1/test/result":            apitoken.Read,
		"GET /api/v1/reflector/stats":        apitoken.Read,
		"GET /api/v1/runs":                   apitoken.Read,
		"GET /api/v1/runs/{id}":              apitoken.Read,
		"GET /api/v1/devices":                apitoken.Read,
		"POST /api/v1/devices":               apitoken.Run,
		"PUT /api/v1/devices/{id}":           apitoken.Run,
		"DELETE /api/v1/devices/{id}":        apitoken.Run,
		"POST /api/v1/devices/{id}/probe":    apitoken.Run,
		"GET /api/v1/campaigns":              apitoken.Read,
		"POST /api/v1/campaigns":             apitoken.Run,
		"GET /api/v1/campaigns/{id}":         apitoken.Read,
		"POST /api/v1/campaigns/{id}/cancel": apitoken.Run,
		"POST /api/v1/test/start":            apitoken.Run,
		"POST /api/v1/test/stop":             apitoken.Run,
		"GET /api/v1/report-key":             apitoken.Read,
		// They change nothing: the names a report prints do not belong in a URL.
		"POST /api/v1/runs/{id}/report":      apitoken.Read,
		"POST /api/v1/campaigns/{id}/report": apitoken.Read,
	}
}

// publicRoutes answer anyone, token or not.
func publicRoutes() []string {
	return []string{
		"/__version", "/health/live", "/health/ready", "/__capabilities", "/api/v1/health",
		"/api/v1/certificate", "/api/v1/capabilities", "/api/v1/modules", "/api/v1/modules/",
	}
}

func everyMethod() []string {
	return []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	}
}

// newToken creates a token directly in the server's store.
func newToken(t *testing.T, s *api.Server, scope apitoken.Scope) (string, apitoken.Token) {
	t.Helper()
	secret, token, err := s.APITokensForTest().Create("ci "+string(scope), scope, time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return secret, token
}

// withToken sends one request with an API token and nothing else. The context
// ends at once for the event stream, which otherwise never does.
func withToken(
	t *testing.T, s http.Handler, secret, method, path, body string, cookies ...*http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if strings.HasSuffix(path, "/events") {
		ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
	}
	req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+secret)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func examplePath(pattern string) string {
	path := strings.ReplaceAll(pattern, "{id}", "stem-0a-1")
	if path == "/api/v1/modules/" {
		return path + "benchmark"
	}
	return path
}

// TestRouteTableAgainstAPITokens walks the served route table with a token of
// each scope. A route is closed to tokens unless it is listed above, whatever
// method is tried, and no answer or log line carries a secret of this install.
// The table is the daemon's own, so a new route is covered when it is added.
func TestRouteTableAgainstAPITokens(t *testing.T) {
	// The walk is hundreds of requests from one address.
	t.Setenv("STEM_API_RATE_LIMIT", "100000")
	t.Setenv("STEM_AUTH_RATE_LIMIT", "100000")
	records := api.CaptureLogText(t)
	s := setupAuthTestServer(t)
	secrets := plantSecrets(t, s)
	seen := map[string]bool{}

	for _, scope := range []apitoken.Scope{apitoken.Read, apitoken.Run} {
		secret, _ := newToken(t, s, scope)
		secrets["the "+string(scope)+" token"] = secret
		for _, policy := range capabilities(t) {
			for _, method := range everyMethod() {
				seen[method+" "+policy.Path] = true
				w := withToken(t, s, secret, method, examplePath(policy.Path), "{}")
				name := string(scope) + ": " + method + " " + policy.Path
				assertNoSecret(t, name, w.Body.String(), secrets)
				if len(w.Result().Cookies()) != 0 {
					t.Errorf("SECURITY: %s set a cookie for a token", name)
				}
				if slices.Contains(publicRoutes(), policy.Path) {
					continue
				}
				assertScope(t, name, w, scope, method+" "+policy.Path, slices.Contains(policy.Methods, method))
				assertNoWayAround(t, s, secret, method, examplePath(policy.Path)+"/")
				assertNoWayAround(t, s, secret, method, "/"+examplePath(policy.Path))
			}
		}
	}
	for route := range tokenRoutesAllowed() {
		if !seen[route] {
			t.Errorf("%s is listed as open to tokens but the daemon does not serve it", route)
		}
	}
	assertNoSecret(t, "the log", records(), secrets)
}

// assertNoWayAround checks another spelling of a route's path: it may lead to the
// route by a redirect, never past its scope.
func assertNoWayAround(t *testing.T, s *api.Server, secret, method, path string) {
	t.Helper()
	switch w := withToken(t, s, secret, method, path, "{}"); w.Code {
	case http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect,
		http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed:
	default:
		t.Errorf("SECURITY: %s %s: status %d: %s", method, path, w.Code, w.Body)
	}
}

func assertNoSecret(t *testing.T, where, text string, secrets map[string]string) {
	t.Helper()
	for what, value := range secrets {
		if strings.Contains(text, value) {
			t.Errorf("SECURITY: %s holds %s", where, what)
		}
	}
}

// assertScope checks one answer to a token of scope against the list above.
// declared says that the route serves that method at all.
func assertScope(
	t *testing.T, name string, w *httptest.ResponseRecorder, scope apitoken.Scope, route string, declared bool,
) {
	t.Helper()
	needs, open := tokenRoutesAllowed()[strings.Replace(route, http.MethodHead+" ", http.MethodGet+" ", 1)]
	refused := w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized
	switch {
	case declared && open && scope.Allows(needs):
		// The handler answers for itself: a run asked for with an empty body is
		// its 400, a stop with nothing running its 409.
		if refused {
			t.Errorf("%s: status %d, want the handler's own answer: %s", name, w.Code, w.Body)
		}
	case w.Code == http.StatusForbidden:
		// A missing CSRF token is a 403 too, and would mean that the scope let
		// the request through.
		if method, _, _ := strings.Cut(route, " "); method != http.MethodHead &&
			!strings.Contains(w.Body.String(), "API token") {
			t.Errorf("SECURITY: %s: refused, but not for its scope: %s", name, w.Body)
		}
	case w.Code == http.StatusMethodNotAllowed && !declared:
	default:
		t.Errorf("SECURITY: %s: status %d, want it refused: %s", name, w.Code, w.Body)
	}
}

// plantSecrets puts a recognisable secret everywhere Stem keeps one and
// returns them by name.
func plantSecrets(t *testing.T, s *api.Server) map[string]string {
	t.Helper()
	dataDir := os.Getenv("STEM_DATA_DIR")
	key, err := os.ReadFile("../license/testdata/professional-license.txt")
	if err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{"the licence key": strings.TrimSpace(string(key))}
	manager, err := license.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if result := manager.Activate(secrets["the licence key"]); !result.Success {
		t.Fatalf("activate the planted key: %s", result.Message)
	}
	s.UseLicenseForTest(manager)
	for name, path := range map[string]string{
		"the recovery token":    "recovery/recovery-token",
		"the credential key":    "auth/credential.key",
		"the sealed credential": "auth/credentials.sealed",
	} {
		file := filepath.Join(dataDir, filepath.FromSlash(path))
		if path == "recovery/recovery-token" {
			if err = os.WriteFile(filepath.Join(filepath.Dir(file), "recover"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if w := serve(s, http.MethodGet, "/api/v1/recovery/status", ""); w.Code != http.StatusOK {
				t.Fatalf("recovery status: %d: %s", w.Code, w.Body)
			}
		}
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatalf("%s: %v", name, readErr)
		}
		if value := strings.TrimSpace(string(data)); len(value) >= 16 {
			secrets[name] = value
		}
	}
	secrets["the report signing key"] = plantSigningKey(t, dataDir)
	plantPairing(t, dataDir, secrets)
	for _, name := range []string{"the recovery token", "the credential key"} {
		if secrets[name] == "" {
			t.Fatalf("nothing was planted for %s", name)
		}
	}
	return secrets
}

// plantPairing pairs this computer both ways, as a reflector and as a test master.
func plantPairing(t *testing.T, dataDir string, secrets map[string]string) {
	t.Helper()
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	store := pairing.NewStore(dataDir, trust)
	_, code, err := store.Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveDevice("oslo", code); err != nil {
		t.Fatal(err)
	}
	encoded, err := code.Encode()
	if err != nil {
		t.Fatal(err)
	}
	secrets["the pairing code"] = encoded
	secrets["the pairing secret"] = base64.StdEncoding.EncodeToString(code.Secret.Reveal())
	saved, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(pairing.File)))
	if err != nil {
		t.Fatal(err)
	}
	var keys struct {
		Key []byte `json:"key"`
	}
	if err = json.Unmarshal(saved, &keys); err != nil || len(keys.Key) == 0 {
		t.Fatalf("the session key was not saved: %v", err)
	}
	secrets["the session key"] = strings.Split(string(keys.Key), "\n")[1]
}

// plantSigningKey makes the key that signs reports and returns its first line
// of key material: an answer may escape the line breaks.
func plantSigningKey(t *testing.T, dataDir string) string {
	t.Helper()
	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = report.OpenSigner(dataDir, trust); err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(report.KeyRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(key), "\n")[1]
}

func accessToken(t *testing.T, s *api.Server) string {
	t.Helper()
	access, _ := getAuthToken(t, s)
	return access
}

// signedInRequest sends one request from the administrator's session, first
// confirmed with the password when confirmed is set.
func signedInRequest(
	t *testing.T, s *api.Server, jwt, method, path, body string, confirmed bool,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewBufferString(body))
	if confirmed {
		authorizeStepUp(t, s, req, jwt)
	} else {
		authorizeWithCSRF(t, s, req, jwt)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

// Cookies count for nothing beside an API token: neither its scope nor its
// validity is made up for by a live session.
func TestCookiesAreIgnoredBesideAnAPIToken(t *testing.T) {
	s := setupAuthTestServer(t)
	login := serve(s, http.MethodPost, "/api/v1/auth/login",
		`{"username":"`+authTestUsername+`","password":"`+authTestPassword+`"}`)
	if login.Code != http.StatusOK {
		t.Fatalf("login: %d: %s", login.Code, login.Body)
	}
	cookies := login.Result().Cookies()
	read, _ := newToken(t, s, apitoken.Read)

	if w := withToken(t, s, read, http.MethodGet, "/api/v1/settings", "", cookies...); w.Code != http.StatusForbidden {
		t.Errorf("a read token with the administrator's cookies read the settings: status %d", w.Code)
	}
	w := withToken(t, s, read, http.MethodPost, "/api/v1/test/start", "{}", cookies...)
	if w.Code != http.StatusForbidden {
		t.Errorf("a read token with the administrator's cookies started a run: status %d", w.Code)
	}
	bogus := apitoken.Prefix + strings.Repeat("0", 64)
	w = withToken(t, s, bogus, http.MethodGet, "/api/v1/stats", "", cookies...)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("an unknown token with the administrator's cookies: status %d, want 401", w.Code)
	}
	// Hidden behind another Authorization header it still counts.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/settings", nil)
	req.Header.Add("Authorization", "Bearer something-else")
	req.Header.Add("Authorization", "bearer  "+read)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("a token in a second header: status %d, want 403", w.Code)
	}
	// Nor does a handler that a token may reach find the administrator's session.
	if err := s.SessionOfForTest(req); err == nil {
		t.Error("a request with a token still has the session of its cookies")
	}
	req.Header.Del("Authorization")
	if err := s.SessionOfForTest(req); err != nil {
		t.Errorf("the cookies alone are no session: %v", err)
	}
}

// A run token starts and stops runs with no CSRF token; a read token cannot.
func TestRunScope(t *testing.T) {
	s, jwt, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return &planExecutor{}, nil })
	read, _ := newToken(t, s, apitoken.Read)
	run, _ := newToken(t, s, apitoken.Run)
	body := `{"interface":"` + iface + `","peer":"192.0.2.9","tests":[{"testType":"rfc2544_throughput"}]}`

	refused := withToken(t, s, read, http.MethodPost, "/api/v1/test/start", body)
	if refused.Code != http.StatusForbidden {
		t.Fatalf("a read token started a run: status %d: %s", refused.Code, refused.Body)
	}
	started := withToken(t, s, run, http.MethodPost, "/api/v1/test/start", body)
	if started.Code != http.StatusOK {
		t.Fatalf("a run token: status %d: %s", started.Code, started.Body)
	}
	if w := withToken(t, s, run, http.MethodGet, "/api/v1/stats", ""); w.Code != http.StatusOK {
		t.Errorf("a run token reads too: status %d", w.Code)
	}
	waitForStatus(t, s, jwt, "completed")
	history := withToken(t, s, read, http.MethodGet, "/api/v1/runs", "")
	var list api.RunList
	if err := json.Unmarshal(history.Body.Bytes(), &list); err != nil || len(list.Runs) != 1 {
		t.Fatalf("history: status %d: %s", history.Code, history.Body)
	}
	if got := list.Runs[0]; got.APIToken != "ci run" || got.APITokenID == "" || got.StartedBy != testingTestUsername {
		t.Errorf("the run is recorded as started by %q with token %q", got.StartedBy, got.APIToken)
	}
}

func TestARevokedTokenFailsAtOnce(t *testing.T) {
	s := setupAuthTestServer(t)
	secret, token := newToken(t, s, apitoken.Read)
	if w := withToken(t, s, secret, http.MethodGet, "/api/v1/stats", ""); w.Code != http.StatusOK {
		t.Fatalf("before: status %d", w.Code)
	}
	jwt := accessToken(t, s)
	revoked := signedInRequest(t, s, jwt, http.MethodDelete, "/api/v1/tokens/"+token.ID, "", false)
	if revoked.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d: %s", revoked.Code, revoked.Body)
	}
	if w := withToken(t, s, secret, http.MethodGet, "/api/v1/stats", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("after: status %d, want 401", w.Code)
	}
}

// A token that is accepted needs no CSRF token, also when a browser's cookies came
// with it: they count for nothing either way.
func TestATokenBesideCookiesNeedsNoCSRFToken(t *testing.T) {
	s, _, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return &planExecutor{}, nil })
	login := serve(s, http.MethodPost, "/api/v1/auth/login",
		`{"username":"`+testingTestUsername+`","password":"`+testingTestPassword+`"}`)
	cookies := login.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("the sign-in set no cookies")
	}
	run, token := newToken(t, s, apitoken.Run)
	body := `{"interface":"` + iface + `","peer":"192.0.2.9","tests":[{"testType":"rfc2544_throughput"}]}`
	w := withToken(t, s, run, http.MethodPost, "/api/v1/test/start", body, cookies...)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	waitForStatus(t, s, getTestingAuthToken(t, s), "completed")
	var list api.RunList
	history := withToken(t, s, run, http.MethodGet, "/api/v1/runs", "")
	if err := json.Unmarshal(history.Body.Bytes(), &list); err != nil || len(list.Runs) != 1 ||
		list.Runs[0].APITokenID != token.ID {
		t.Errorf("the run is not recorded as the token's: %s", history.Body)
	}
}

// A refused token must not excuse a request from the CSRF check of the session
// its cookies carry: a page could otherwise add a made-up one and act as the
// administrator. It is refused outright, on every route that changes something.
func TestARefusedTokenDoesNotLiftTheCSRFCheck(t *testing.T) {
	t.Setenv("STEM_API_RATE_LIMIT", "100000")
	t.Setenv("STEM_AUTH_RATE_LIMIT", "100000")
	s := setupAuthTestServer(t)
	login := serve(s, http.MethodPost, "/api/v1/auth/login",
		`{"username":"`+authTestUsername+`","password":"`+authTestPassword+`"}`)
	cookies := login.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("the sign-in set no cookies")
	}
	revoked, token := newToken(t, s, apitoken.Run)
	w := signedInRequest(t, s, accessToken(t, s), http.MethodDelete, "/api/v1/tokens/"+token.ID, "", false)
	if w.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d: %s", w.Code, w.Body)
	}

	tried := 0
	for name, secret := range map[string]string{
		"an unknown token": apitoken.Prefix + strings.Repeat("0", 64),
		"a revoked token":  revoked,
	} {
		for _, policy := range capabilities(t) {
			for _, method := range policy.Methods {
				if method == http.MethodGet {
					continue
				}
				tried++
				w = withToken(t, s, secret, method, examplePath(policy.Path), "{}", cookies...)
				// 403 where no sign-in is needed: tokens are not for those steps.
				if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
					t.Errorf("SECURITY: %s beside a live session, %s %s: status %d, want 401 or 403",
						name, method, policy.Path, w.Code)
				}
			}
		}
	}
	if tried < 40 {
		t.Errorf("only %d requests were tried, so the route table was not walked", tried)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/settings", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if err := s.SessionOfForTest(req); err != nil {
		t.Errorf("one of the refused requests ended the session: %v", err)
	}
}

// tokenRun is a test in progress that the token load started, or the
// administrator when byToken is false.
func tokenRun(t *testing.T, lasts time.Duration, byToken bool) (*api.Server, string, apitoken.Token) {
	t.Helper()
	t.Setenv("STEM_API_RATE_LIMIT", "100000") // it polls
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s, jwt, iface := startPlanServer(t, func(string) (api.TestExecutor, error) {
		return &blockingExecutor{release: release}, nil
	})
	secret, token, err := s.APITokensForTest().Create("load", apitoken.Run, time.Now().Add(lasts))
	if err != nil {
		t.Fatal(err)
	}
	body := `{"interface":"` + iface + `","peer":"192.0.2.9","tests":[{"testType":"rfc2544_throughput"}]}`
	var w *httptest.ResponseRecorder
	if byToken {
		w = withToken(t, s, secret, http.MethodPost, "/api/v1/test/start", body)
	} else {
		w = signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/test/start", body, false)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("start: status %d: %s", w.Code, w.Body)
	}
	waitForStatus(t, s, jwt, "running")
	return s, jwt, token
}

func revokeToken(t *testing.T, s *api.Server, jwt, id string) {
	t.Helper()
	w := signedInRequest(t, s, jwt, http.MethodDelete, "/api/v1/tokens/"+id, "", false)
	if w.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d: %s", w.Code, w.Body)
	}
}

func assertRunEnded(t *testing.T, s *api.Server, jwt, why string) {
	t.Helper()
	waitForStatusWithin(t, s, jwt, "cancelled", 10*time.Second)
	history := signedInRequest(t, s, jwt, http.MethodGet, "/api/v1/runs?results=true", "", false)
	var list api.RunList
	if err := json.Unmarshal(history.Body.Bytes(), &list); err != nil || len(list.Runs) != 1 ||
		!strings.Contains(string(list.Runs[0].Result), "The API token that started this run "+why) {
		t.Errorf("the record does not say why the run ended: %s", history.Body)
	}
}

func TestARunEndsWhenItsTokenIsRevoked(t *testing.T) {
	s, jwt, token := tokenRun(t, time.Hour, true)
	revokeToken(t, s, jwt, token.ID)
	assertRunEnded(t, s, jwt, "was revoked")
}

func TestARunEndsWhenItsTokenExpires(t *testing.T) {
	s, jwt, _ := tokenRun(t, 1500*time.Millisecond, true)
	assertRunEnded(t, s, jwt, "has expired")
}

func TestARunOutlivesATokenThatDidNotStartIt(t *testing.T) {
	s, jwt, token := tokenRun(t, time.Hour, false)
	revokeToken(t, s, jwt, token.ID)
	if stats := waitForStatus(t, s, jwt, "running"); stats.TestStatus != "running" {
		t.Errorf("the administrator's run is %s", stats.TestStatus)
	}
}

// Creating a token takes a session, its CSRF token, the password again and the
// licence. Only the answer to that request holds the token.
func TestCreatingAnAPIToken(t *testing.T) {
	// Each password confirmation spends the 5/min auth budget.
	t.Setenv("STEM_AUTH_RATE_LIMIT", "100")
	log := api.CaptureLogText(t)
	s := setupAuthTestServer(t)
	jwt := accessToken(t, s)
	body := `{"name":"ci","scope":"run","expiresAt":"` + time.Now().AddDate(0, 0, 90).UTC().Format(time.RFC3339) + `"}`
	refused := signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/tokens", body, false)
	if refused.Code != http.StatusForbidden || !strings.Contains(refused.Body.String(), api.StepUpHeader) {
		t.Fatalf("without the password: status %d: %s", refused.Code, refused.Body)
	}
	w := signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/tokens", body, true)
	if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: status %d, headers %v: %s", w.Code, w.Header(), w.Body)
	}
	var created api.TokenCreated
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if got := withToken(t, s, created.Secret, http.MethodGet, "/api/v1/stats", ""); got.Code != http.StatusOK {
		t.Errorf("the new token: status %d", got.Code)
	}
	list := signedInRequest(t, s, jwt, http.MethodGet, "/api/v1/tokens", "", false)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), created.ID) ||
		strings.Contains(list.Body.String(), created.Secret) || strings.Contains(list.Body.String(), "sha256") {
		t.Errorf("list: status %d: %s", list.Code, list.Body)
	}
	if strings.Contains(log(), created.Secret) {
		t.Error("SECURITY: the new token reached the log")
	}
	again := signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/tokens", body, true)
	if again.Code != http.StatusConflict || !strings.Contains(again.Body.String(), `"field":"name"`) {
		t.Errorf("the same name again: status %d: %s", again.Code, again.Body)
	}
	forever := signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/tokens", `{"name":"load","scope":"run"}`, true)
	if forever.Code != http.StatusBadRequest || !strings.Contains(forever.Body.String(), "365 days") {
		t.Errorf("a run token that never expires: status %d: %s", forever.Code, forever.Body)
	}
	for field, bad := range map[string]string{
		"name":      `{"name":"","scope":"run"}`,
		"scope":     `{"name":"ci","scope":"admin"}`,
		"expiresAt": `{"name":"ci","scope":"run","expiresAt":"2020-01-01T00:00:00Z"}`,
	} {
		w = signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/tokens", bad, true)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"field":"`+field+`"`) {
			t.Errorf("bad %s: status %d: %s", field, w.Code, w.Body)
		}
	}
}

// Without the licence no token is created and none works. The list and
// revoking still do, so nothing is left behind out of reach.
func TestAPITokensNeedTheLicence(t *testing.T) {
	s := setupAuthTestServer(t)
	secret, token := newToken(t, s, apitoken.Read)
	jwt := accessToken(t, s)
	s.UseLicenseForTest(unlicensed(t))

	if w := withToken(t, s, secret, http.MethodGet, "/api/v1/stats", ""); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a token without the licence: status %d, want 422", w.Code)
	}
	list, err := s.APITokensForTest().List()
	if err != nil || !list[0].LastUsedAt.IsZero() {
		t.Errorf("a refused use was recorded: %+v, %v", list, err)
	}
	s.UseLicenseForTest(proLicense(t))
	if again := withToken(t, s, secret, http.MethodGet, "/api/v1/stats", ""); again.Code != http.StatusOK {
		t.Errorf("the token after the licence was renewed: status %d, want 200", again.Code)
	}
	s.UseLicenseForTest(unlicensed(t))
	w := signedInRequest(t, s, jwt, http.MethodPost, "/api/v1/tokens", `{"name":"ci","scope":"read"}`, false)
	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("create without the licence: status %d, want 422", w.Code)
	}
	if w = signedInRequest(t, s, jwt, http.MethodGet, "/api/v1/tokens", "", false); w.Code != http.StatusOK {
		t.Errorf("list without the licence: status %d", w.Code)
	}
	w = signedInRequest(t, s, jwt, http.MethodDelete, "/api/v1/tokens/"+token.ID, "", false)
	if w.Code != http.StatusNoContent {
		t.Errorf("revoke without the licence: status %d", w.Code)
	}
	if !slices.Contains(license.ProFeatures(), license.FeatureAPITokens) {
		t.Error("Pro does not grant API tokens")
	}
}

// Every refusal is one auth.forbidden record with its reason.
func TestRefusedAPITokensAreAudited(t *testing.T) {
	records := api.AuditRecords(t)
	s := setupAuthTestServer(t)
	read, _ := newToken(t, s, apitoken.Read)
	withToken(t, s, read, http.MethodPost, "/api/v1/test/start", "{}")
	withToken(t, s, apitoken.Prefix+"unknown", http.MethodGet, "/api/v1/stats", "")
	var reasons []any
	for _, record := range records("auth.forbidden") {
		reasons = append(reasons, record["reason"])
	}
	if !slices.Equal(reasons, []any{"scope", "credentials"}) {
		t.Errorf("auth.forbidden reasons = %v, want scope then credentials", reasons)
	}
}

// The licence key is shown by its end alone, to the administrator too.
func TestTheLicenceKeyIsNeverGivenBack(t *testing.T) {
	s := setupAuthTestServer(t)
	key := plantSecrets(t, s)["the licence key"]
	w := signedInRequest(t, s, accessToken(t, s), http.MethodGet, "/api/v1/license", "", false)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), key[:len(key)-4]) ||
		!strings.Contains(w.Body.String(), key[len(key)-4:]) {
		t.Errorf("licence status %d: %s", w.Code, w.Body)
	}
}

// Both ways of recovering the password revoke every token, before the new
// password is in force.
// TestAPasswordChangeRevokesAPITokensOnRequest: a routine change does not break
// scripts, and one that is refused revokes nothing.
func TestAPasswordChangeRevokesAPITokensOnRequest(t *testing.T) {
	s := setupAuthTestServer(t)
	secret, _ := newToken(t, s, apitoken.Read)
	inForce := authTestPassword
	change := func(current, next, revoke string) int {
		t.Helper()
		login := serve(s, http.MethodPost, "/api/v1/auth/login",
			`{"username":"`+authTestUsername+`","password":"`+inForce+`"}`)
		var session struct{ Token string }
		if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil || session.Token == "" {
			t.Fatalf("sign-in: status %d", login.Code)
		}
		body := `{"currentPassword":"` + current + `","newPassword":"` + next + `"` + revoke + `}`
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password", strings.NewReader(body))
		// Its own address: the sign-ins here use up the other one's rate limit.
		r.RemoteAddr = "198.51.100.7:40000"
		authorizeWithCSRF(t, s, r, session.Token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code == http.StatusOK {
			inForce = next
		}
		return w.Code
	}
	works := func() int { return withToken(t, s, secret, http.MethodGet, "/api/v1/stats", "").Code }
	planned := campaign.Campaign{
		ID: "PLANNED", Status: campaign.Scheduled, StartAt: time.Now().Add(time.Hour),
		Tests:   campaign.Plan{RawMessage: json.RawMessage(`[]`)},
		Devices: []campaign.DeviceResult{{State: campaign.Waiting}},
	}
	if err := s.CampaignsForTest().Put(planned); err != nil {
		t.Fatal(err)
	}
	status := func() campaign.Status { return s.CampaignsForTest().List()[0].Status }

	const second, third = "wander-copper-lantern-93-violet", "thistle-anchor-meadow-41-drift"
	if got := change("not the password", second, `,"revokeApiTokens":true`); got != http.StatusForbidden {
		t.Fatalf("a wrong password: status %d", got)
	}
	if got := works(); got != http.StatusOK {
		t.Errorf("the token after a refused change: status %d", got)
	}
	if got := change(inForce, second, ""); got != http.StatusOK {
		t.Fatalf("change: status %d", got)
	}
	if got := works(); got != http.StatusOK {
		t.Errorf("the token after a plain change: status %d", got)
	}
	if got := status(); got != campaign.Scheduled {
		t.Errorf("a planned campaign after a plain change: %s", got)
	}
	if got := change(inForce, third, `,"revokeApiTokens":true`); got != http.StatusOK {
		t.Fatalf("change and revoke: status %d", got)
	}
	if got := works(); got != http.StatusUnauthorized {
		t.Errorf("the token after a change that revokes: status %d, want 401", got)
	}
	if got := status(); got != campaign.Cancelled {
		t.Errorf("SECURITY: a planned campaign after a change that revokes: %s", got)
	}
}

// TestRecoveryNamesTheTokenFolderItCannotUse: whoever recovers a password reads
// the answer and not the log.
func TestRecoveryNamesTheTokenFolderItCannotUse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("spoils the folder with a unix mode")
	}
	s := setupAuthTestServer(t)
	recovery := plantSecrets(t, s)["the recovery token"]
	folder := filepath.Join(os.Getenv("STEM_DATA_DIR"), apitoken.DirName)
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.ReopenAPITokensForTest(t)
	body := `{"token":"` + recovery + `","password":"wander-copper-lantern-93-violet"}`
	w := serve(s, http.MethodPost, "/api/v1/recovery/complete", body)
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), apitoken.DirName) ||
		!strings.Contains(w.Body.String(), "delete the folder") {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	s.ReopenAPITokensForTest(t)
	if w = serve(s, http.MethodPost, "/api/v1/recovery/complete", body); w.Code != http.StatusOK {
		t.Errorf("after following the advice: status %d: %s", w.Code, w.Body)
	}
}

func TestRecoveryRevokesAPITokens(t *testing.T) {
	s := setupAuthTestServer(t)
	secret, _ := newToken(t, s, apitoken.Run)
	recovery := plantSecrets(t, s)["the recovery token"]

	weak := serve(s, http.MethodPost, "/api/v1/recovery/complete", `{"token":"`+recovery+`","password":"short"}`)
	if weak.Code != http.StatusBadRequest {
		t.Fatalf("a weak password: status %d: %s", weak.Code, weak.Body)
	}
	if w := withToken(t, s, secret, http.MethodGet, "/api/v1/stats", ""); w.Code != http.StatusOK {
		t.Errorf("a refused recovery revoked the token: status %d", w.Code)
	}
	done := serve(s, http.MethodPost, "/api/v1/recovery/complete",
		`{"token":"`+recovery+`","password":"wander-copper-lantern-93-violet"}`)
	if done.Code != http.StatusOK {
		t.Fatalf("recovery: status %d: %s", done.Code, done.Body)
	}
	if w := withToken(t, s, secret, http.MethodGet, "/api/v1/stats", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a token after recovery: status %d, want 401", w.Code)
	}
}

// TestTokenScope is what the API document says a token needs for each method.
func TestTokenScope(t *testing.T) {
	for _, tc := range []struct{ scope, method, want string }{
		{api.ScopeRead, http.MethodGet, "read"},
		{api.ScopeRead, http.MethodDelete, ""},
		{api.ScopeReadPost, http.MethodPost, "read"},
		{api.ScopeReadPost, http.MethodGet, "read"},
		{api.ScopeReadPost, http.MethodPut, ""},
		{api.ScopeReadPost, http.MethodDelete, ""},
		{api.ScopeRun, http.MethodPost, "run"},
		{api.ScopeRun, http.MethodGet, "read"},
		{api.ScopeBrowser, http.MethodGet, ""},
		{api.ScopePublic, http.MethodGet, ""},
	} {
		if got := api.TokenScope(tc.scope, tc.method); got != tc.want {
			t.Errorf("%s on a %s route needs %q, want %q", tc.method, tc.scope, got, tc.want)
		}
	}
}

// The fingerprint is not secret, so a read token sees it. The secret is, and only
// the browser can pair or unpair; a run token that removes a device takes its
// pairing away with it.
func TestWhatATokenCanDoWithAPairing(t *testing.T) {
	b := newCampaignBench(t)
	api.PairPeerForTest(t, b.s, "192.0.2.77")
	read, _ := newToken(t, b.s, apitoken.Read)
	run, _ := newToken(t, b.s, apitoken.Run)
	w := withToken(t, b.s, read, http.MethodGet, "/api/v1/devices", "")
	list := decoded[api.DeviceList](t, w, http.StatusOK)
	at := slices.IndexFunc(list.Devices, func(d api.SavedDevice) bool { return d.Address == "192.0.2.77" })
	if at < 0 || list.Devices[at].Pairing == nil || list.Devices[at].Pairing.Fingerprint == "" {
		t.Fatalf("a read token sees %s, want the fingerprint", w.Body)
	}
	if strings.Contains(strings.ToLower(w.Body.String()), "secret") {
		t.Errorf("SECURITY: %s", w.Body)
	}
	path := "/api/v1/devices/" + list.Devices[at].ID
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		if got := withToken(t, b.s, run, method, path+"/pairing", `{"code":"x"}`); got.Code != http.StatusForbidden {
			t.Errorf("SECURITY: a run token, %s pairing: %d, want 403", method, got.Code)
		}
	}
	if got := withToken(t, b.s, run, http.MethodDelete, path, ""); got.Code != http.StatusNoContent {
		t.Fatalf("remove the device: %d %s", got.Code, got.Body)
	}
	if ids, err := b.s.PairedDevicesForTest(); err != nil || len(ids) != 0 {
		t.Errorf("SECURITY: pairings left: %v, %v", ids, err)
	}
}

// The event stream is gone: nobody reads it, signed in or not.
func TestTheRemovedEventStreamIsNotFound(t *testing.T) {
	s := setupSettingsTestServer(t)
	for who, token := range map[string]string{"signed out": "", "signed in": getSettingsAuthToken(t, s)} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: GET /api/v1/events answered %d, want 404", who, w.Code)
		}
	}
}
