//go:build !linux

// SPDX-License-Identifier: BUSL-1.1

package netif

import "errors"

// isServiceVLAN is not asked: only Linux lists its VLAN interfaces in /proc.
func isServiceVLAN(string) (bool, error) { return false, errors.ErrUnsupported }
