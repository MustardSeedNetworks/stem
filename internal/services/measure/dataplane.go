// SPDX-License-Identifier: BUSL-1.1

package measure

import (
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// ProbeDataplane is what the Measure executor needs of the dataplane. The
// concrete *dataplane.Context satisfies it; tests pass a mock.
type ProbeDataplane interface {
	Configure(cfg *dataplane.Config) error
	RunProbeTest(cfg *dataplane.ProbeConfig) (*dataplane.ProbeResult, error)
	PacketPath() (packetpath.PacketPath, bool)
	// MarksSeen compares the VLAN tags and DSCP values since the last Configure.
	MarksSeen() modtypes.MarksSeen
	Close()
}
