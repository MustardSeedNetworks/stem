// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"bytes"
	"net"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// linkWatch decides when a running reflector must be reopened.
//
// The reflector's sockets are bound to an interface index. A link that goes
// down and up keeps its index and the kernel re-hooks the sockets, so that
// heals by itself. An interface that is removed and comes back -- a USB NIC
// replugged, a driver reloaded, a veth re-created -- returns under the same
// name with a new index, and the old sockets never see another frame: the run
// kept saying "running" while reflecting nothing (D-STEM-96). Only reopening
// on the new index recovers it. It answers only frames to the interface's own address,
// so another address needs a reopen as well.
type linkWatch struct {
	name    string
	index   int
	address net.HardwareAddr
	gone    bool
}

// observe takes one lookup of the interface by name and reports whether the
// reflector should be reopened on iface.
func (w *linkWatch) observe(iface *net.Interface, err error) bool {
	if err != nil || iface == nil {
		if !w.gone {
			logging.Warn("reflector interface is gone; reflecting resumes when it returns",
				"event", "reflector.interface_gone", "interface", w.name)
		}
		w.gone = true
		return false
	}
	sameIndex := iface.Index == w.index
	if sameIndex && bytes.Equal(iface.HardwareAddr, w.address) {
		w.gone = false
		return false
	}
	if iface.Flags&net.FlagUp == 0 {
		return false
	}
	reason := "reflector interface was re-created; reopening on it"
	if sameIndex {
		reason = "reflector interface has another address; reopening on it"
	}
	logging.Warn(reason, "event", "reflector.interface_reopened", "interface", w.name,
		"old_index", w.index, "new_index", iface.Index)
	return true
}

// reopened records that the reflector now runs on iface.
func (w *linkWatch) reopened(iface *net.Interface) {
	w.index, w.address = iface.Index, iface.HardwareAddr
	w.gone = false
}
