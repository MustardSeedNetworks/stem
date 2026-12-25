// SPDX-License-Identifier: BUSL-1.1

package measure

import (
	"cmp"
	"fmt"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// Defaults for a run that sets none, as in the web UI.
const (
	defaultFrameSize  = 128 // the payload needs 70
	defaultCount      = 10
	defaultIntervalMs = 100
)

// Executor wraps the Measure module with test execution capability.
// The probe runs via the dataplane on supported platforms.
type Executor struct {
	*Module

	dp ProbeDataplane
}

// NewExecutor creates a new Measure executor backed by the real cgo
// dataplane for the given interface.
//
// This is the production constructor. Tests that want to exercise the
// executor's dispatch logic without invoking the real C dataplane should
// use NewExecutorWithDataplane and pass a mock that satisfies
// ProbeDataplane.
func NewExecutor(iface string) (*Executor, error) {
	ctx, err := dataplane.NewContext(iface)
	if err != nil {
		return nil, fmt.Errorf("failed to create dataplane context: %w", err)
	}

	return &Executor{
		Module: New(),
		dp:     ctx,
	}, nil
}

// NewExecutorWithDataplane creates a Measure executor backed by any
// implementation of ProbeDataplane.
//
// Production callers should use NewExecutor; this constructor exists to
// allow tests to inject a mock dataplane.
func NewExecutorWithDataplane(dp ProbeDataplane) *Executor {
	return &Executor{
		Module: New(),
		dp:     dp,
	}
}

// SupportsExecution returns true as Measure can accept execution requests.
func (e *Executor) SupportsExecution() bool {
	return true
}

// Close releases any resources.
func (e *Executor) Close() {
	if e.dp != nil {
		e.dp.Close()
	}
}

// Cancel requests cancellation of the active dataplane test.
func (e *Executor) Cancel() {
	if cancellable, ok := e.dp.(interface{ Cancel() }); ok {
		cancellable.Cancel()
	}
}

// Execute runs the UDP probe.
func (e *Executor) Execute(testType string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	if !e.CanRun(testType) {
		return nil, fmt.Errorf("measure module cannot run test type: %s", testType)
	}

	if cfg == nil {
		return nil, modtypes.ErrInvalidConfig
	}

	if e.dp == nil {
		err := fmt.Errorf("%w: executor has no dataplane", modtypes.ErrInvalidConfig)
		return modtypes.NewErrorResult(testType, ModuleName, err), err
	}
	dpCfg := dataplane.PeerConfig(cfg.Interface, cfg.Peer, cfg.PeerPort)
	dpCfg.LineRate, dpCfg.VLAN, dpCfg.DSCP = cfg.LinkBps, cfg.VLAN, cfg.DSCP
	dpCfg.PacketSocket = cfg.PacketSocket
	if err := e.dp.Configure(&dpCfg); err != nil {
		return modtypes.NewErrorResult(testType, ModuleName, err),
			fmt.Errorf("configure measure dataplane: %w", err)
	}

	data, runErr := e.dp.RunProbeTest(buildProbeConfig(cfg))
	if runErr != nil {
		return modtypes.NewErrorResult(testType, ModuleName, runErr),
			fmt.Errorf("measure %s failed: %w", testType, runErr)
	}
	return modtypes.NewResult(testType, ModuleName, nil, data).WithMarks(cfg, e.dp.MarksSeen()), nil
}

// buildProbeConfig applies the defaults to whatever cfg leaves at 0.
func buildProbeConfig(cfg *modtypes.TestConfig) *dataplane.ProbeConfig {
	return &dataplane.ProbeConfig{
		FrameSize:  cmp.Or(cfg.FrameSize, defaultFrameSize),
		Count:      cmp.Or(modtypes.GetUint32Param(cfg.Params, "count", 0), defaultCount),
		IntervalMs: cmp.Or(modtypes.GetUint32Param(cfg.Params, "interval_ms", 0), defaultIntervalMs),
	}
}

// PacketPath reports the packet path the test master's last run reached.
func (e *Executor) PacketPath() (packetpath.PacketPath, bool) {
	if e.dp == nil {
		return packetpath.PacketPath{}, false
	}
	return e.dp.PacketPath()
}
