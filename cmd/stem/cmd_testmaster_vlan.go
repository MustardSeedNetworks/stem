// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// The sizes of RFC 2544. With a VLAN tag, which a size counts, the smallest and the
// largest frame with the same data are 4 bytes longer.
const (
	defaultFrameSizes       = "64,128,256,512,1024,1280,1518"
	defaultTaggedFrameSizes = "68,128,256,512,1024,1280,1522"
)

// vlanFlags adds the flags that put the tests' frames on a VLAN. The daemon checks what
// they say.
func vlanFlags(fs *flag.FlagSet, vlan *api.VLANSettings) {
	fs.Func("vlan", "VLAN ID, 1 to 4094, to put the tests' frames on with an 802.1Q tag", func(value string) error {
		id, err := strconv.ParseUint(value, 10, 16)
		if err != nil || id == 0 {
			return fmt.Errorf("%q is not a VLAN ID from 1 to 4094", value)
		}
		vlan.VLANID = uint16(id)
		return nil
	})
	fs.Func("vlan-priority", "Priority (PCP) in the VLAN tag, 0 to 7", func(value string) error {
		priority, err := strconv.ParseUint(value, 10, 8)
		if err != nil {
			return fmt.Errorf("%q is not a priority from 0 to 7", value)
		}
		vlan.VLANPriority = uint8(priority)
		return nil
	})
	fs.StringVar(&vlan.VLANSource, "vlan-source", "",
		"This computer's IPv4 address in the VLAN, if the port has no VLAN interface")
}

// makeRoomForTag replaces the default sizes that no tagged frame can have. What was
// asked for by number stays.
func (f *testCmdFlags) makeRoomForTag(imix string) {
	if f.vlan.VLANID == 0 {
		return
	}
	if !f.frameSizesSet {
		f.frameSizes = defaultTaggedFrameSizes
	}
	if strings.EqualFold(strings.TrimSpace(imix), imixSimple) {
		f.frameMix = modtypes.TaggedMix(f.frameMix)
	}
}
