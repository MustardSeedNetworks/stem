//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#include "rfc2544.h"
*/
import "C"

// NewTestContext creates a test context for unit tests that do not execute dataplane operations.
func NewTestContext() *Context {
	return &Context{}
}

// CalcPPS calculates packets per second for a line rate and frame size.
func CalcPPS(lineRate uint64, frameSize uint32) uint64 {
	return uint64(C.rfc2544_calc_pps(C.uint64_t(lineRate), C.uint32_t(frameSize)))
}
