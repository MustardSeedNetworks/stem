// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"net/http"
	"testing"
)

func TestPasswordChangeIsAudited(t *testing.T) {
	s, caller := stepUpServer(t)
	records := AuditRecords(t)

	if w := changePassword(t, s, caller, "not-the-password", changedPassword); w.Code != http.StatusForbidden {
		t.Fatalf("change with a wrong password = %d, want 403", w.Code)
	}
	RequireNoAudit(t, records, "auth.password_changed")
	if w := changePassword(t, s, caller, stepUpPassword, changedPassword); w.Code != http.StatusOK {
		t.Fatalf("change = %d: %s", w.Code, w.Body.String())
	}
	RequireAudit(t, records, "auth.password_changed", stepUpAdmin, nil)
}

// Recovery from the host file is audited like recovery by passkey, and as
// itself rather than as the factors it clears.
func TestFileRecoveryIsAudited(t *testing.T) {
	adminStateEnv(t)
	s, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	enrolFactors(t, s.authManager)
	records := AuditRecords(t)

	token := openRecoveryWindow(t, s)
	if w := serveOn(s, http.MethodPost, "/api/v1/recovery/complete",
		recoveryBody(t, "not-the-token", adminStateRecovered)); w.Code != http.StatusUnauthorized {
		t.Fatalf("recovery with a wrong token = %d, want 401", w.Code)
	}
	RequireNoAudit(t, records, "auth.recovery")
	if w := serveOn(s, http.MethodPost, "/api/v1/recovery/complete",
		recoveryBody(t, token, adminStateRecovered)); w.Code != http.StatusOK {
		t.Fatalf("recovery complete = %d: %s", w.Code, w.Body.String())
	}
	RequireAudit(t, records, "auth.recovery", "operator", nil)
	RequireNoAudit(t, records, "auth.factor.removed")
}
