// SPDX-License-Identifier: BUSL-1.1

//go:build !windows

package main

// ownFilesAsAdministrators is Windows only: elsewhere a command that writes for
// the service takes on the data directory's owner (actAsDataDirOwner).
func ownFilesAsAdministrators() error { return nil }
