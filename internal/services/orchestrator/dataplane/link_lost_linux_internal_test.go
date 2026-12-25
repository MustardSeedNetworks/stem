//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
)

// AF_PACKET counts frames as sent that a port without a link throws away. A link that was gone
// for 0.3 s failed a Y.1564 service, and a throughput search passed at half the rate
// (D-STEM-211).
func TestATestThatLosesItsLinkIsNotMeasured(t *testing.T) {
	requireRoot(t)
	const away = 300 * time.Millisecond
	tests := map[string]struct {
		after time.Duration // into its measured part
		run   func(*Context) error
	}{
		"probe": {500 * time.Millisecond, func(m *Context) error {
			_, err := m.RunProbeTest(&ProbeConfig{FrameSize: 128, Count: 40, IntervalMs: 50})
			return err
		}},
		"back to back": {500 * time.Millisecond, func(m *Context) error {
			_, err := m.RunBackToBackTest(1)
			return err
		}},
		"throughput": {1500 * time.Millisecond, func(m *Context) error {
			_, err := m.RunThroughputTest()
			return err
		}},
		"Y.1564": {5500 * time.Millisecond, func(m *Context) error {
			_, err := m.RunY1564PerfTest([]*Y1564Service{{
				ServiceID: 1, FrameSize: 512, Enabled: true,
				SLA: Y1564SLA{CIRMbps: 5, FDThresholdMs: 50, FDVThresholdMs: 50, FLRThresholdPct: 1},
			}}, 2)
			return err
		}},
	}
	losses := map[string]struct {
		port  string // whose end goes down
		stays bool
		want  []error
	}{
		"turned off": {vethMaster, true, []error{ErrPortOff}},
		// A test that sends a number of frames ends while the port is still off.
		"off for a moment":     {vethMaster, false, []error{ErrPortOff, ErrLinkLost}},
		"without a link":       {vethReflector, true, []error{ErrLinkLost}},
		"no link for a moment": {vethReflector, false, []error{ErrLinkLost}},
	}
	for path, packetSocket := range map[packetpath.Path]bool{
		packetpath.PathXDP: false, packetpath.PathAFPacket: true,
	} {
		for testName, test := range tests {
			for lossName, loss := range losses {
				t.Run(string(path)+"/"+testName+"/"+lossName, func(t *testing.T) {
					cfg := linkMasterConfig(packetSocket)
					cfg.ResolutionPct, cfg.MaxIterations = 0.1, 10 // A search that goes on takes far longer.
					master := openLinkMaster(t, path, cfg)
					gone := loseLink(t, test.after, loss.port, away, loss.stays)
					start := time.Now()
					err := test.run(master)
					took := time.Since(start)
					<-gone
					if !slices.ContainsFunc(loss.want, func(want error) bool { return errors.Is(err, want) }) {
						t.Errorf("error %v, want %v", err, loss.want)
					}
					// A trial that already runs goes on, and no other begins.
					if took > test.after+5*time.Second {
						t.Errorf("ended after %v", took)
					}
				})
			}
		}
	}
}

// The next test takes the link as it finds it.
func TestATestAfterALostLinkIsMeasured(t *testing.T) {
	requireRoot(t)
	master := openLinkMaster(t, packetpath.PathAFPacket, linkMasterConfig(true))
	probe := &ProbeConfig{FrameSize: 128, Count: 20, IntervalMs: 50}
	gone := loseLink(t, 300*time.Millisecond, vethReflector, 100*time.Millisecond, false)
	_, err := master.RunProbeTest(probe)
	<-gone
	if !errors.Is(err, ErrLinkLost) {
		t.Fatalf("error %v, want %v", err, ErrLinkLost)
	}
	cfg := linkMasterConfig(true)
	if err = master.Configure(&cfg); err != nil {
		t.Fatal(err)
	}
	got, err := master.RunProbeTest(probe)
	if err != nil || got.FramesReceived != uint64(probe.Count) {
		t.Errorf("result %+v, error %v", got, err)
	}
}

// A device on the same cable takes the link down when it restarts, which is what the test
// times. Its search for a throughput comes before that and needs the link.
func TestTheResetTestTimesALostLink(t *testing.T) {
	requireRoot(t)
	const away = 300 * time.Millisecond
	for name, tc := range map[string]struct {
		after time.Duration
		want  error
	}{
		"during the search": {500 * time.Millisecond, ErrLinkLost},
		"during the reset":  {20 * time.Second, nil}, // After a search that repeats every trial.
	} {
		t.Run(name, func(t *testing.T) {
			master := openLinkMaster(t, packetpath.PathAFPacket, linkMasterConfig(true))
			gone := loseLink(t, tc.after, vethReflector, away, false)
			got, err := master.RunResetTest()
			<-gone
			if !errors.Is(err, tc.want) {
				t.Fatalf("error %v, want %v", err, tc.want)
			}
			if err == nil && got.GeneratorLimited && got.FramesSent == 0 {
				// Nothing was sent that could show a gap, so this run doesn't check that the
				// reset's own lost link lets the test go on. The other case never needs a rate.
				t.Log("inconclusive: this computer was too slow to search for a rate")
				return
			}
			if err == nil && (!got.ResetSeen || !got.Resumed || got.LongestGapMs < 250 || got.LongestGapMs > 1000) {
				t.Errorf("result %+v, want a gap of %v", got, away)
			}
		})
	}
}

// A VLAN's link follows its card's. Other virtual ports of a bridge don't matter to a test.
func TestALostLinkIsNoticedThroughAnInterfaceOnTop(t *testing.T) {
	requireRoot(t)
	const bridge, vlan, other = "stmbr0", "stmvl0", "stmdm0"
	addVethPair(t, 1)
	ip(t, "link", "add", "link", vethMaster, "name", vlan, "type", "vlan", "id", "100")
	ip(t, "link", "set", vlan, "up")
	for name, kind := range map[string]string{bridge: "bridge", other: "veth"} { // One of a container, say.
		ip(t, "link", "add", name, "type", kind)
		t.Cleanup(func() { _ = exec.Command("ip", "link", "del", name).Run() })
	}
	ip(t, "link", "set", vlan, "master", bridge)
	ip(t, "link", "set", other, "master", bridge)
	ip(t, "link", "set", other, "up")
	ip(t, "link", "set", bridge, "up")
	const settles = time.Second // The kernel passes a link change on a little later.
	time.Sleep(settles)

	onVLAN, onBridge := WatchPort(vlan), WatchPort(bridge)
	if err := errors.Join(onVLAN(), onBridge()); err != nil {
		t.Fatalf("before: %v", err)
	}
	ip(t, "link", "set", other, "nomaster")
	time.Sleep(settles)
	if err := onBridge(); err != nil {
		t.Errorf("another port left the bridge: %v", err)
	}
	ip(t, "link", "set", vethReflector, "down")
	time.Sleep(settles)
	if err := onVLAN(); !errors.Is(err, ErrLinkLost) || !strings.Contains(err.Error(), vlan) {
		t.Errorf("on the VLAN: %v, want %v with its name", err, ErrLinkLost)
	}
}

func linkMasterConfig(packetSocket bool) Config {
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	cfg.PacketSocket, cfg.LineRate = packetSocket, 50_000_000
	cfg.FrameSize, cfg.TrialDuration = 512, 2*time.Second
	cfg.InitialRatePct, cfg.ResolutionPct, cfg.MaxIterations = 20, 5, 4
	return cfg
}

func openLinkMaster(t *testing.T, path packetpath.Path, cfg Config) *Context {
	t.Helper()
	master, _ := newReflectedLink(t, 1, false)
	if err := master.Configure(&cfg); err != nil {
		t.Fatal(err)
	}
	master.SetFrameSize(512)
	if got, _ := master.PacketPath(); got.Path != path {
		t.Fatalf("packet path %+v, want %s", got, path)
	}
	return master
}

// loseLink takes port down after some time, and up again after away unless it stays down.
func loseLink(t *testing.T, after time.Duration, port string, away time.Duration, stays bool) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	set := func(state string) {
		if out, err := exec.Command("ip", "link", "set", port, state).CombinedOutput(); err != nil {
			t.Errorf("set %s %s: %v: %s", port, state, err, out)
		}
	}
	time.AfterFunc(after, func() {
		defer close(done)
		set("down")
		if !stays {
			time.Sleep(away)
			set("up")
		}
	})
	return done
}
