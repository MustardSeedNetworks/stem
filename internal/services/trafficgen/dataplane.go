// SPDX-License-Identifier: BUSL-1.1

package trafficgen

import (
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// StreamDataplane is the narrow interface the TrafficGen executor depends on,
// which *dataplane.Context satisfies and unit tests fake.
type StreamDataplane interface {
	Configure(cfg *dataplane.Config) error
	RunCustomStreamTest(cfg *dataplane.TrafficGenConfig) (*dataplane.TrafficGenResult, error)
	PacketPath() (packetpath.PacketPath, bool)
	// TagsSeen compares the VLAN tags since the last Configure.
	TagsSeen() modtypes.TagsSeen
	Cancel()
	Close()
}
