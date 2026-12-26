//go:build cgo && linux

package servicetest_test

import (
	"os"
	"os/exec"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/reflector/config"
	reflectordp "github.com/MustardSeedNetworks/stem/internal/reflector/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// Y.1564 through the executor the daemon runs, against a real reflector
// (#1411). Every daemon Y.1564 run used to fail -22 before sending a frame, and
// no test could see it: the C tests prepared their contexts by hand.
//
// The reflector answers at the other end of a virtual link, which only root can
// make: CI's root job runs these.
const (
	masterIface    = "stmsvc0"
	reflectorIface = "stmsvc1"
	reflectorMAC   = "02:57:45:4d:01:02"
	masterIP       = "10.251.33.1"
	reflectorIP    = "10.251.33.2"

	reflectorPort = 3842
	cirMbps       = 10.0
	frameSize     = 512
	// Preamble and inter-frame gap, which the dataplane's rate includes.
	wireOverhead = 20
)

func ip(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "ip", args...).CombinedOutput(); err != nil {
		t.Fatalf("ip %v: %v\n%s", args, err, out)
	}
}

// linkReflector starts a reflector at the far end of a new virtual link. It has no
// address there, so its neighbour entry is made by hand.
func linkReflector(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root to create a veth pair")
	}
	ip(t, "link", "add", masterIface, "address", "02:57:45:4d:01:01",
		"type", "veth", "peer", "name", reflectorIface, "address", reflectorMAC)
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", masterIface).Run() })
	ip(t, "addr", "add", masterIP+"/24", "dev", masterIface)
	ip(t, "link", "set", masterIface, "up")
	ip(t, "link", "set", reflectorIface, "up")
	ip(t, "neigh", "replace", reflectorIP, "lladdr", reflectorMAC, "dev", masterIface, "nud", "permanent")

	reflector, err := reflectordp.New(&config.Config{
		Interface:       reflectorIface,
		SignatureFilter: "all",
		Filtering:       config.FilterConfig{Port: reflectorPort},
		Reflection:      config.ReflectConfig{Mode: "all"},
		ForceAFPacket:   true,
		Tags:            vlantags.New(t.TempDir(), securedir.Options{}),
	})
	if err != nil {
		t.Fatalf("reflector: %v", err)
	}
	t.Cleanup(reflector.Close)
	if err = reflector.Start(); err != nil {
		t.Fatalf("start reflector: %v", err)
	}
	t.Cleanup(reflector.Stop)
}

func reflectedConfig(t *testing.T, params map[string]any) (string, *modtypes.TestConfig) {
	t.Helper()
	linkReflector(t)
	params["cir"] = cirMbps
	return masterIface, &modtypes.TestConfig{
		Interface: masterIface,
		Peer:      reflectorIP,
		PeerPort:  reflectorPort,
		FrameSize: frameSize,
		Params:    params,
	}
}

func execute(t *testing.T, testType string, iface string, cfg *modtypes.TestConfig) any {
	t.Helper()
	exec, err := servicetest.NewExecutor(iface)
	if err != nil {
		t.Fatalf("NewExecutor(%q): %v", iface, err)
	}
	defer exec.Close()

	result, err := exec.Execute(testType, cfg)
	if err != nil {
		t.Fatalf("Execute(%s): %v", testType, err)
	}
	return result.Data
}

func TestY1564ConfigReflectedEveryStep(t *testing.T) {
	iface, cfg := reflectedConfig(t, map[string]any{"config_duration_sec": uint32(1)})
	data, ok := execute(t, "y1564_config", iface, cfg).(*dataplane.Y1564ConfigResult)
	if !ok {
		t.Fatalf("y1564_config data is not a *Y1564ConfigResult")
	}

	want := [len(data.Steps)]float64{25, 50, 75, 100}
	for i, step := range data.Steps {
		t.Logf("step %d: %.0f%% CIR, tx %d, rx %d",
			step.Step, step.OfferedRatePct, step.FramesTx, step.FramesRx)
		if step.OfferedRatePct != want[i] {
			t.Errorf("step %d ran at %.0f%% of the CIR, want %.0f%%", i+1, step.OfferedRatePct, want[i])
		}
		if step.FramesRx == 0 {
			t.Errorf("step %d: the reflector returned no frames (tx %d)", i+1, step.FramesTx)
		}
		// One second at the step's share of the CIR: a step that ran for the
		// dataplane's default 60 s, or at the wrong rate, is far outside this.
		wantTx := cirMbps * 1e6 * want[i] / 100 / ((frameSize + wireOverhead) * 8)
		if tx := float64(step.FramesTx); tx < 0.9*wantTx || tx > 1.1*wantTx {
			t.Errorf("step %d sent %d frames, want about %.0f (1 s at %.0f%% of %.0f Mbps)",
				i+1, step.FramesTx, wantTx, want[i], cirMbps)
		}
		if i > 0 && step.FramesTx <= data.Steps[i-1].FramesTx {
			t.Errorf("step %d sent %d frames, no more than step %d's %d",
				i+1, step.FramesTx, i, data.Steps[i-1].FramesTx)
		}
	}
}

func TestY1564PerfReflected(t *testing.T) {
	iface, cfg := reflectedConfig(t, map[string]any{})
	cfg.Duration = 1
	data, ok := execute(t, "y1564_perf", iface, cfg).(*dataplane.Y1564PerfResult)
	if !ok {
		t.Fatalf("y1564_perf data is not a *Y1564PerfResult")
	}
	t.Logf("perf: tx %d, rx %d, FLR %.4f%%", data.FramesTx, data.FramesRx, data.FLRPct)
	if data.FramesRx == 0 {
		t.Errorf("the reflector returned no frames (tx %d)", data.FramesTx)
	}
}
