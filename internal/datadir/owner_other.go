// SPDX-License-Identifier: BUSL-1.1

//go:build !unix

package datadir

// handToOwner does nothing: a file takes its access from the directory's, and
// the commands own what they create as Administrators.
func handToOwner(string, string) error { return nil }
