// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// Dataplane is the narrow interface the Certify executor depends on.
// The concrete *dataplane.Context satisfies it on both the cgo and the stub
// build, and unit tests substitute a fake to drive the executor with a chosen
// verdict.
type Dataplane interface {
	rfc2889Runner
	rfc6349Runner
	tsnRunner

	Configure(cfg *dataplane.Config) error
	PacketPath() (packetpath.PacketPath, bool)
	Cancel()
	Close()
}

type rfc2889Runner interface {
	RunRFC2889ForwardingTest(cfg *dataplane.RFC2889Config) (*dataplane.RFC2889ForwardingResult, error)
	RunRFC2889CachingTest(cfg *dataplane.RFC2889Config) (*dataplane.RFC2889CachingResult, error)
	RunRFC2889LearningTest(cfg *dataplane.RFC2889Config) (*dataplane.RFC2889LearningResult, error)
	RunRFC2889BroadcastTest(cfg *dataplane.RFC2889Config) (*dataplane.RFC2889BroadcastResult, error)
	RunRFC2889CongestionTest(cfg *dataplane.RFC2889Config) (*dataplane.RFC2889CongestionResult, error)
}

type rfc6349Runner interface {
	RunRFC6349ThroughputTest(cfg *dataplane.RFC6349Config) (*dataplane.RFC6349Result, error)
	RunRFC6349PathTest(cfg *dataplane.RFC6349Config) (*dataplane.TCPPathInfo, error)
}

type tsnRunner interface {
	RunTSNGateTimingTest(cfg *dataplane.TSNConfig) (*dataplane.TSNTimingResult, error)
	RunTSNIsolationTest(cfg *dataplane.TSNConfig) (*dataplane.TSNIsolationResult, error)
	RunTSNLatencyTest(cfg *dataplane.TSNConfig) (*dataplane.TSNLatencyResult, error)
	RunTSNFullTest(cfg *dataplane.TSNConfig) (*dataplane.TSNFullResult, error)
}
