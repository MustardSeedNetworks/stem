// SPDX-License-Identifier: BUSL-1.1

//go:build !linux

package tcptest

import (
	"errors"
	"net"
)

var errNoWindow = errors.New("this system does not let Stem set the TCP window")

// This system does not say what TCP did in a form the test can use, so those
// figures are reported as not measured.
func readTCPInfo(*net.TCPConn) (tcpInfo, bool) { return tcpInfo{}, false }

// holdWindow does nothing: no window can be set here.
func holdWindow(int, uint32) error { return nil }

func setWindow(int, uint32) error       { return errNoWindow }
func sendBuffer(*net.TCPConn) uint32    { return 0 }
func receiveBuffer(*net.TCPConn) uint32 { return 0 }
func bindToDevice(int, string) error    { return nil }

func heldBuffer(*net.TCPConn) (uint32, bool) { return 0, false }
