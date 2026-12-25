//go:build !linux

// SPDX-License-Identifier: BUSL-1.1

package netif

// VLANInterface finds nothing: Stem sends test frames on Linux only.
func VLANInterface(string, uint16) (string, error) { return "", nil }
