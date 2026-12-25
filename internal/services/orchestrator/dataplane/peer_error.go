// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
)

// ErrNoNeighbor reports a peer, or the gateway to it, that did not answer the
// address lookup (ARP) on the local network, so there is nowhere to send a
// frame.
var ErrNoNeighbor = errors.New("neighbor is not reachable")

// ErrNoRoute reports a peer that did not answer the address lookup, and that no route of
// this computer leads to on the test interface.
var ErrNoRoute = errors.New("no route leads to the peer")

// AddressTakenError reports that something on the VLAN already uses the address that this
// computer was to use there: another device, another port of this computer, or a router
// that answers for every address.
type AddressTakenError struct {
	Address netip.Addr
	User    net.HardwareAddr
}

func (e *AddressTakenError) Error() string {
	return fmt.Sprintf("%s is in use there: %s answered for it", e.Address, e.User)
}

// ErrNotPromiscuous reports a port that was refused promiscuous mode. Its card may then
// drop every answer on a VLAN that the system does not know, which would read as loss.
var ErrNotPromiscuous = errors.New("the port could not be made promiscuous")
