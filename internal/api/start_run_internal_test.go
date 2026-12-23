// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

func throughput(iface, peer string) TestStartRequest {
	return TestStartRequest{
		Interface: iface, Peer: peer, Tests: []TestStepRequest{{TestType: "rfc2544_throughput"}},
	}
}

// TestStartRunRefusesAsTheAPIDoes starts the same run over HTTP and from Go:
// a caller in the daemon must not get past a check, nor meet another reason.
func TestStartRunRefusesAsTheAPIDoes(t *testing.T) {
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	iface := ifaces[0].Name
	const peer = "192.0.2.10"
	small := throughput(iface, peer)
	fast := throughput(iface, peer)
	fast.Tests[0] = TestStepRequest{
		TestType: "y1564_config",
		Config:   &TestConfig{Y1564: &Y1564TestConfig{CIR: 5000, FrameSizes: []uint32{512}}},
	}
	small.Tests[0].Config = &TestConfig{Y1564: &Y1564TestConfig{FrameSizes: []uint32{20}}}

	for name, tc := range map[string]struct {
		request TestStartRequest
		prepare func(t *testing.T, s *Server)
		want    apierr.Code
	}{
		"no test":            {request: TestStartRequest{Interface: iface, Peer: peer}, want: apierr.InvalidInput},
		"unknown test":       {request: TestStartRequest{Tests: []TestStepRequest{{TestType: "x"}}}, want: apierr.InvalidInput},
		"frame too small":    {request: small, want: apierr.InvalidInput},
		"no interface":       {request: throughput("", peer), prepare: selectNoInterface, want: apierr.InvalidInput},
		"interface missing":  {request: throughput("stem-nonexistent-if0", peer), want: apierr.InterfaceNotFound},
		"no peer":            {request: throughput(iface, " "), want: apierr.InvalidInput},
		"no license":         {request: throughput(iface, peer), prepare: dropLicense, want: apierr.Precondition},
		"no dataplane":       {request: throughput(iface, peer), prepare: dropDataplane, want: apierr.Precondition},
		"not approved":       {request: throughput(iface, peer), prepare: dropApprovals, want: apierr.InterfaceNotApproved},
		"CIR above the line": {request: fast, prepare: gigabitLine, want: apierr.InvalidInput},
		"update installing":  {request: throughput(iface, peer), prepare: installUpdate, want: apierr.Conflict},
		"reflector, update":  {request: reflectorRun(iface), prepare: installUpdate, want: apierr.Conflict},
		"already running":    {request: throughput(iface, peer), prepare: holdRun, want: apierr.SessionConflict},
		"reflector, running": {request: reflectorRun(iface), prepare: holdRun, want: apierr.SessionConflict},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t)
			s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
			if tc.prepare != nil {
				tc.prepare(t, s)
			}
			_, startErr := s.startRun(tc.request, requester{})
			var refusal *apierr.Error
			if !errors.As(startErr, &refusal) || refusal.Code != tc.want {
				t.Fatalf("startRun = %v, want code %s", startErr, tc.want)
			}

			body, encodeErr := json.Marshal(tc.request)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			w := httptest.NewRecorder()
			s.handleTestStart(w, httptest.NewRequest(http.MethodPost, "/api/v1/test/start", bytes.NewReader(body)))
			var answer struct {
				Code    apierr.Code `json:"code"`
				Message string      `json:"message"`
				Hint    string      `json:"hint"`
				Field   string      `json:"field"`
			}
			if decodeErr := json.Unmarshal(w.Body.Bytes(), &answer); decodeErr != nil {
				t.Fatalf("answer %s: %v", w.Body, decodeErr)
			}
			if answer.Code != refusal.Code || answer.Message != refusal.Message ||
				answer.Hint != refusal.Hint || answer.Field != refusal.Field {
				t.Errorf("the API answers %+v\nand startRun   %+v", answer, refusal)
			}
		})
	}
}

func reflectorRun(iface string) TestStartRequest {
	return TestStartRequest{Interface: iface, Tests: []TestStepRequest{{TestType: testTypeReflect}}}
}

func selectNoInterface(_ *testing.T, s *Server) { s.selectedIface = "" }

func gigabitLine(_ *testing.T, s *Server) {
	s.UseLineRateForTest(1e9)
}

// installUpdate holds the run lock as `stem update` does.
func installUpdate(t *testing.T, s *Server) {
	t.Helper()
	release, err := update.NewRunGuard(s.dataDir).Acquire()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
}

func dropLicense(t *testing.T, s *Server) {
	t.Helper()
	manager, err := license.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.licenseManager = manager
}

func dropDataplane(_ *testing.T, s *Server) {
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return false, "No dataplane in this build." })
}

func dropApprovals(t *testing.T, s *Server) {
	t.Helper()
	s.interfaces = noInterfacesApproved(t)
}

func holdRun(t *testing.T, s *Server) {
	t.Helper()
	if _, err := s.beginTestRun(testTypeReflect, moduleReflector); err != nil {
		t.Fatal(err)
	}
}

// TestStartRunRecordsWhoAsked runs a test from Go to its end.
func TestStartRunRecordsWhoAsked(t *testing.T) {
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	s := newTestServer(t)
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) { return nil, errors.New("no executor here") }, true
	})
	started, err := s.startRun(throughput(ifaces[0].Name, "192.0.2.10"), requester{account: "scheduler"})
	if err != nil {
		t.Fatal(err)
	}
	waitForTestStatus(t, s, statusError)
	runs := s.runs.List()
	if len(runs) != 1 || runs[0].ID != started.SuiteID || runs[0].StartedBy != "scheduler" {
		t.Errorf("history = %+v, want run %s started by scheduler", runs, started.SuiteID)
	}
}
