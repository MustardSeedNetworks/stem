// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// stopTest is a Stop pressed on the page, and its status.
func stopTest(s *Server) int {
	w := httptest.NewRecorder()
	s.handleTestStop(w, httptest.NewRequest(http.MethodPost, "/api/v1/test/stop", http.NoBody))
	return w.Code
}

// slowReflector takes longer to answer than a stopped run may last.
type slowReflector struct{ asked chan struct{} }

func (r slowReflector) wait(ctx context.Context) error {
	r.asked <- struct{}{}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return nil
	}
}

// Whatever a test still waits for from its reflector, a Stop ends the run there: the
// test never starts, and the next run need not wait for the reflector either.
func TestAStopWhileATestOpensEndsTheRun(t *testing.T) {
	var testTypes []string
	for _, module := range services.GetAllModules() {
		if _, measures := services.Factory(module.Name()); measures {
			testTypes = append(testTypes, module.TestTypes()...)
		}
	}
	if len(testTypes) < 20 {
		t.Fatalf("only %v", testTypes)
	}
	d := savedTwoDevices(t)
	s, slow := d.s, slowReflector{asked: make(chan struct{}, 1)}
	var ran atomic.Int32
	s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) { return stepExecutor{step: func() { ran.Add(1) }}, nil }, true
	})
	ready := refsession.State{Running: true, LinkMbps: 1e5}

	proving := func(testType string) {
		s.checkReflector = func(ctx context.Context, _ string, _ pairing.Code) (refsession.State, error) {
			return ready, slow.wait(ctx)
		}
		assertStopped(t, d, slow, testType, "its reflector proves itself")
	}
	opening := func(testType string) {
		s.checkReflector = func(context.Context, string, pairing.Code) (refsession.State, error) { return ready, nil }
		s.reflectorSession = func(
			ctx context.Context, _ runDevice, _ string, _ *modtypes.TestConfig,
		) (pairedSession, error) {
			return grantedSession{}, slow.wait(ctx)
		}
		assertStopped(t, d, slow, testType, "its session opens")
	}
	for _, testType := range testTypes {
		if testType != certify.TestTCPThroughput { // Its session is its proof.
			proving(testType)
		}
		if certify.NeedsPairing(testType) {
			opening(testType)
		}
	}
	if n := ran.Load(); n != 0 {
		t.Errorf("%d tests started after they were stopped", n)
	}
}

// assertStopped starts a test, stops it while it waits for slow, and looks at what is left.
func assertStopped(t *testing.T, d *twoDevices, slow slowReflector, testType, while string) {
	t.Helper()
	started, err := d.s.startRun(TestStartRequest{
		Interface: d.iface, Peer: d.oslo.Address, PeerPort: d.oslo.Port,
		Tests: []TestStepRequest{{TestType: testType}, {TestType: testType}},
	}, requester{account: "admin"})
	if err != nil {
		t.Fatalf("%s: %v", testType, err)
	}
	<-slow.asked
	if code := stopTest(d.s); code != http.StatusOK {
		t.Errorf("%s: stop while %s: status %d", testType, while, code)
	}
	eventually(t, testType+" still holds the link after a stop while "+while, func() bool { return !d.s.runActive() })
	var record runstore.Record
	eventually(t, testType+" is not in the history", func() bool {
		record, err = d.s.runs.Get(started.SuiteID)
		return err == nil
	})
	if record.Status != statusCancelled || record.Verdict != string(modtypes.VerdictInconclusive) {
		t.Errorf("%s: stored as %s %s, want it stopped", testType, record.Status, record.Verdict)
	}
}

// Between two tests of a campaign nothing runs, and a Stop or a change of the role
// still ends it: the next device is not tested.
func TestAStopBetweenACampaignsTestsEndsIt(t *testing.T) {
	for what, stop := range map[string]func(*Server) int{
		"a stop": stopTest,
		"another role": func(s *Server) int {
			w := httptest.NewRecorder()
			s.handleModeUpdate(w, httptest.NewRequest(
				http.MethodPut, "/api/v1/mode", strings.NewReader(`{"mode":"reflector"}`)))
			return w.Code
		},
	} {
		t.Run(what, func(t *testing.T) {
			s, request := campaignServer(t)
			s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
				return func(string) (testExecutor, error) {
					t.Error("a test started after the stop")
					return unkeepable{}, nil
				}, true
			})
			// The test before this one still has the link, so the campaign waits.
			letGo, err := s.holdRunLock()
			if err != nil {
				t.Fatal(err)
			}
			defer letGo()
			if _, err = s.launchCampaign(&campaignRun{
				s: s, c: savedCampaign(t, s, "PAUSED"), request: request, by: requester{campaign: "PAUSED"},
			}); err != nil {
				t.Fatal(err)
			}
			if code := stop(s); code != http.StatusOK {
				t.Errorf("status %d, want 200", code)
			}
			c, err := s.campaigns.Get("PAUSED")
			if err != nil || c.Status != campaign.Cancelled || c.Devices[0].State != campaign.NotRun {
				t.Errorf("campaign = %s %+v, %v; want it cancelled", c.Status, c.Devices, err)
			}
		})
	}
}
