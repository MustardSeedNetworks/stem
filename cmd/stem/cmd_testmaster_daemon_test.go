// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn/daemonconntest"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// sizeRecorder stands in for the dataplane and reports each frame size the
// daemon asks it to measure.
type sizeRecorder struct {
	sizes chan uint32
}

func (*sizeRecorder) Close() {}

func (r *sizeRecorder) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	r.sizes <- cfg.FrameSize
	return &modtypes.Result{TestType: testType, Verdict: modtypes.VerdictPass}, nil
}

// realDaemonClient serves a real api.Server — its handlers, its validation,
// its auth and CSRF — over TLS, with only the dataplane replaced, and returns
// a CLI client bound to it. The daemon is published where daemonclient.Discover
// looks, so `stem test` itself finds it too.
func realDaemonClient(t *testing.T, exec api.TestExecutor) (*daemonclient.Client, string) {
	t.Helper()
	const username, password = "cli-test", "cli-test-password-1412"
	dir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dir)
	seedAdmin(t, dir, username, password)

	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skip("no network interface available")
	}

	// The CLI's run reaches the daemon's approval gate: approve the host's
	// interfaces, as an administrator would have.
	interfaces := ifapproval.Own(filepath.Join(privateDir(t), ifapproval.FileName))
	for _, iface := range ifaces {
		if _, approveErr := interfaces.Approve(t.Context(), iface.Name); approveErr != nil {
			t.Fatalf("approve %s: %v", iface.Name, approveErr)
		}
	}
	s, err := api.NewServer(api.ListenAddr{Port: 8444}, interfaces)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	mgr, err := license.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	if result := mgr.StartTrial(); !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}
	s.UseLicenseForTest(mgr)
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	s.UseTestExecutorResolver(func(string) (api.TestExecutorFactory, bool) {
		return func(string) (api.TestExecutor, error) { return exec, nil }, true
	})

	login, _ := json.Marshal(map[string]string{"username": username, "password": password})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(login)))
	var session struct {
		Token string `json:"token"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &session) != nil || session.Token == "" {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}

	srv := httptest.NewTLSServer(s)
	t.Cleanup(srv.Close)
	if publishErr := daemonconntest.TryPublish(dir, daemonconn.Descriptor{
		URL: srv.URL, Token: session.Token, TLSFingerprint: httpserver.Fingerprint(srv.Certificate().Raw),
	}); publishErr != nil {
		t.Fatalf("Publish: %v", publishErr)
	}
	client, err := daemonclient.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return client, ifaces[0].Name
}

// `stem test -t rfc2544_throughput` with no other options is the first thing
// an operator runs. The daemon refused it outright because the CLI's request
// carried a Y.1564 block holding the 64-byte RFC 2544 size (stem#1412); the
// request now has to clear the daemon's own validation and the run has to
// measure that size.
func TestDefaultThroughputRunPassesTheDaemonsValidation(t *testing.T) {
	exec := &sizeRecorder{sizes: make(chan uint32, 16)}
	client, iface := realDaemonClient(t, exec)

	flags := parseTestFlagsOrFail(t, "-i", iface, "--peer", "192.0.2.1", "-t", "rfc2544_throughput")
	seconds, err := validateDuration(flags.duration)
	if err != nil {
		t.Fatalf("validateDuration: %v", err)
	}
	req := startRequest(t, flags, []string{flags.testTypes}, parseFrameSizes(flags.frameSizes), seconds)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, startErr := client.Start(ctx, req); startErr != nil {
		t.Fatalf("the daemon refused the CLI's default throughput run: %v", startErr)
	}

	select {
	case size := <-exec.sizes:
		if size != 64 {
			t.Errorf("first measured frame size = %d, want the 64-byte default", size)
		}
	case <-ctx.Done():
		t.Fatal("the run started but never reached the dataplane")
	}
}

// measuringExecutor stands in for the dataplane and reports one fixed rate.
type measuringExecutor struct{}

func (measuringExecutor) Close() {}

func (measuringExecutor) Execute(testType string, _ *modtypes.TestConfig) (*modtypes.Result, error) {
	return &modtypes.Result{
		TestType: testType,
		Verdict:  modtypes.VerdictPass,
		Data:     map[string]any{"maxRateMbps": 985.25},
	}, nil
}

// `stem test … --json > out.json` produced a file no JSON parser accepts: the
// banner and "Run … started" went to stdout ahead of the document
// (stem#1682). Stdout must hold the document alone, carrying the step's
// measurement, and the banner must still reach the operator on stderr.
func TestJSONOutputIsTheDocumentAlone(t *testing.T) {
	_, iface := realDaemonClient(t, measuringExecutor{})

	var err error
	var stdout string
	stderr := captureStderr(t, func() {
		stdout = captureStdout(t, func() {
			err = testCmd([]string{
				"-i", iface, "--peer", "192.0.2.1", "-t", "rfc2544_throughput",
				"-d", "1", "--frame-sizes", "64", "--json",
			})
		})
	})
	if err != nil {
		t.Fatalf("testCmd: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}

	var result api.TestResultResponse
	if decodeErr := json.Unmarshal([]byte(stdout), &result); decodeErr != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeErr, stdout)
	}
	if len(result.Steps) != 1 || result.Steps[0].Result == nil {
		t.Fatalf("result has no step result: %+v", result)
	}
	if !strings.Contains(stdout, `"maxRateMbps": 985.25`) {
		t.Errorf("the document is missing the step's measurement:\n%s", stdout)
	}
	if !strings.Contains(stderr, "Interface:    "+iface) || !strings.Contains(stderr, "started") {
		t.Errorf("the banner and progress must go to stderr; got:\n%s", stderr)
	}
}

// judgingExecutor reports one judgement for every test.
type judgingExecutor struct{ judgement modtypes.Judgement }

func (judgingExecutor) Close() {}

func (e judgingExecutor) Execute(testType string, _ *modtypes.TestConfig) (*modtypes.Result, error) {
	return &modtypes.Result{
		TestType: testType,
		Verdict:  e.judgement.Verdict,
		Reason:   reasonOf(e.judgement),
		Criteria: modtypes.Criteria{"maxLatencyNs": 1000000},
		Data:     map[string]any{"maxRateMbps": 985.25},
	}, nil
}

func reasonOf(j modtypes.Judgement) string {
	if j.Verdict == modtypes.VerdictPass {
		return ""
	}
	return j.Reason.String()
}

// The last lines of a run without a verdict say why, whether nothing could judge a test
// or this computer was too slow for it.
func TestARunWithoutAVerdictSaysWhy(t *testing.T) {
	for _, why := range []i18n.Why{i18n.NoCriteria.Why(), i18n.ServiceSentBelow(7.36, 7.5, true, 22)} {
		t.Run(string(why.Code), func(t *testing.T) {
			_, iface := realDaemonClient(t, judgingExecutor{modtypes.Inconclusive(why)})
			var err error
			said := captureStderr(t, func() {
				captureStdout(t, func() {
					err = testCmd([]string{"-i", iface, "--peer", "192.0.2.1", "-t", "tsn_latency", "-d", "1"})
				})
			})
			if got := exitCodeOf(err); got != runInconclusive {
				t.Errorf("exit = %d, want %d", got, runInconclusive)
			}
			want := "finished without a verdict.\n  tsn_latency: " + why.String() + "\n"
			if !strings.Contains(said, want) {
				t.Errorf("stderr =\n%s\nwant it to have\n%s", said, want)
			}
		})
	}
}

// A script reads the exit status, the JSON or the CSV. All three carry the
// module's verdict, and only an explicit pass exits 0 (#2494).
func TestEveryCLISurfaceCarriesTheVerdict(t *testing.T) {
	for _, tc := range []struct {
		judgement modtypes.Judgement
		exit      int
		status    string
	}{
		{modtypes.Pass(), exitOK, "passed"},
		{modtypes.Fail(i18n.ServiceMissed.Why()), exitError, "failed"},
		{modtypes.NotMeasured(i18n.NothingReturned.Why()), exitError, "failed"},
		{modtypes.Inconclusive(i18n.LimitNotJudged.Why()), runInconclusive, "inconclusive"},
	} {
		t.Run(string(tc.judgement.Verdict), func(t *testing.T) {
			_, iface := realDaemonClient(t, judgingExecutor{tc.judgement})
			run := func(format string) string {
				var err error
				var stdout string
				captureStderr(t, func() {
					stdout = captureStdout(t, func() {
						err = testCmd([]string{
							"-i", iface, "--peer", "192.0.2.1", "-t", "tsn_latency", "-d", "1", format,
						})
					})
				})
				if got := exitCodeOf(err); got != tc.exit {
					t.Errorf("%s exit = %d, want %d", format, got, tc.exit)
				}
				return stdout
			}

			var result api.TestResultResponse
			if err := json.Unmarshal([]byte(run("--json")), &result); err != nil {
				t.Fatalf("decode --json: %v", err)
			}
			if result.Verdict != tc.judgement.Verdict || result.Steps[0].Status != tc.status {
				t.Errorf("--json verdict %q, step %q; want %q, %q",
					result.Verdict, result.Steps[0].Status, tc.judgement.Verdict, tc.status)
			}

			want := "criteria.maxLatencyNs,linkSpeedMbps,linkSpeedSource,maxRateMbps,reason,status,testType,verdict\n1000000,1000,reported,985.25," + reasonOf(
				tc.judgement,
			) + "," +
				tc.status + ",tsn_latency," + string(
				tc.judgement.Verdict,
			)
			if got := strings.TrimSpace(run("--csv")); got != want {
				t.Errorf("--csv =\n%s\nwant\n%s", got, want)
			}
		})
	}
}
