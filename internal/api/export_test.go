// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// InterfacesForTest is testInterfaces for the external test package.
func InterfacesForTest(t testing.TB) ifapproval.Store {
	t.Helper()
	return testInterfaces(t)
}

// StoreRunForTest puts record in the run history as it is.
func StoreRunForTest(t testing.TB, s *Server, record runstore.Record) {
	t.Helper()
	save, err := s.runs.Add(record)
	if err != nil {
		t.Fatal(err)
	}
	if err = save(); err != nil {
		t.Fatal(err)
	}
}

// StoredRunForTest is the run as the history holds it.
func StoredRunForTest(s *Server, id string) (runstore.Record, error) { return s.runs.Get(id) }

// PairPeerForTest saves a device at address and pairs it with a reflector that
// grants every session and is not there.
func PairPeerForTest(t testing.TB, s *Server, address string) {
	t.Helper()
	saved, err := s.devices.Add(device.Target{Name: "Paired " + address, Address: address, Port: sessionPort})
	if err != nil {
		t.Fatal(err)
	}
	_, code, err := pairing.NewStore(t.TempDir(), s.stateTrust).Create(net.JoinHostPort(address, "3842"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.pairings.SaveDevice(saved.ID, code); err != nil {
		t.Fatal(err)
	}
	s.reflectorSession = func(context.Context, runDevice, string, *modtypes.TestConfig) (pairedSession, error) {
		return grantedSession{}, nil
	}
	s.checkReflector = func(context.Context, string, pairing.Code) (refsession.State, error) {
		return refsession.State{Running: true, LinkMbps: 1e5}, nil
	}
}

// FarEndForTest has every session with a reflector send as farEnd says.
func (s *Server) FarEndForTest(farEnd func() twoway.Reflector) {
	s.reflectorSession = func(context.Context, runDevice, string, *modtypes.TestConfig) (pairedSession, error) {
		return struct {
			grantedSession
			twoway.Reflector
		}{Reflector: farEnd()}, nil
	}
}

// ReflectorSaysForTest has every paired reflector answer a check with state, on every VLAN.
func (s *Server) ReflectorSaysForTest(state refsession.State) {
	s.vlanInterface = func(port string, _ uint16) (vlanInterface, error) {
		return vlanInterface{name: port + ".vlan", on: true, hasAddress: true}, nil
	}
	s.checkReflector = func(context.Context, string, pairing.Code) (refsession.State, error) { return state, nil }
}

// PairSavedDeviceForTest pairs a saved device with a reflector that is not there and
// answers a check with state or err. It returns the reflector's fingerprint.
func (s *Server) PairSavedDeviceForTest(t testing.TB, id string, state refsession.State, err error) string {
	t.Helper()
	_, code, createErr := pairing.NewStore(t.TempDir(), s.stateTrust).Create("192.0.2.2:3842", 0)
	if createErr != nil {
		t.Fatal(createErr)
	}
	if saveErr := s.pairings.SaveDevice(id, code); saveErr != nil {
		t.Fatal(saveErr)
	}
	s.checkReflector = func(context.Context, string, pairing.Code) (refsession.State, error) { return state, err }
	return code.Fingerprint
}

// RunForTest runs one test against peer and returns what was recorded of it.
func (s *Server) RunForTest(t testing.TB, iface, peer, test string) runstore.Record {
	t.Helper()
	started, err := s.startRun(TestStartRequest{
		Interface: iface, Peer: peer, PeerPort: sessionPort, Tests: []TestStepRequest{{TestType: test}},
	}, requester{})
	if err != nil {
		t.Fatal(err)
	}
	record, err := s.awaitRun(t.Context(), started.SuiteID)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

// ForgetPairingForTest unpairs a saved device.
func (s *Server) ForgetPairingForTest(t testing.TB, id string) {
	t.Helper()
	if err := s.pairings.ForgetDevice(id); err != nil {
		t.Fatal(err)
	}
}

// RunsForTest is the run history.
func (s *Server) RunsForTest() *runstore.Store { return s.runs }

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
func (s *Server) StartDueCampaignsForTest(now time.Time) {
	s.startDueCampaigns(now)
}

// StartWhileForTest starts a scheduled campaign as the scheduler does, with
// meanwhile run while the start is in progress.
func (s *Server) StartWhileForTest(id string, meanwhile func()) error {
	s.campaignMu.Lock()
	defer s.campaignMu.Unlock()
	meanwhile()
	c, err := s.campaigns.Get(id)
	if err != nil {
		return err
	}
	_, err = s.startCampaign(c)
	return err
}

// UseSchedulerForTest replaces the background loops by one that looks at the
// start times once, at now, when it is told to stop.
func (s *Server) UseSchedulerForTest(ctx context.Context, now time.Time) {
	s.background = &BackgroundComponents{srv: s, workers: []backgroundWorker{{
		name: "last-look", run: func(ctx context.Context) { <-ctx.Done(); s.startDueCampaigns(now) },
	}}}
	s.background.Start(ctx)
}

// SetProbeTimeoutForTest changes how long a probe may take.
func (s *Server) SetProbeTimeoutForTest(d time.Duration) { s.probeTimeout = d }

// PairedDevicesForTest are the IDs that a pairing is kept for.
func (s *Server) PairedDevicesForTest() ([]string, error) { return s.pairings.Devices() }

// CampaignsForTest exposes the campaigns, to fill them faster than the API does.
func (s *Server) CampaignsForTest() *campaign.Store { return s.campaigns }
