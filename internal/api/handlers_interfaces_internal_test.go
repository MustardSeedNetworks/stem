// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/ifpolicy"

	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/netif"
)

// approvalServer is a signed-in daemon with nothing approved, and an
// interface this host has.
func approvalServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}
	s, bearer := stepUpServer(t)
	s.interfaces = noInterfacesApproved(t)
	return s, bearer, ifaces[0].Name
}

func approvalBody(t *testing.T, name string) string {
	t.Helper()
	body, err := json.Marshal(InterfaceApprovalRequest{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func isApproved(t *testing.T, s *Server, name string) bool {
	t.Helper()
	approved, err := s.interfaces.IsApproved(name)
	if err != nil {
		t.Fatalf("IsApproved: %v", err)
	}
	return approved
}

func TestInterfacesListMarksEachApproval(t *testing.T) {
	s, bearer, name := approvalServer(t)
	list := func() map[string]bool {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/interfaces", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		var ifaces []netif.InterfaceInfo
		if err := json.Unmarshal(w.Body.Bytes(), &ifaces); err != nil {
			t.Fatal(err)
		}
		marked := map[string]bool{}
		for _, iface := range ifaces {
			marked[iface.Name] = iface.Approved
		}
		return marked
	}

	if list()[name] {
		t.Fatalf("%s is marked approved before any approval", name)
	}
	if _, err := s.interfaces.Approve(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	if !list()[name] {
		t.Fatalf("%s is not marked approved after its approval", name)
	}
}

func TestInterfaceApprovalNeedsAFreshStepUp(t *testing.T) {
	s, bearer, name := approvalServer(t)
	for _, header := range []string{"", "not-a-token"} {
		w := post(t, s, "/api/v1/interfaces/approvals", bearer, approvalBody(t, name),
			map[string]string{StepUpHeader: header})
		body := requireActionable(t, w, http.StatusForbidden, apierr.PermissionDenied)
		if body.Field != StepUpHeader {
			t.Fatalf("field = %q, want %s so the UI asks for the password", body.Field, StepUpHeader)
		}
		if isApproved(t, s, name) {
			t.Fatal("a refused request recorded an approval")
		}
	}
}

// One approval applies to the next run with no restart, and repeating it
// changes nothing.
func TestInterfaceApprovalAppliesAtOnce(t *testing.T) {
	records := captureLogs(t)
	s, bearer, name := approvalServer(t)
	if err := s.requireApprovedInterface(name); !isCode(err, apierr.InterfaceNotApproved) {
		t.Fatalf("before approval: %v, want %s", err, apierr.InterfaceNotApproved)
	}

	for _, want := range []ifpolicy.Outcome{ifpolicy.Added, ifpolicy.Present} {
		w := post(t, s, "/api/v1/interfaces/approvals", bearer, approvalBody(t, name),
			map[string]string{StepUpHeader: grantedToken(t, s, bearer)})
		if w.Code != http.StatusOK {
			t.Fatalf("approve: %d %s", w.Code, w.Body.String())
		}
		var resp InterfaceApprovalResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Name != name || resp.Outcome != string(want) {
			t.Fatalf("response = %+v, want %s %s", resp, name, want)
		}
	}
	if err := s.requireApprovedInterface(name); err != nil {
		t.Fatalf("after approval: %v", err)
	}

	audited := 0
	for _, record := range records() {
		if record["event"] == "interface.approved" {
			audited++
			if record["user"] != stepUpAdmin || record["interface"] != name {
				t.Fatalf("audit record %v does not name the administrator and the interface", record)
			}
		}
	}
	if audited != 2 {
		t.Fatalf("%d interface.approved records, want 2", audited)
	}
}

func TestInterfaceApprovalRefusesAnInterfaceTheHostLacks(t *testing.T) {
	s, bearer, _ := approvalServer(t)
	w := post(t, s, "/api/v1/interfaces/approvals", bearer, approvalBody(t, "stem-no-such-if0"),
		map[string]string{StepUpHeader: grantedToken(t, s, bearer)})
	requireActionable(t, w, http.StatusNotFound, apierr.InterfaceNotFound)
	if isApproved(t, s, "stem-no-such-if0") {
		t.Fatal("an interface the host lacks was approved")
	}
}

func TestTestStartRefusesAnUnapprovedInterface(t *testing.T) {
	s, bearer, name := approvalServer(t)
	body := fmt.Sprintf(`{"interface":%q,"peer":"192.0.2.1","tests":[{"testType":"rfc2544_throughput"}]}`, name)
	w := post(t, s, "/api/v1/test/start", bearer, body, nil)
	resp := requireActionable(t, w, http.StatusForbidden, apierr.InterfaceNotApproved)
	if resp.Field != "interface" {
		t.Fatalf("field = %q, want interface", resp.Field)
	}
	if !strings.Contains(resp.Hint, ifapproval.Command(name)) {
		t.Fatalf("hint %q does not name `%s`", resp.Hint, ifapproval.Command(name))
	}
}

// Every way an approval can fail ends in a next step; a daemon that cannot
// record approvals names the exact command.
func TestApprovalFailureNamesTheNextStep(t *testing.T) {
	s := newTestServer(t)
	refused := func(verdict ifpolicy.Verdict) error {
		return &ifpolicy.RefusedError{Reply: ifpolicy.Reply{Verdict: verdict, Message: "said no"}}
	}
	tests := []struct {
		name     string
		err      error
		wantCode apierr.Code
		wantHint string
	}{
		{"no helper", ifpolicy.ErrNeedsOperator, apierr.PermissionDenied, "stem interface approve eth1"},
		{
			"helper unavailable", fmt.Errorf("%w: %w", ifpolicy.ErrNeedsOperator, ifpolicy.ErrUnavailable),
			apierr.PermissionDenied, "stem interface approve eth1",
		},
		{"helper: no such interface", refused(ifpolicy.VerdictNotFound), apierr.InterfaceNotFound, ""},
		{
			"helper: untrusted file",
			refused(ifpolicy.VerdictUntrusted),
			apierr.ConfigInvalid,
			"Settings > Daemon > Interfaces",
		},
		{"helper: refused peer", refused(ifpolicy.VerdictRefused), apierr.Internal, "Choose the interface again"},
		{"malformed file", ifpolicy.ErrMalformed, apierr.ConfigInvalid, "one interface name per line"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var e *apierr.Error
			if !errors.As(s.approvalFailure("eth1", tc.err), &e) {
				t.Fatalf("approvalFailure(%v) is not an apierr", tc.err)
			}
			if e.Code != tc.wantCode {
				t.Fatalf("code = %s, want %s", e.Code, tc.wantCode)
			}
			if e.Hint == "" || !strings.Contains(e.Hint, tc.wantHint) {
				t.Fatalf("hint %q, want one containing %q", e.Hint, tc.wantHint)
			}
			if strings.Contains(e.Hint, "sudo") {
				t.Fatalf("hint %q sends a web UI operator to sudo", e.Hint)
			}
		})
	}
}

// The refusal sends people to the service log for the helper's reason, so it has to be there.
func TestTheHelpersReasonIsInTheLog(t *testing.T) {
	s := newTestServer(t)
	records := captureLogs(t)
	refused := &ifpolicy.RefusedError{Reply: ifpolicy.Reply{Verdict: ifpolicy.VerdictRefused, Message: "said no"}}

	w := httptest.NewRecorder()
	writeError(w, httptest.NewRequest(http.MethodPost, "/", nil), s.approvalFailure("eth1", refused))

	if strings.Contains(w.Body.String(), "said no") {
		t.Errorf("the answer has the helper's own words: %s", w.Body)
	}
	for _, record := range records() {
		if record["level"] == "ERROR" && strings.Contains(fmt.Sprint(record), "said no") {
			return
		}
	}
	t.Errorf("no error with the helper's reason in %v", records())
}

// Only the Linux package has the root helper to turn back on; everywhere the command
// remains.
func TestApprovalNeedsOperatorNamesTheHelperOnLinuxOnly(t *testing.T) {
	hint := approvalNeedsOperator("eth1").Hint
	if (runtime.GOOS == "linux") != strings.Contains(hint, ifapproval.SocketUnit) {
		t.Errorf("hint = %q on %s", hint, runtime.GOOS)
	}
	if !strings.Contains(hint, "`stem interface approve eth1`") {
		t.Errorf("hint = %q does not name the command", hint)
	}
}

func isCode(err error, code apierr.Code) bool {
	var e *apierr.Error
	return errors.As(err, &e) && e.Code == code
}

// The refusal sends the operator to the web UI first; the host command is the
// fallback for a host with no browser (msn-owner-decisions §29).
func TestInterfaceNotApprovedLeadsWithWebUI(t *testing.T) {
	err := interfaceNotApproved("eth0")
	if !strings.HasPrefix(err.Hint, "An administrator approves it once in the web UI") {
		t.Fatalf("hint = %q, want the web UI path first", err.Hint)
	}
	ui := strings.Index(err.Hint, "Settings > Daemon > Interfaces")
	cli := strings.Index(err.Hint, ifapproval.Command("eth0"))
	if ui < 0 || cli < ui {
		t.Fatalf("hint = %q, want Settings before the command", err.Hint)
	}
}

// The guard sits where each run opens the interface, so the reflector's
// autostart and a run plan's later steps cannot pass it either.
func TestRunsOpenOnlyApprovedInterfaces(t *testing.T) {
	s, _, name := approvalServer(t)
	released := false
	err := s.executeReflector(ReflectorConfig{Interface: name}, func() { released = true })
	if !isCode(err, apierr.InterfaceNotApproved) {
		t.Fatalf("reflector on an unapproved interface: %v, want %s", err, apierr.InterfaceNotApproved)
	}
	if !released {
		t.Fatal("a refused reflector kept the run lock")
	}

	s.UseTestExecutorResolver(func(string) (TestExecutorFactory, bool) {
		return func(string) (TestExecutor, error) {
			t.Fatal("the run plan opened an unapproved interface")
			return nil, nil
		}, true
	})
	step := RunPlanStep{Module: "benchmark", TestType: "rfc2544_throughput"}
	_, err = s.executePlanStep(t.Context(), &runPlan{}, name, step)
	if !isCode(err, apierr.InterfaceNotApproved) {
		t.Fatalf("run plan step on an unapproved interface: %v, want %s", err, apierr.InterfaceNotApproved)
	}
}

// The local CLI credential approves without a step-up, as it restarts
// without one: reading it already takes the daemon's account or root on the
// host (ADR-0013).
func TestInterfaceApprovalAcceptsTheLocalCredentialWithoutStepUp(t *testing.T) {
	s, _, name := approvalServer(t)
	local, err := s.sessions.IssueLocal(stepUpAdmin)
	if err != nil {
		t.Fatalf("IssueLocal: %v", err)
	}
	w := post(t, s, "/api/v1/interfaces/approvals", local.Token, approvalBody(t, name), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("approve with the local credential: %d %s", w.Code, w.Body.String())
	}
	if !isApproved(t, s, name) {
		t.Fatal("the local credential's approval was not recorded")
	}
}

// The speed decides what may be sent, so changing it is on record like an approval.
func TestEnteringALinkSpeedIsAudited(t *testing.T) {
	s, bearer, name := approvalServer(t)
	s.UseLineRateForTest(1e9)
	records := captureLogs(t)
	body := func(mbps float64) string { return fmt.Sprintf(`{"name":%q,"mbps":%g}`, name, mbps) }
	for mbps, want := range map[float64]int{100: http.StatusOK, 2000: http.StatusBadRequest} {
		if w := post(t, s, "/api/v1/interfaces/speed", bearer, body(mbps), nil); w.Code != want {
			t.Fatalf("%g Mbps: %d %s", mbps, w.Code, w.Body.String())
		}
	}
	var audited []map[string]any
	for _, record := range records() {
		if record["event"] == "interface.speed_changed" {
			audited = append(audited, record)
		}
	}
	if len(audited) != 1 || audited[0]["user"] != stepUpAdmin || audited[0]["interface"] != name ||
		audited[0]["mbps"] != 100.0 || audited[0]["client_ip"] == "" {
		t.Errorf("audit records = %v, want the one change, by whom and from where", audited)
	}
}
