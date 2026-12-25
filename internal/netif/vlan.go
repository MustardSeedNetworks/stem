// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"errors"
	"os"
)

// IsVLAN reports whether name is a VLAN interface, whose frames the system tags.
func IsVLAN(name string) bool {
	return sysfs{FS: os.DirFS(sysfsBasePath)}.vlanParent(name) != ""
}

// KeepsTags reports whether name is known to be no VLAN interface and to have none below it,
// as a bridge can. The system takes the VLAN tag off the frames that come through one.
func KeepsTags(name string) bool {
	return sysfs{FS: os.DirFS(sysfsBasePath)}.keepsTags(name, maxStacked)
}

// ErrServiceVLAN reports a port whose only interface with a VLAN's number is of the 802.1ad
// kind. Its frames have another tag than an 802.1Q VLAN's.
var ErrServiceVLAN = errors.New("the interface with this VLAN ID is an 802.1ad one")
