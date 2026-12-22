// SPDX-License-Identifier: BUSL-1.1

package benchmark

import (
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// Dataplane is the narrow interface the Benchmark executor depends
// on: the RFC 2544 runners plus the context lifecycle. *dataplane.Context
// satisfies it, and unit tests fake it to drive the executor with a chosen
// measurement.
type Dataplane interface {
	rfc2544Runner

	Configure(cfg *dataplane.Config) error
	SetFrameSize(frameSize uint32)
	SetFrameMix(mix []modtypes.FrameMixEntry)
	PacketPath() (packetpath.PacketPath, bool)
	Cancel()
	Close()
}

type rfc2544Runner interface {
	RunThroughputTest() (*dataplane.ThroughputResultCLI, error)
	RunLatencyTest(loadLevels []float64) (dataplane.LatencyResults, error)
	RunFrameLossTest(startPct, endPct, stepPct float64) (dataplane.FrameLossResults, error)
	RunBackToBackTest(initialBurst uint64, trials uint32) (*dataplane.BackToBackResultCLI, error)
	RunSystemRecoveryTest(throughputPct float64, overloadSec uint32) (*dataplane.RecoveryResultCLI, error)
	RunResetTest() (*dataplane.ResetResultCLI, error)
}
