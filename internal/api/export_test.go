// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
)

// InterfacesForTest is testInterfaces for the external test package.
func InterfacesForTest(t testing.TB) ifapproval.Store {
	t.Helper()
	return testInterfaces(t)
}

// AuditRecords captures the default log for the rest of the test and returns
// a function giving the records of one event so far, in order.
func AuditRecords(t *testing.T) func(event string) []map[string]any {
	t.Helper()
	logs := captureLogs(t)
	return func(event string) []map[string]any {
		var records []map[string]any
		for _, rec := range logs() {
			if rec["event"] == event {
				records = append(records, rec)
			}
		}
		return records
	}
}

// RequireAudit fails unless event was logged exactly once, naming username
// and the caller's address, with every attribute in attrs.
func RequireAudit(
	t *testing.T, records func(string) []map[string]any, event, username string, attrs map[string]any,
) {
	t.Helper()
	got := records(event)
	if len(got) != 1 {
		t.Fatalf("%d %s records, want 1: %v", len(got), event, got)
	}
	want := map[string]any{"username": username, "client_ip": "192.0.2.1"}
	maps.Copy(want, attrs)
	for key, value := range want {
		if got[0][key] != value {
			t.Errorf("%s: %s = %v, want %v", event, key, got[0][key], value)
		}
	}
}

// RequireNoAudit fails if event was logged.
func RequireNoAudit(t *testing.T, records func(string) []map[string]any, event string) {
	t.Helper()
	if got := records(event); len(got) != 0 {
		t.Fatalf("%s was logged and should not be: %v", event, got)
	}
}

// BreakSetupCodes leaves s with a setup-code manager whose directory is a
// file, so the next code it issues cannot be written.
func (s *Server) BreakSetupCodes(t *testing.T) {
	t.Helper()
	trust, err := auth.Trust(s.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "setup")
	codes, err := setupcode.New(dir, setupcode.DefaultTTL, setupcode.Options{Trust: trust, FileName: ""})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.setupCodes = codes
}

// CaptureLogText captures everything logged for the rest of the test and
// returns a function giving it so far.
func CaptureLogText(t *testing.T) func() string {
	t.Helper()
	records := captureLogs(t)
	return func() string {
		encoded, err := json.Marshal(records())
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
}

// APITokensForTest exposes the token store, so a test can hold a token without
// going through the browser.
func (s *Server) APITokensForTest() *apitoken.Store { return s.apiTokens }

// SessionOfForTest reports whether a handler asking for r's session gets one.
func (s *Server) SessionOfForTest(r *http.Request) error { return s.requireAuth(r) }

// ReopenAPITokensForTest reads the token file again, as a restart does.
func (s *Server) ReopenAPITokensForTest(t *testing.T) {
	t.Helper()
	store, err := openAPITokens(s.dataDir, s.stateTrust)
	if err != nil {
		t.Fatal(err)
	}
	s.apiTokens = store
}

// StartDueCampaignsForTest is one look of the scheduler at the start times, at
// the time given.
func (s *Server) StartDueCampaignsForTest(now time.Time, refused map[string]string) {
	s.startDueCampaigns(now, refused)
}

// SetProbeTimeoutForTest changes how long a probe may take.
func (s *Server) SetProbeTimeoutForTest(d time.Duration) { s.probeTimeout = d }

// CampaignsForTest exposes the campaigns, to fill them faster than the API does.
func (s *Server) CampaignsForTest() *campaign.Store { return s.campaigns }
