// SPDX-License-Identifier: BUSL-1.1

package dataplane

import "errors"

// ErrNoNeighbor reports a peer, or the gateway to it, that did not answer the
// address lookup (ARP) on the local network, so there is nowhere to send a
// frame.
var ErrNoNeighbor = errors.New("neighbor is not reachable")
