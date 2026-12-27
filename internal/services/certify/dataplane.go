// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// Dataplane is the narrow interface the Certify executor depends on.
// The concrete *dataplane.Context satisfies it on both the cgo and the stub
// build, and unit tests substitute a fake to drive the executor with a chosen
// verdict.
type Dataplane interface {
	rfc2889Runner
	pathCheckRunner
	tsnRunner
	twoWayRunner

	Configure(cfg *dataplane.Config) error
	PacketPath() (packetpath.PacketPath, bool)
	// MarksSeen compares the VLAN tags and DSCP values since the last Configure.
	MarksSeen() modtypes.MarksSeen
	Cancel()
	Close()
}

type rfc2889Runner interface {
	RunRFC2889ForwardingTest(cfg *dataplane.RFC2889Config) (*dataplane.RFC2889ForwardingResult, error)
	RunRFC2889BroadcastTest(cfg *dataplane.RFC2889Config, key [16]byte) (*dataplane.RFC2889BroadcastResult, error)
}

type pathCheckRunner interface {
	RunPathCheckThroughputTest(cfg *dataplane.PathCheckConfig) (*dataplane.PathThroughputResult, error)
	RunPathCheckRTTTest(cfg *dataplane.PathCheckConfig) (*dataplane.PathRTTResult, error)
}

type twoWayRunner interface {
	RunTwoWayTrial(key [16]byte, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error)
	TwoWayFramesHeard() (all, answering uint64)
}

type tsnRunner interface {
	RunTSNLatencyTest(cfg *dataplane.TSNConfig) (*dataplane.TSNLatencyResult, error)
}
