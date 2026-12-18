package hostready_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/hostready"
)

// A host with nothing to report: performance governor, shallow idle states,
// the unit's limits, the initial namespace and low coalescing.
func readyHost() hostready.Host {
	return hostready.Host{
		Linux:             true,
		Governor:          "performance",
		DeepestIdleExitUs: 2,
		InitialUserNS:     true,
		RTPrio:            10,
		MemlockUnlimited:  true,
		CoalesceRxUs:      map[string]int{"eth0": 20},
	}
}

func TestEvaluate(t *testing.T) {
	tests := []struct {
		name   string
		change func(*hostready.Host)
		want   []hostready.ItemID
		us     int
	}{
		{"ready host", func(*hostready.Host) {}, nil, 0},
		{"not Linux", func(h *hostready.Host) { *h = hostready.Host{} }, nil, 0},
		{
			"deep idle state", func(h *hostready.Host) { h.DeepestIdleExitUs = 85 },
			[]hostready.ItemID{hostready.PowerSaving},
			85,
		},
		{"saving governor, idle states unknown", func(h *hostready.Host) {
			h.Governor, h.DeepestIdleExitUs = "powersave", 0
		}, []hostready.ItemID{hostready.PowerSaving}, 0},
		{
			"saving governor, shallow idle states", func(h *hostready.Host) { h.Governor = "schedutil" },
			nil, 0,
		},
		{"container without rtprio or memlock", func(h *hostready.Host) {
			h.InitialUserNS, h.RTPrio, h.MemlockUnlimited, h.Memlock = false, 0, false, 64<<10
		}, []hostready.ItemID{
			hostready.UnprivilegedContainer, hostready.RealtimePriorityRefused, hostready.MemlockLow,
		}, 0},
		{
			"memlock just enough", func(h *hostready.Host) { h.MemlockUnlimited, h.Memlock = false, 16<<20 },
			nil, 0,
		},
		{
			"rtprio below the worker's priority", func(h *hostready.Host) { h.RTPrio = 9 },
			[]hostready.ItemID{hostready.RealtimePriorityRefused},
			0,
		},
		{
			"CAP_SYS_NICE lifts the rtprio limit", func(h *hostready.Host) { h.RTPrio, h.SysNice = 0, true },
			nil,
			0,
		},
		{
			"CAP_IPC_LOCK lifts the memlock limit", func(h *hostready.Host) {
				h.MemlockUnlimited, h.Memlock, h.IPCLock = false, 64<<10, true
			},
			nil,
			0,
		},
		{
			"interrupt coalescing", func(h *hostready.Host) { h.CoalesceRxUs["eth1"] = 112 },
			[]hostready.ItemID{hostready.InterruptCoalescing},
			112,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := readyHost()
			tt.change(&h)
			report := hostready.Evaluate(h)
			var got []hostready.ItemID
			for _, item := range report.Items {
				got = append(got, item.ID)
				if item.Detail == "" {
					t.Errorf("%s has no sentence", item.ID)
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("items = %v, want %v", got, tt.want)
			}
			if tt.us != 0 && report.Items[0].Microseconds != tt.us {
				t.Errorf("microseconds = %d, want %d", report.Items[0].Microseconds, tt.us)
			}
		})
	}
}

func TestEvaluateNamesTheInterface(t *testing.T) {
	h := readyHost()
	h.CoalesceRxUs = map[string]int{"eth2": 200, "eth1": 112, "eth0": 5}
	items := hostready.Evaluate(h).Items
	if len(items) != 2 || items[0].Interface != "eth1" || items[1].Interface != "eth2" {
		t.Fatalf("items = %+v, want eth1 then eth2", items)
	}
}

func TestReportIsNeverNull(t *testing.T) {
	if hostready.Evaluate(readyHost()).Items == nil {
		t.Error("a ready host must report an empty list, not null")
	}
}

func TestDetailHasNoCommand(t *testing.T) {
	h := readyHost()
	h.DeepestIdleExitUs, h.InitialUserNS, h.RTPrio, h.MemlockUnlimited = 85, false, 0, false
	h.CoalesceRxUs["eth1"] = 112
	for _, item := range hostready.Evaluate(h).Items {
		for _, cmd := range []string{"sudo", "ethtool", "cpupower", "prlimit", "lxc.", "incus", "sysctl"} {
			if strings.Contains(item.Detail, cmd) {
				t.Errorf("%s shows a command (%q): %s", item.ID, cmd, item.Detail)
			}
		}
	}
}
