// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/passkey"
	"github.com/MustardSeedNetworks/roots/pkg/password"
	"github.com/MustardSeedNetworks/roots/pkg/recovery"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
)

// settle is long enough for a request to get as far as it can.
const settle = 700 * time.Millisecond

func passkeyRecovery(t *testing.T, s *Server) func() *httptest.ResponseRecorder {
	t.Helper()
	grant, err := s.passkeyGrants.Issue(s.authManager.GetUsername(), recoveryBrowserSecret)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(recovery.PasskeyCompleteRequest{Grant: grant.Grant, Password: adminStateRecovered})
	if err != nil {
		t.Fatal(err)
	}
	name, _ := passkeyCookieScope(passkey.Recovery)
	return func() *httptest.ResponseRecorder {
		return postRecovery(s, "/api/v1/recovery/passkey/complete", string(body),
			&http.Cookie{Name: name, Value: recoveryBrowserSecret})
	}
}

// Every way to take an account back ends the campaigns and tokens there are, also
// those that a request makes while it is under way.
func TestTakingTheAccountBackEndsWhatWouldGoOnWithoutIt(t *testing.T) {
	for name, prepare := range map[string]func(*testing.T, *Server, string) func() *httptest.ResponseRecorder{
		"recovery with the file": func(t *testing.T, s *Server, _ string) func() *httptest.ResponseRecorder {
			body := recoveryBody(t, openRecoveryWindow(t, s), adminStateRecovered)
			return func() *httptest.ResponseRecorder {
				return serveOn(s, http.MethodPost, "/api/v1/recovery/complete", body)
			}
		},
		"recovery with a passkey": func(t *testing.T, s *Server, _ string) func() *httptest.ResponseRecorder {
			return passkeyRecovery(t, s)
		},
		"password change, box ticked": func(t *testing.T, s *Server, bearer string) func() *httptest.ResponseRecorder {
			body, err := json.Marshal(PasswordChangeRequest{
				CurrentPassword: stepUpPassword, NewPassword: changedPassword, RevokeAPITokens: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			return func() *httptest.ResponseRecorder {
				return post(t, s, "/api/v1/auth/password", bearer, string(body), nil)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, bearer := stepUpServer(t)
			takeBack := prepare(t, s, bearer)
			s.unattendedMu.RLock() // A request is making both.
			answer := make(chan *httptest.ResponseRecorder, 1)
			go func() { answer <- takeBack() }()
			time.Sleep(settle)
			planCampaigns(t, s, "PLANNED")
			_, _, err := s.apiTokens.Create("late", apitoken.Run, time.Now().Add(time.Hour))
			s.unattendedMu.RUnlock()
			if err != nil {
				t.Fatal(err)
			}
			if w := <-answer; w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			assertPlanned(t, s, campaign.Cancelled, campaign.NotRun)
			if tokens, listErr := s.apiTokens.List(); listErr != nil || len(tokens) != 0 {
				t.Errorf("SECURITY: tokens %+v, %v; want none left", tokens, listErr)
			}
		})
	}
}

// unread is the answer to a client that does not read it until released.
type unread struct {
	*httptest.ResponseRecorder

	writing, released chan struct{}
	once              sync.Once
}

func (u *unread) Write(b []byte) (int, error) {
	u.once.Do(func() { close(u.writing) })
	<-u.released
	return u.ResponseRecorder.Write(b)
}

// Whoever holds the old session cannot delay a recovery by not reading an answer.
func TestAnAnswerNobodyReadsDoesNotHoldUpARecovery(t *testing.T) {
	expires := time.Now().Add(time.Hour).Format(time.RFC3339)
	for path, body := range map[string]string{
		"/api/v1/tokens":    `{"name":"ci","scope":"run","expiresAt":"` + expires + `"}`,
		"/api/v1/campaigns": `{"deviceIds":["d"],"tests":[{"testType":"udp_probe"}],"startAt":"` + expires + `"}`,
	} {
		t.Run(path, func(t *testing.T) {
			s, bearer := stepUpServer(t)
			hash, err := password.Hash(adminStateRecovered)
			if err != nil {
				t.Fatal(err)
			}
			req := postRequest(t, s, path, bearer, body, map[string]string{StepUpHeader: grantedToken(t, s, bearer)})
			w := &unread{
				ResponseRecorder: httptest.NewRecorder(), writing: make(chan struct{}), released: make(chan struct{}),
			}
			served := make(chan struct{})
			go func() {
				defer close(served)
				s.ServeHTTP(w, req)
			}()
			<-w.writing
			recovered := make(chan error, 1)
			go func() { recovered <- s.storeRecovered(hash, true) }()
			select {
			case err = <-recovered:
			case <-time.After(5 * time.Second):
				t.Error("SECURITY: the recovery waits for the client")
			}
			close(w.released)
			<-served
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// A request that was let in with the old session, and gets its turn after the new
// password is stored, makes nothing.
func TestAnEndedSessionMakesNothingThatOutlivesIt(t *testing.T) {
	expires := time.Now().Add(time.Hour).Format(time.RFC3339)
	for path, body := range map[string]string{
		"/api/v1/tokens":    `{"name":"late","scope":"run","expiresAt":"` + expires + `"}`,
		"/api/v1/campaigns": `{"deviceIds":["d"],"tests":[{"testType":"udp_probe"}],"startAt":"` + expires + `"}`,
	} {
		t.Run(path, func(t *testing.T) {
			s, bearer := stepUpServer(t)
			recovered, err := password.Hash(adminStateRecovered)
			if err != nil {
				t.Fatal(err)
			}
			confirmed := map[string]string{StepUpHeader: grantedToken(t, s, bearer)}
			s.unattendedMu.Lock()
			answer := make(chan *httptest.ResponseRecorder, 1)
			go func() { answer <- post(t, s, path, bearer, body, confirmed) }()
			time.Sleep(settle)
			if len(answer) != 0 {
				t.Fatalf("%s: answered before the password was stored: %s", path, (<-answer).Body)
			}
			err = s.authManager.ReplaceCredential(recovered, false)
			s.unattendedMu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if w := <-answer; w.Code != http.StatusUnauthorized {
				t.Errorf("SECURITY: %s: status %d, want 401: %s", path, w.Code, w.Body)
			}
			if tokens, listErr := s.apiTokens.List(); listErr != nil || len(tokens) != 0 ||
				len(s.campaigns.List()) != 0 {
				t.Errorf("SECURITY: made %+v, %v, %+v", tokens, listErr, s.campaigns.List())
			}
		})
	}
}
