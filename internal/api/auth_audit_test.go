// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

// A second factor gained or lost is audited once it is, under the names the
// other products use, and a refused attempt is not mistaken for one.
func TestAuthenticatorChangesAreAudited(t *testing.T) {
	f := newPasskeyFixture(t)
	records := api.AuditRecords(t)

	w := f.send(t, http.MethodPost, "/api/v1/auth/totp/setup", "", true)
	requireStatus(t, w, http.StatusOK)
	var enrolment struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &enrolment); err != nil {
		t.Fatal(err)
	}
	// A code is good once: enrol with the previous step's, remove with this one's.
	code := func(at time.Time) string {
		t.Helper()
		c, err := totp.GenerateCode(enrolment.Secret, at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	verify := func(c string) int {
		return f.send(t, http.MethodPost, "/api/v1/auth/totp/verify", `{"code":"`+c+`"}`, false).Code
	}
	now := time.Now().UTC()
	factor := map[string]any{"factor": "totp"}

	if got := verify("not-a-code"); got == http.StatusOK {
		t.Fatal("a wrong code enrolled the authenticator")
	}
	api.RequireNoAudit(t, records, "auth.factor.enrolled")
	if got := verify(code(now.Add(-30 * time.Second))); got != http.StatusOK {
		t.Fatalf("verify = %d, want 200", got)
	}
	api.RequireAudit(t, records, "auth.factor.enrolled", authTestUsername, factor)

	disable := func(password string) int {
		body := `{"password":"` + password + `","code":"` + code(now) + `"}`
		return f.send(t, http.MethodPost, "/api/v1/auth/totp/disable", body, false).Code
	}
	if got := disable("not-the-password"); got == http.StatusOK {
		t.Fatal("a wrong password removed the authenticator")
	}
	api.RequireNoAudit(t, records, "auth.factor.removed")
	if got := disable(authTestPassword); got != http.StatusOK {
		t.Fatalf("disable = %d, want 200", got)
	}
	api.RequireAudit(t, records, "auth.factor.removed", authTestUsername, factor)
}

func TestPasskeyChangesAreAudited(t *testing.T) {
	f := newPasskeyFixture(t)
	records := api.AuditRecords(t)

	// enrolPasskey also replays the finished ceremony, which is refused, so
	// one record shows that the replay logged none.
	enrolPasskey(t, f)
	api.RequireAudit(t, records, "auth.factor.enrolled", authTestUsername,
		map[string]any{"factor": "passkey", "name": "Test key"})

	item := "/api/v1/auth/webauthn/credentials/" + f.list(t)[0].ID
	requireStatus(t, f.send(t, http.MethodDelete, item, "", false), http.StatusForbidden)
	api.RequireNoAudit(t, records, "auth.factor.removed")
	requireStatus(t, f.send(t, http.MethodDelete, item, "", true), http.StatusNoContent)
	api.RequireAudit(t, records, "auth.factor.removed", authTestUsername, map[string]any{"factor": "passkey"})
}
