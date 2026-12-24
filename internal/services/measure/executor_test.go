// SPDX-License-Identifier: BUSL-1.1

package measure_test

import (
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

type mockDataplane struct {
	configured *dataplane.Config
	probe      *dataplane.ProbeConfig
	result     *dataplane.ProbeResult
	err        error
}

func (m *mockDataplane) Configure(cfg *dataplane.Config) error {
	m.configured = cfg
	return nil
}

func (m *mockDataplane) RunProbeTest(cfg *dataplane.ProbeConfig) (*dataplane.ProbeResult, error) {
	m.probe = cfg
	return m.result, m.err
}

func (*mockDataplane) MarksSeen() modtypes.MarksSeen { return modtypes.MarksSeen{} }

func (*mockDataplane) PacketPath() (packetpath.PacketPath, bool) {
	return packetpath.PacketPath{}, false
}
func (*mockDataplane) Close() {}

func TestProbeSettingsReachTheDataplane(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  modtypes.TestConfig
		want dataplane.ProbeConfig
	}{
		{"none set", modtypes.TestConfig{}, dataplane.ProbeConfig{FrameSize: 128, Count: 10, IntervalMs: 100}},
		{
			"all set",
			modtypes.TestConfig{
				FrameSize: 512, Params: map[string]any{"count": uint32(20), "interval_ms": uint32(50)},
			},
			dataplane.ProbeConfig{FrameSize: 512, Count: 20, IntervalMs: 50},
		},
		{
			"zeros are unset",
			modtypes.TestConfig{Params: map[string]any{"count": uint32(0), "interval_ms": uint32(0)}},
			dataplane.ProbeConfig{FrameSize: 128, Count: 10, IntervalMs: 100},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dp := &mockDataplane{result: &dataplane.ProbeResult{FramesSent: 10, FramesReceived: 10}}
			tc.cfg.Peer = "192.0.2.1"
			if _, err := measure.NewExecutorWithDataplane(dp).Execute(measure.TestUDPProbe, &tc.cfg); err != nil {
				t.Fatal(err)
			}
			if *dp.probe != tc.want {
				t.Errorf("probe = %+v, want %+v", *dp.probe, tc.want)
			}
			if dp.configured.Peer != "192.0.2.1" {
				t.Errorf("peer = %q", dp.configured.Peer)
			}
		})
	}
}

func TestProbeVerdicts(t *testing.T) {
	broken := errors.New("socket closed")
	for _, tc := range []struct {
		name   string
		result *dataplane.ProbeResult
		err    error
		want   modtypes.Verdict
	}{
		{"some lost", &dataplane.ProbeResult{FramesSent: 10, FramesReceived: 9}, nil, modtypes.VerdictInconclusive},
		{"nothing back", &dataplane.ProbeResult{FramesSent: 10}, nil, modtypes.VerdictError},
		{"nothing sent", &dataplane.ProbeResult{}, nil, modtypes.VerdictError},
		{"dataplane error", nil, broken, modtypes.VerdictError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			executor := measure.NewExecutorWithDataplane(&mockDataplane{result: tc.result, err: tc.err})
			got, err := executor.Execute(measure.TestUDPProbe, &modtypes.TestConfig{})
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if got.Verdict != tc.want {
				t.Errorf("verdict = %q, want %q", got.Verdict, tc.want)
			}
		})
	}
}

func TestExecuteRefusesWhatItCannotRun(t *testing.T) {
	executor := measure.NewExecutorWithDataplane(&mockDataplane{})
	if _, err := executor.Execute("tsn_latency", &modtypes.TestConfig{}); err == nil {
		t.Error("another module's test ran")
	}
	if _, err := executor.Execute(measure.TestUDPProbe, nil); !errors.Is(err, modtypes.ErrInvalidConfig) {
		t.Errorf("no config: %v, want ErrInvalidConfig", err)
	}
}
