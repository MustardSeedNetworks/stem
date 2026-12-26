// SPDX-License-Identifier: BUSL-1.1

package servicetest_test

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
)

// verdictDataplane answers every runner with a result whose service verdict
// is pass, so a test flips one verdict and checks the executor reports it.
type verdictDataplane struct {
	y1564Config *dataplane.Y1564ConfigResult
	y1564Perf   *dataplane.Y1564PerfResult
	mefConfig   *dataplane.MEFConfigResult
	mefPerf     *dataplane.MEFPerfResult
}

var _ servicetest.ServiceDataplane = (*verdictDataplane)(nil)

func limits(state modtypes.MarkState) dataplane.ServiceMarks {
	mark := modtypes.Mark{State: state}
	return dataplane.ServiceMarks{Loss: mark, Delay: mark, DelayVariation: mark}
}

func passingDataplane() *verdictDataplane {
	d := &verdictDataplane{
		y1564Config: &dataplane.Y1564ConfigResult{ServiceID: 1},
		y1564Perf: &dataplane.Y1564PerfResult{
			ServiceID: 1,
			FramesTx:  1000,
			FramesRx:  1000,
			Limits:    limits(modtypes.Met),
		},
		mefConfig: &dataplane.MEFConfigResult{ServiceID: "evc-1", NumSteps: 4},
		mefPerf: &dataplane.MEFPerfResult{
			ServiceID: "evc-1",
			FramesTx:  1000,
			FramesRx:  1000,
			Limits:    limits(modtypes.Met),
		},
	}
	for i := range d.y1564Config.Steps {
		d.y1564Config.Steps[i].FramesTx, d.y1564Config.Steps[i].FramesRx = 1000, 1000
		d.mefConfig.Steps[i].FramesTx, d.mefConfig.Steps[i].FramesRx = 1000, 1000
		d.y1564Config.Steps[i].Limits, d.mefConfig.Steps[i].Limits = limits(modtypes.Met), limits(modtypes.Met)
	}
	return d
}

func (d *verdictDataplane) Configure(*dataplane.Config) error { return nil }

func (d *verdictDataplane) RunY1564ConfigTest(*dataplane.Y1564Service) (*dataplane.Y1564ConfigResult, error) {
	return d.y1564Config, nil
}

func (d *verdictDataplane) RunY1564PerfTest([]*dataplane.Y1564Service, uint32) ([]*dataplane.Y1564PerfResult, error) {
	return []*dataplane.Y1564PerfResult{d.y1564Perf}, nil
}

func (d *verdictDataplane) RunMEFConfigTest(*dataplane.MEFConfig) (*dataplane.MEFConfigResult, error) {
	return d.mefConfig, nil
}

func (d *verdictDataplane) RunMEFPerfTest(*dataplane.MEFConfig) (*dataplane.MEFPerfResult, error) {
	return d.mefPerf, nil
}

func (d *verdictDataplane) RunMEFFullTest(
	*dataplane.MEFConfig,
) (*dataplane.MEFConfigResult, *dataplane.MEFPerfResult, error) {
	return d.mefConfig, d.mefPerf, nil
}

func (d *verdictDataplane) Cancel()                     {}
func (d *verdictDataplane) Close()                      {}
func (*verdictDataplane) MarksSeen() modtypes.MarksSeen { return modtypes.MarksSeen{} }

func (d *verdictDataplane) PacketPath() (packetpath.PacketPath, bool) {
	return packetpath.PacketPath{}, false
}

// A service that misses its acceptance criteria is a failed test with its
// measurements attached, never a pass (#1463).
func TestExecuteReportsServiceVerdict(t *testing.T) {
	tests := []struct {
		name     string
		testType string
		fail     func(*verdictDataplane)
	}{
		{
			"y1564_config",
			"y1564_config",
			func(d *verdictDataplane) { d.y1564Config.Steps[3].Limits = limits(modtypes.NotMet) },
		},
		{"y1564_perf", "y1564_perf", func(d *verdictDataplane) { d.y1564Perf.Limits = limits(modtypes.NotMet) }},
		{
			"y1564 config half",
			"y1564",
			func(d *verdictDataplane) { d.y1564Config.Steps[3].Limits = limits(modtypes.NotMet) },
		},
		{"y1564 perf half", "y1564", func(d *verdictDataplane) { d.y1564Perf.Limits = limits(modtypes.NotMet) }},
		{
			"mef_config",
			"mef_config",
			func(d *verdictDataplane) { d.mefConfig.Steps[3].Limits = limits(modtypes.NotMet) },
		},
		{"mef_perf", "mef_perf", func(d *verdictDataplane) { d.mefPerf.Limits = limits(modtypes.NotMet) }},
		{"mef config half", "mef", func(d *verdictDataplane) { d.mefConfig.Steps[3].Limits = limits(modtypes.NotMet) }},
		{"mef perf half", "mef", func(d *verdictDataplane) { d.mefPerf.Limits = limits(modtypes.NotMet) }},
	}
	cfg := func() *modtypes.TestConfig {
		return &modtypes.TestConfig{Interface: "eth0", Duration: 1, Params: map[string]any{}}
	}

	for _, tt := range tests {
		t.Run(tt.name+" passes", func(t *testing.T) {
			result, err := servicetest.NewExecutorWithDataplane(passingDataplane()).Execute(tt.testType, cfg())
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if result.Verdict != modtypes.VerdictPass || result.Reason != "" {
				t.Errorf("passing service: verdict=%q reason=%q, want success and no error",
					result.Verdict, result.Reason)
			}
		})
		t.Run(tt.name+" fails", func(t *testing.T) {
			dp := passingDataplane()
			tt.fail(dp)
			result, err := servicetest.NewExecutorWithDataplane(dp).Execute(tt.testType, cfg())
			if err != nil {
				t.Fatalf("Execute: %v (a failed verdict is a result, not an execution error)", err)
			}
			if result.Verdict == modtypes.VerdictPass {
				t.Error("a service that failed its acceptance criteria reported success")
			}
			if result.Reason == "" {
				t.Error("a failed service carries no operator-facing error")
			}
			if result.Data == nil {
				t.Error("a failed service dropped its measurements")
			}
		})
	}
}

// A failed Y.1564 half that sent no frame measured nothing, and the failure
// says so instead of blaming the service's criteria (#1482).
func TestExecuteReportsAY1564HalfThatTransmittedNothing(t *testing.T) {
	tests := []struct {
		name     string
		testType string
		fail     func(*verdictDataplane)
		want     string
	}{
		{
			"config step sent nothing", "y1564_config",
			func(d *verdictDataplane) {
				d.y1564Config.Steps[3].Limits = limits(modtypes.NotMet)
				d.y1564Config.Steps[3].FramesTx = 0
			},
			dataplane.ErrY1564NothingTransmitted.Error(),
		},
		{
			"perf sent nothing", "y1564_perf",
			func(d *verdictDataplane) { d.y1564Perf.Limits = limits(modtypes.NotMet); d.y1564Perf.FramesTx = 0 },
			dataplane.ErrY1564NothingTransmitted.Error(),
		},
		{
			"full test, perf half sent nothing", "y1564",
			func(d *verdictDataplane) { d.y1564Perf.Limits = limits(modtypes.NotMet); d.y1564Perf.FramesTx = 0 },
			dataplane.ErrY1564NothingTransmitted.Error(),
		},
		{
			"config sent and missed its criteria", "y1564_config",
			func(d *verdictDataplane) { d.y1564Config.Steps[3].Limits = limits(modtypes.NotMet) },
			"the service did not meet its acceptance criteria",
		},
		{
			"full test, config sent and missed, perf passed", "y1564",
			func(d *verdictDataplane) { d.y1564Config.Steps[3].Limits = limits(modtypes.NotMet) },
			"the service did not meet its acceptance criteria",
		},
	}
	cfg := &modtypes.TestConfig{Interface: "eth0", Duration: 1, Params: map[string]any{}}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dp := passingDataplane()
			tt.fail(dp)
			result, err := servicetest.NewExecutorWithDataplane(dp).Execute(tt.testType, cfg)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if result.Verdict == modtypes.VerdictPass || result.Reason != tt.want {
				t.Errorf("verdict=%q reason=%q, want failure %q", result.Verdict, result.Reason, tt.want)
			}
		})
	}
}
