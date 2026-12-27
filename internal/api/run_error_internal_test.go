// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

func TestClassifyRunFailure(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantMsg  string // a substring of the message
		wantHint string // a substring of the hint
	}{
		{"bind conflict", errors.New("bind eth0: address already in use"), "already in use", ""},
		{"busy device", errors.New("pcap open eth0: device or resource busy"), "already in use", ""},
		{"raw socket denied", errors.New("socket(AF_PACKET): operation not permitted"), "privilege", ""},
		{"interface gone", errors.New("send on eth3: no such device"), "does not exist", ""},
		{"peer silent", errors.New("dial 10.44.40.23:862: i/o timeout"), "did not answer", ""},
		{"peer refusing", errors.New("connection refused"), "refused", ""},
		{
			"throughput search with nothing reflected",
			fmt.Errorf("benchmark test rfc2544_throughput failed: throughput test %w", dataplane.ErrNoFramesReturned),
			failed(i18n.NoReturn.Failure()).Message, "reflector",
		},
		{
			"nothing reflected, wrapped as text by a module",
			errors.New("back-to-back test " + dataplane.ErrNoFramesReturned.Error()),
			failed(i18n.NoReturn.Failure()).Message, "reflector",
		},
		{
			"throughput search lossy at every rate",
			errors.New("benchmark test rfc2544_throughput failed: " + dataplane.ErrThroughputNoPassingRate.Error()),
			failed(i18n.CriteriaNotMet.Failure()).Message, "criterion",
		},
		{
			"peer switched off",
			fmt.Errorf("configure measure dataplane: resolve next-hop MAC for 192.0.2.10: %w", dataplane.ErrNoNeighbor),
			failed(i18n.NoNeighbor.Failure()).Message, "switched on",
		},
		{
			"address on the VLAN taken",
			fmt.Errorf("use it on VLAN 100: %w", &dataplane.AddressTakenError{
				Address: netip.MustParseAddr("192.0.2.9"), User: net.HardwareAddr{2, 0, 0, 0, 0, 9},
			}),
			"192.0.2.9 is already in use on the VLAN: 02:00:00:00:00:09", "VLAN interface",
		},
		{
			"promiscuous mode refused", fmt.Errorf("%w: permission denied", dataplane.ErrNotPromiscuous),
			failed(i18n.NotPromiscuous.Failure()).Message, "VLAN interface",
		},
		{
			"nothing transmitted", dataplane.ErrY1564NothingTransmitted,
			failed(i18n.NothingSent.Failure()).Message, "MTU",
		},
		{
			"unrecognised",
			errors.New("unexpected EOF while reading frame 9"),
			failed(i18n.TestFailed.Failure()).Message,
			"stem logs",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyRunFailure(tc.err)
			if !strings.Contains(got.Message, tc.wantMsg) {
				t.Errorf("message = %q, want it to contain %q", got.Message, tc.wantMsg)
			}
			if got.Hint == "" {
				t.Errorf("hint is empty for %q: every failure names a next step", tc.err)
			}
			if !strings.Contains(got.Hint, tc.wantHint) {
				t.Errorf("hint = %q, want it to contain %q", got.Hint, tc.wantHint)
			}
		})
	}
}

func TestClassifyResultFailure(t *testing.T) {
	tests := []struct {
		name    string
		verdict modtypes.Verdict
		why     *i18n.Why
		want    runFailure
	}{
		{
			"criteria missed",
			modtypes.VerdictFail,
			new(i18n.ServiceMissed.Why()),
			failed(i18n.CriteriaNotMet.Failure()),
		},
		{
			"nothing transmitted",
			modtypes.VerdictError,
			new(i18n.StepNotSent.Why()),
			failed(i18n.NothingSent.Failure()),
		},
		{
			"nothing transmitted at one frame size", modtypes.VerdictError,
			&i18n.Why{Code: "step_not_sent", FrameSize: 1518},
			failed(i18n.NothingSent.Failure()),
		},
		{
			"nothing came back", modtypes.VerdictError, new(i18n.NothingReturned.Why()),
			failed(i18n.NoReturn.Failure()),
		},
		{
			"no trial ran", modtypes.VerdictError, new(i18n.NoTrials.Why()),
			failed(i18n.NothingSent.Failure()),
		},
		{"failed with no reason", modtypes.VerdictFail, nil, failed(i18n.CriteriaNotMet.Failure())},
		{"did not measure, for no known reason", modtypes.VerdictError, nil, failed(i18n.TestFailed.Failure())},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyResultFailure(tc.verdict, tc.why); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("classifyResultFailure(%q, %+v) = %+v, want %+v", tc.verdict, tc.why, got, tc.want)
			}
		})
	}
}

// An error nothing recognises is not echoed: its text can name sockets and
// internals, and the daemon log is where it belongs.
func TestClassifyRunFailureNeverEchoesUnrecognisedText(t *testing.T) {
	secret := "/var/run/stem-internal.sock state 0x7f"
	got := classifyRunFailure(errors.New("unexpected " + secret))
	if strings.Contains(got.Message+got.Hint, secret) {
		t.Errorf("classifyRunFailure echoed %q in %+v", secret, got)
	}
}

// recordStartFailure is the synchronous failure site — the one a
// reflector start reaches, which is the surface the UI headline belongs to.
func TestRecordStartFailureRecordsTheCause(t *testing.T) {
	SeedAdminForTest(t, "causeuser", "causepass123456")
	s := newTestServer(t)
	s.recordStartFailure(errors.New("socket(AF_PACKET): operation not permitted"), "reflector", testTypeReflect)
	stats := s.snapshotStats()
	if !strings.Contains(stats.ErrorMessage, "privilege") || stats.ErrorHint == "" {
		t.Errorf("stats error = %q / %q, want the privilege cause and a next step", stats.ErrorMessage, stats.ErrorHint)
	}
}

// The reflector's boot path records the cause too: an autostart that fails is
// precisely the case where nobody is watching the daemon log, and the operator
// meets the failure later through the UI.
func TestAutostartReflectorRecordsTheCause(t *testing.T) {
	s, _ := newReflectorStateServer(t)
	s.reflectorConfig = ReflectorConfig{
		Profile:   "netally",
		Interface: "stem-nonexistent-if0",
		Autostart: true,
	}

	s.autostartReflector(t.Context())

	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	if s.testStatus != statusError {
		t.Skipf("autostart reached %q on this host; the failure path is what this test covers", s.testStatus)
	}
	if s.testError.Message == "" || s.testError.Hint == "" {
		t.Errorf("testError = %+v after a failed autostart, want a cause and a next step", s.testError)
	}
}

// The asynchronous failure site is the run plan: a step whose executor
// returns an error must classify the cause the same way the synchronous
// reflector start does (#1251). Nothing drove this path before: the
// bookkeeping that WAS covered lived in the module-executor path deleted
// in #1332, which no production caller reached.
func TestPlanStepFailureRecordsTheCause(t *testing.T) {
	SeedAdminForTest(t, "runmodcauseuser", "runmodcausepass123")
	s := newTestServer(t)

	plan, err := newRunPlan("", TestStartRequest{
		Peer:  "198.51.100.7",
		Tests: []TestStepRequest{{TestType: "rfc2544_throughput"}},
	})
	if err != nil {
		t.Fatalf("newRunPlan: %v", err)
	}
	exec := &causeExecutor{err: errors.New("bind eth0: address already in use")}
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return exec, nil }, true
	}

	runID, beginErr := s.beginRunPlan(plan)
	if beginErr != nil {
		t.Fatalf("beginRunPlan: %v", beginErr)
	}
	s.runTestPlan(runID, "lo0")

	s.statsMu.RLock()
	status, cause, stepStatus := s.testStatus, s.testError, s.runPlan.Steps[0].Status
	s.statsMu.RUnlock()
	if status != statusError {
		t.Errorf("testStatus = %q, want %q", status, statusError)
	}
	if !strings.Contains(cause.Message, "already in use") || cause.Hint == "" {
		t.Errorf("testError = %+v, want the address-in-use cause and a next step", cause)
	}
	if stepStatus != stepFailed {
		t.Errorf("step status = %q, want %q", stepStatus, stepFailed)
	}
}

type causeExecutor struct {
	err error
	// missed is the first test's reason to fail, when it gets to measure.
	missed string
}

func (*causeExecutor) Close() {}

func (e *causeExecutor) Execute(string, *modtypes.TestConfig) (*modtypes.Result, error) {
	if reason := e.missed; reason != "" {
		e.missed = ""
		return &modtypes.Result{Verdict: modtypes.VerdictFail, Reason: reason}, nil
	}
	return nil, e.err
}

// An operator who looks for errors in the log must find Stem's own, not every
// reflector that was switched off.
func TestOnlyAFaultOfStemIsLoggedAsAnError(t *testing.T) {
	tests := []struct {
		name   string
		result *TestResultResponse
		err    error
		want   slog.Level
	}{
		{"the reflector does not answer", nil, errors.New("dial 10.44.40.23:862: i/o timeout"), slog.LevelWarn},
		{"no neighbor", nil, dataplane.ErrNoNeighbor, slog.LevelWarn},
		{"missed its criteria", &TestResultResponse{Verdict: modtypes.VerdictFail}, nil, slog.LevelWarn},
		{"an unknown cause", nil, errors.New("unexpected EOF while reading frame 9"), slog.LevelError},
		{"no result at all", nil, nil, slog.LevelError},
		{"no verdict", &TestResultResponse{Verdict: modtypes.VerdictError}, nil, slog.LevelError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			records := captureLogs(t)
			s := &Server{runPlan: &runPlan{Steps: []RunPlanStep{{TestType: "y1564"}}}}
			if s.finishPlanStep(0, 0, tt.result, tt.err) {
				t.Fatal("the run went on after a failed step")
			}
			for _, record := range records() {
				if record["msg"] == "Run plan step failed" {
					if record["level"] != tt.want.String() {
						t.Errorf("logged as %v, want %v", record["level"], tt.want)
					}
					return
				}
			}
			t.Error("the failed step is not in the log")
		})
	}
}

// recordOfFailedRun is what is stored of a run of one test that ended with cause.
func recordOfFailedRun(t *testing.T, cause error, config *TestConfig) runstore.Record {
	t.Helper()
	s := newTestServer(t)
	plan, err := newRunPlan("", TestStartRequest{
		Peer: "192.0.2.10", Tests: []TestStepRequest{{TestType: "rfc2544_latency", Config: config}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) { return &causeExecutor{err: cause}, nil }, true
	}
	runID, err := s.beginRunPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	s.runTestPlan(runID, "lo0")
	kept, err := json.Marshal(s.testResult)
	if err != nil {
		t.Fatal(err)
	}
	return runstore.Record{Result: kept}
}

// What failed is kept by its code, for whoever shows it later: the page, a campaign or a
// report. A cause that has no code keeps its text.
func TestARecordKeepsTheCodeOfAFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		config  *TestConfig
		failure *i18n.Failure
		message string
	}{
		"no answer": {
			err: dataplane.ErrNoFramesReturned, failure: &i18n.Failure{Code: "no_return"}, message: "The peer returned no frames.",
		},
		"no answer on a VLAN": {
			err: dataplane.ErrNoFramesReturned, config: onVLAN100(128),
			failure: &i18n.Failure{Code: "no_return_vlan", Values: map[string]any{"vlan": 100.0}}, message: "The peer returned no frames.",
		},
		"another device": {
			err:     sessionRefused(refsession.ErrOtherReflector, "192.0.2.10:3842"),
			failure: &i18n.Failure{Code: "other_reflector", Values: map[string]any{"address": "192.0.2.10"}},
			message: "The reflector at 192.0.2.10 is not the one you paired with.",
		},
		"the link fell": {
			err:     fellTo(linkspeed.Speed{Mbps: 1000}, 100),
			failure: &i18n.Failure{Code: "link_fell", Values: map[string]any{"from": 1000.0, "to": 100.0}},
			message: "The link speed fell from 1000 to 100 Mbps during the run.",
		},
		"the port is gone": {
			err:     fmt.Errorf("probe failed: UDP probe: %w", dataplane.ErrPortGone),
			failure: &i18n.Failure{Code: "port_gone"},
			message: "The test was not measured: this computer's port disappeared while the test ran.",
		},
		"the port is off": {
			err:     fmt.Errorf("probe failed: UDP probe: %w", dataplane.ErrPortOff),
			failure: &i18n.Failure{Code: "port_off"},
			message: "The test was not measured: this computer's port was turned off while the test ran.",
		},
		"the link was lost": {
			err:     fmt.Errorf("certify failed: %w", errors.Join(dataplane.ErrCancelled, dataplane.ErrLinkLost)),
			failure: &i18n.Failure{Code: "link_lost"},
			message: "The test was not measured: the link of this computer's port went down while the test ran. " +
				"The cable, the port or the device at the other end can be the cause.",
		},
		"Stem's program taken off": {
			err:     fmt.Errorf("probe failed: UDP probe: %w", dataplane.ErrProgramRemoved),
			failure: &i18n.Failure{Code: "program_removed"},
			message: "The test was not measured, because of this computer: " +
				"Stem's XDP program was taken off the port while the test ran.",
		},
		"the system's cause": {
			err: errors.New("bind eth0: address already in use"),
			failure: &i18n.Failure{Code: "os_address_in_use_unnamed", Values: map[string]any{
				"command": portOwnerCommand(runtime.GOOS, ""),
			}},
			message: "The address is already in use by another process.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			why := notPassedBecause(recordOfFailedRun(t, tc.err, tc.config))
			if why.Reason != "rfc2544_latency: "+tc.message || why.testType != "rfc2544_latency" {
				t.Errorf("a campaign gives %q for %q, want %q", why.Reason, why.testType, tc.message)
			}
			if !reflect.DeepEqual(why.Failure, tc.failure) {
				t.Errorf("the record has %+v, want %+v", why.Failure, tc.failure)
			}
		})
	}
}

func TestAStepKeepsWhatOnlyItsResultSays(t *testing.T) {
	for name, tc := range map[string]struct {
		verdict modtypes.Verdict
		said    string
		why     *i18n.Why
		want    *i18n.Failure
	}{
		"a cause with a code": {
			modtypes.VerdictError, "nothing came back", new(i18n.NothingReturned.Why()), &i18n.Failure{Code: "no_return"},
		},
		"a cause with none":   {modtypes.VerdictError, "the clock went backwards", nil, nil},
		"no cause at all":     {modtypes.VerdictError, "", nil, &i18n.Failure{Code: "test_failed"}},
		"a limit it exceeded": {modtypes.VerdictFail, "a limit was missed", new(i18n.ServiceMissed.Why()), nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := codeOfResult(&TestResultResponse{Verdict: tc.verdict, Error: tc.said},
				classifyResultFailure(tc.verdict, tc.why).Failure)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("the step keeps %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAStepKeepsWhatASizeBeforeAnUnknownErrorSaid(t *testing.T) {
	s := newTestServer(t)
	plan, err := newRunPlan("", TestStartRequest{Peer: "192.0.2.10", Tests: []TestStepRequest{
		{
			TestType: "rfc2544_latency",
			Config:   &TestConfig{RFC2544: &RFC2544TestConfig{Duration: 1, FrameSizes: []uint32{64, 128}}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.executorResolver = func(string) (executorFactory, bool) {
		return func(string) (testExecutor, error) {
			return &causeExecutor{err: errors.New("the clock went backwards"), missed: "too slow"}, nil
		}, true
	}
	runID, err := s.beginRunPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	s.runTestPlan(runID, "lo0")
	kept, err := json.Marshal(s.testResult)
	if err != nil {
		t.Fatal(err)
	}
	why, step := notPassedBecause(runstore.Record{Result: kept}), s.testResult.Steps[0]
	if step.Error != "frame size 64: too slow" || step.Failure != nil {
		t.Errorf("the step says %q and %+v, want what the size said", step.Error, step.Failure)
	}
	if !strings.Contains(why.Reason, "frame size 64: too slow") || why.Failure != nil {
		t.Errorf(
			"a campaign gives %q and %+v, want what the size said, and no code that hides it",
			why.Reason,
			why.Failure,
		)
	}
}

// The result says why by a code, which size it is about, and why it was ended early.
func TestAResultKeepsTheCodeOfItsReason(t *testing.T) {
	s := newTestServer(t)
	plan, err := newRunPlan("", TestStartRequest{Peer: "192.0.2.10", Tests: []TestStepRequest{
		{TestType: "rfc2544_latency"}, {TestType: "rfc2544_latency"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	runID, err := s.beginRunPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	judged := i18n.ServiceSentBelow(9.5, 10, false, 0)
	measured := frameSizeResults{worst: modtypes.VerdictPass}
	measured.add(frameRun{size: 64}, &modtypes.Result{Verdict: modtypes.VerdictPass})
	measured.add(frameRun{size: 128}, &modtypes.Result{
		Verdict: modtypes.VerdictInconclusive, Reason: judged.String(), Why: &judged,
	})
	s.finishPlanStep(runID, 0, measured.response(plan.Steps[0]), nil)
	why := s.runPlan.Steps[0].Result.Why
	if why == nil || why.Code != i18n.ServiceBelowTarget || why.FrameSize != 128 || why.Values["sent"] != 9.5 {
		t.Errorf("the step's result has %+v", why)
	}
	if judged.FrameSize != 0 {
		t.Error("the size's own reason was changed")
	}

	s.statsMu.Lock()
	s.cancelRunPlanLocked(i18n.RunRoleChanged.Cause())
	s.statsMu.Unlock()
	if end := s.testResult; end.Why == nil || !end.Why.Is(i18n.RunRoleChanged) || end.Message != end.Why.String() {
		t.Errorf("the ended run has %+v and %q", end.Why, end.Message)
	}
}

// A run that never got to a test has only its own error.
func TestARunThatCannotStartKeepsItsCode(t *testing.T) {
	s := newTestServer(t)
	s.recordStartFailure(dataplane.ErrNotPromiscuous, "reflector", "reflect")
	if want := (&i18n.Failure{Code: "not_promiscuous"}); !reflect.DeepEqual(s.testResult.Failure, want) {
		t.Errorf("the run has %+v, want %+v", s.testResult.Failure, want)
	}
}
