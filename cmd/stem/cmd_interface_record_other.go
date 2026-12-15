// SPDX-License-Identifier: BUSL-1.1

//go:build !linux

package main

import "errors"

// recordApprovalAction is the root helper's entry point (Linux only).
const recordApprovalAction = "record-approval"

// recordApproval exists only on Linux, where the package runs the daemon as
// the unprivileged stem account. Elsewhere the daemon writes the file itself.
func recordApproval() error {
	return errors.New("record-approval is the Linux package's approval helper; this daemon records approvals itself")
}
