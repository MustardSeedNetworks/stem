// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/daemonclient"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn/daemonconntest"
)

// fakeDaemon records the sequence of calls the CLI makes, which is the only
// way to prove the reflector was configured before it was started.
type fakeDaemon struct {
	mu       sync.Mutex
	calls    []string
	configs  []api.ReflectorConfig
	recorded api.ReflectorConfig // what the daemon starts at boot
	startReq api.TestStartRequest

	// started closes once the start request has been recorded, so a test
	// ends the watch loop after the run began rather than during it.
	started chan struct{}
}

func (d *fakeDaemon) record(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, path)
}

func (d *fakeDaemon) sequence() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.calls...)
}

func newFakeDaemonClient(t *testing.T) (*daemonclient.Client, *fakeDaemon) {
	t.Helper()

	daemon := &fakeDaemon{started: make(chan struct{})}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/csrf-token":
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "csrf-value"})
		case "/api/v1/reflector/config":
			if r.Method == http.MethodGet {
				_ = json.NewEncoder(w).Encode(daemon.recorded)
				return
			}
			daemon.record(r.URL.Path)
			body, _ := io.ReadAll(r.Body)
			var cfg api.ReflectorConfig
			_ = json.Unmarshal(body, &cfg)
			daemon.mu.Lock()
			daemon.configs = append(daemon.configs, cfg)
			daemon.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
		case "/api/v1/reflector/autostart":
			daemon.record(r.URL.Path)
			var req api.ReflectorAutostartRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			daemon.recorded.Autostart = req.Enabled
			_ = json.NewEncoder(w).Encode(daemon.recorded)
		case "/api/v1/test/start":
			daemon.record(r.URL.Path)
			body, _ := io.ReadAll(r.Body)
			daemon.mu.Lock()
			_ = json.Unmarshal(body, &daemon.startReq)
			daemon.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "started", "suiteId": "stem-fake-1"})
			close(daemon.started)
		case "/api/v1/test/stop":
			daemon.record(r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "stopped"})
		case "/api/v1/reflector/stats":
			daemon.record(r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"running": true, "packetsReceived": 5, "packetsReflected": 5,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	if err := daemonconntest.TryPublish(dir, daemonconn.Descriptor{
		URL: srv.URL, Token: "fake-token", TLSFingerprint: httpserver.Fingerprint(srv.Certificate().Raw),
	}); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	client, err := daemonclient.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return client, daemon
}

// The daemon refuses a configuration change while the reflector runs, so
// --at-boot must be recorded before the start.
func TestRunReflectorConfiguresBeforeStarting(t *testing.T) {
	client, daemon := newFakeDaemonClient(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cancelOnceStarted(daemon, cancel)

	out := captureStdout(t, func() {
		if err := runReflector(ctx, client, &reflectCmdArgs{
			iface: "eth0", profile: "netally", oui: "00:c0:17", atBoot: new(true),
		}); err != nil {
			t.Errorf("runReflector: %v", err)
		}
	})

	got := daemon.sequence()
	if len(got) < 2 || got[0] != "/api/v1/reflector/config" || got[1] != "/api/v1/test/start" {
		t.Fatalf("call sequence = %v, want config then start", got)
	}

	daemon.mu.Lock()
	defer daemon.mu.Unlock()
	if len(daemon.configs) != 1 {
		t.Fatalf("configs = %+v, want exactly one", daemon.configs)
	}
	cfg := daemon.configs[0]
	if cfg.OUIFilter != "00:c0:17" {
		t.Errorf("ouiFilter = %q, want 00:c0:17", cfg.OUIFilter)
	}
	if cfg.Profile != "netally" {
		t.Errorf("profile = %q, want netally", cfg.Profile)
	}
	// The NetAlly profile's own port, which CT307 reflects on.
	if cfg.PortFilter != 3842 {
		t.Errorf("portFilter = %d, want 3842", cfg.PortFilter)
	}
	if daemon.startReq.Interface != "eth0" {
		t.Errorf("start interface = %q, want eth0", daemon.startReq.Interface)
	}
	if !strings.Contains(out, "stem-fake-1") {
		t.Errorf("the run ID the daemon issued was not reported:\n%s", out)
	}
}

// Interrupting stops the daemon-owned reflector rather than just abandoning
// it, and reports the counters the daemon ends with.
func TestRunReflectorStopsTheDaemonRunOnInterrupt(t *testing.T) {
	client, daemon := newFakeDaemonClient(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cancelOnceStarted(daemon, cancel)

	out := captureStdout(t, func() {
		if err := runReflector(ctx, client, &reflectCmdArgs{iface: "eth0", profile: "netally"}); err != nil {
			t.Errorf("runReflector: %v", err)
		}
	})

	if !slices.Contains(daemon.sequence(), "/api/v1/test/stop") {
		t.Errorf("the reflector was never stopped in the daemon: %v", daemon.sequence())
	}
	if !strings.Contains(out, "Final Statistics") || !strings.Contains(out, "Packets Reflected: 5") {
		t.Errorf("final daemon counters were not reported:\n%s", out)
	}
}

// cancelOnceStarted ends the watch after the start response has reached the
// client, standing in for the operator's Ctrl+C.
func cancelOnceStarted(daemon *fakeDaemon, cancel context.CancelFunc) {
	<-daemon.started
	time.Sleep(50 * time.Millisecond)
	cancel()
}

// A reflector-only host is configured from a shell, not the web UI. --at-boot
// is what replaces the hand-written `stem reflect` systemd unit: it tells the
// daemon to bring this reflector up again after a reboot.
func TestRunReflectorAtBootPersistsTheRequest(t *testing.T) {
	client, daemon := newFakeDaemonClient(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cancelOnceStarted(daemon, cancel)

	captureStdout(t, func() {
		if err := runReflector(ctx, client, &reflectCmdArgs{
			iface: "eth0", profile: "netally", atBoot: new(true),
		}); err != nil {
			t.Errorf("runReflector: %v", err)
		}
	})

	daemon.mu.Lock()
	defer daemon.mu.Unlock()
	if len(daemon.configs) != 1 {
		t.Fatalf("configs = %+v, want exactly one", daemon.configs)
	}
	cfg := daemon.configs[0]
	if !cfg.Autostart {
		t.Error("--at-boot did not ask the daemon to autostart the reflector")
	}
	if cfg.Interface != "eth0" {
		t.Errorf("interface = %q, want eth0 — the daemon needs it to start without a request", cfg.Interface)
	}
}

// What starts at boot is changed only when --at-boot says so (stem#2566): it
// may have been set on the Reflector page, for another interface.
func TestRunReflectorStartAtBoot(t *testing.T) {
	recorded := api.ReflectorConfig{Interface: "eth1", Profile: "netally", Autostart: true}
	for _, tc := range []struct {
		name     string
		recorded api.ReflectorConfig
		args     []string
		calls    []string
		output   string
	}{
		{
			name: "no flag leaves it on", recorded: recorded,
			calls:  []string{"/api/v1/test/start"},
			output: "At boot:    on, eth1 with profile netally\n",
		},
		{
			name:   "no flag leaves it off",
			calls:  []string{"/api/v1/test/start"},
			output: "At boot:    off\n",
		},
		{
			name: "--at-boot records this reflector", recorded: recorded,
			args:   []string{"--at-boot"},
			calls:  []string{"/api/v1/reflector/config", "/api/v1/test/start"},
			output: "At boot:    on, eth0 with profile custom\n",
		},
		{
			name: "--at-boot=false turns it off", recorded: recorded,
			args:   []string{"--at-boot=false"},
			calls:  []string{"/api/v1/reflector/autostart", "/api/v1/test/start"},
			output: "At boot:    off\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, daemon := newFakeDaemonClient(t)
			daemon.recorded = tc.recorded
			parsed, _, err := parseReflectFlags(append(
				[]string{"-i", "eth0", "--profile", "custom", "--port", "4000", "--oui", "00:c0:17"}, tc.args...))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go cancelOnceStarted(daemon, cancel)

			out := captureStdout(t, func() {
				if runErr := runReflector(ctx, client, parsed); runErr != nil {
					t.Errorf("runReflector: %v", runErr)
				}
			})

			if got := daemon.sequence(); len(got) < len(tc.calls) || !slices.Equal(got[:len(tc.calls)], tc.calls) {
				t.Errorf("calls = %v, want %v first", got, tc.calls)
			}
			if !strings.Contains(out, tc.output) {
				t.Errorf("output lacks %q:\n%s", tc.output, out)
			}
			// The run has its own filters either way.
			want := api.ReflectorFilters{OUIFilter: "00:c0:17", PortFilter: 4000}
			if got := daemon.startReq.Reflector; got == nil || *got != want {
				t.Errorf("start filters = %+v, want %+v", got, want)
			}
		})
	}
}
