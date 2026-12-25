// SPDX-License-Identifier: BUSL-1.1

//go:build cgo && linux

package dataplane

/*
#include "rfc2544_internal.h"
*/
import "C"

import (
	"sync"
	"unsafe"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// keptProgram is the XDP program that stays on a port between the tests of a run.
type keptProgram struct {
	mu sync.Mutex
	c  *C.rfc2544_kept_program_t
}

func newKeptProgram() modtypes.KeptProgram {
	return &keptProgram{c: C.rfc2544_kept_program_new()}
}

func (p *keptProgram) Lend(use func(program unsafe.Pointer)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	use(unsafe.Pointer(p.c))
}

func (p *keptProgram) Release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	C.rfc2544_kept_program_release(p.c)
	p.c = nil
}

// useKeptProgram has the test use the program of its run, if that keeps one.
func (c *Context) useKeptProgram() {
	keep := func(program unsafe.Pointer) {
		C.rfc2544_keep_program(c.ctx, (*C.rfc2544_kept_program_t)(program))
	}
	if c.card != nil {
		if program := c.card.Program(c.port, newKeptProgram); program != nil {
			program.Lend(keep)
			return
		}
	}
	keep(nil)
}
