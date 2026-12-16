// SPDX-License-Identifier: BUSL-1.1

//go:build !linux

package ifapproval

// platformHelper is nil: the macOS (launchd) and Windows (SYSTEM) daemons
// own the approvals file and write it themselves.
func platformHelper() sender { return nil }
