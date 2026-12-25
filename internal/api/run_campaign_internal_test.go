// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// campaignServer is a server whose runs last until they are stopped.
func campaignServer(t *testing.T) (*Server, TestStartRequest) {
	t.Helper()
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	s := newTestServer(t)
	// Before the test's directory goes: a run still going would be saved into it.
	t.Cleanup(func() {
		s.stopRun(i18n.Cause{Reason: "the test is over"}, func(runOrigin) bool { return true })
		s.runWrites.Wait()
	})
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (testExecutor, error) {
			executor := &blockingCancelableExecutor{
				cancelled: make(chan struct{}), done: make(chan struct{}), started: make(chan struct{}),
			}
			t.Cleanup(executor.Cancel)
			return executor, nil
		}, true
	})
	return s, throughput(ifaces[0].Name, "192.0.2.10")
}

func wantCode(t *testing.T, what string, err error, want apierr.Code) {
	t.Helper()
	if refusal, ok := errors.AsType[*apierr.Error](err); !ok || refusal.Code != want {
		t.Errorf("%s = %v, want code %s", what, err, want)
	}
}

func TestACampaignKeepsTheRunsForItself(t *testing.T) {
	s, request := campaignServer(t)
	release, err := s.holdRuns("c-1")
	if err != nil {
		t.Fatal(err)
	}
	mine := requester{account: "admin", campaign: "c-1"}

	for range 2 { // with nothing running, and between two runs
		_, err = s.startRun(request, requester{account: "admin"})
		wantCode(t, "a manual start", err, apierr.SessionConflict)
		_, err = s.startRun(reflectorRun(request.Interface), requester{})
		wantCode(t, "a reflector start", err, apierr.SessionConflict)
		_, err = s.holdRuns("c-2")
		wantCode(t, "another campaign", err, apierr.SessionConflict)
		if _, lockErr := update.NewRunGuard(s.dataDir).Acquire(); !errors.Is(lockErr, update.ErrRunLockHeld) {
			t.Errorf("an update got the run lock: %v", lockErr)
		}

		started, startErr := s.startRun(request, mine)
		if startErr != nil {
			t.Fatalf("the campaign's own run: %v", startErr)
		}
		if !s.stopRun(i18n.Cause{Reason: "next"}, func(runOrigin) bool { return true }) {
			t.Fatal("there was no run to stop")
		}
		if _, waitErr := s.awaitRun(t.Context(), started.SuiteID); waitErr != nil {
			t.Fatal(waitErr)
		}
	}

	release()
	release() // a second call must not free what someone else holds by then
	if _, err = s.startRun(request, requester{account: "admin"}); err != nil {
		t.Errorf("a manual start after the campaign: %v", err)
	}
	_, err = s.holdRuns("c-3")
	wantCode(t, "a campaign during a run", err, apierr.SessionConflict)
}

func TestACampaignWaitsForAnUpdate(t *testing.T) {
	s, _ := campaignServer(t)
	installUpdate(t, s)
	_, err := s.holdRuns("c-1")
	wantCode(t, "holdRuns", err, apierr.Conflict)
	if s.campaign != "" {
		t.Errorf("the refused campaign %q holds the runs", s.campaign)
	}
}

func TestAwaitRun(t *testing.T) {
	s, request := campaignServer(t)
	started, err := s.startRun(request, requester{account: "admin"})
	if err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.awaitRun(cancelled, started.SuiteID); !errors.Is(err, context.Canceled) {
		t.Errorf("awaitRun with a cancelled context = %v", err)
	}

	waiting := make(chan error, 1)
	go func() {
		record, waitErr := s.awaitRun(t.Context(), started.SuiteID)
		if waitErr == nil && (record.ID != started.SuiteID || record.Status != statusCancelled) {
			waitErr = errors.New("the record is " + record.ID + " " + record.Status)
		}
		waiting <- waitErr
	}()
	s.stopRun(i18n.Cause{Reason: "the test stops it"}, func(runOrigin) bool { return true })
	if err = <-waiting; err != nil {
		t.Error(err)
	}

	// One that has ended is read from the history.
	record, err := s.awaitRun(t.Context(), started.SuiteID)
	if err != nil || record.Status != statusCancelled {
		t.Errorf("awaitRun after the end = %+v, %v", record.Run, err)
	}
	if _, err = s.awaitRun(t.Context(), "no-such-run"); err == nil {
		t.Error("awaitRun found a run that never was")
	}
}

func TestAProbeIsNotKept(t *testing.T) {
	s, request := campaignServer(t)
	started, err := s.startRun(request, requester{account: "admin", probe: true})
	if err != nil {
		t.Fatal(err)
	}
	s.stopRun(i18n.Cause{Reason: "enough"}, func(runOrigin) bool { return true })
	record, err := s.awaitRun(t.Context(), started.SuiteID)
	if err != nil || record.ID != started.SuiteID || record.Status != statusCancelled {
		t.Errorf("awaitRun = %+v, %v; want the record of the probe", record.Run, err)
	}
	if kept := s.runs.List(); len(kept) != 0 {
		t.Errorf("the history keeps the probe: %+v", kept)
	}
}
