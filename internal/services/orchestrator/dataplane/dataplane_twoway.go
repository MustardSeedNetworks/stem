//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lbpf

#include "rfc2544.h"
#include "stem_broadcast.h"
#include "stem_twoway.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// FarEnd is the reflector's half of one two-way trial. It holds the test's UDP port and a
// packet socket, so that no frame is missed between two steps.
type FarEnd struct {
	ctx  *Context
	port net.PacketConn
	// nowhere takes the socket's place in CutOff. It is opened before anything is sent: a
	// process out of descriptors could not open it then.
	nowhere *os.File
}

// OpenFarEnd keeps the test master's frames from here on. It sends nothing before FarEnd.Run.
func OpenFarEnd(cfg *FarEndConfig) (*FarEnd, error) {
	port, err := listenUnread(context.Background(), int(cfg.Port))
	if errors.Is(err, unix.EADDRINUSE) {
		return nil, ErrPortTaken
	}
	if err != nil {
		return nil, fmt.Errorf("open UDP port %d: %w", cfg.Port, err)
	}
	nowhere, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return nil, errors.Join(err, port.Close())
	}
	c, err := NewContext(cfg.Interface)
	if err != nil {
		return nil, errors.Join(err, port.Close(), nowhere.Close())
	}
	f := &FarEnd{ctx: c, port: port, nowhere: nowhere}
	far := C.twoway_far_end_t{port: C.uint16_t(cfg.Port), line_rate_bps: C.uint64_t(cfg.LineRateBps)}
	local, master := cfg.Local.Unmap(), cfg.Master.Unmap()
	if !local.Is4() || !master.Is4() {
		f.Close()
		return nil, fmt.Errorf("a two-way test needs IPv4 at both ends, not %s and %s", local, master)
	}
	copyC(far.local_ip[:], local.AsSlice())
	copyC(far.master_ip[:], master.AsSlice())
	copyC(far.key[:], cfg.Key[:])
	if ret := C.twoway_open_far_end(c.ctx, &far); ret < 0 {
		f.Close()
		return nil, fmt.Errorf("open the packet path: %w", unix.Errno(-ret))
	}
	return f, nil
}

func copyC(to []C.uint8_t, from []byte) {
	for i, b := range from {
		to[i] = C.uint8_t(b)
	}
}

// Run waits for the test master's warm-up and then sends to where its frames came from.
// It returns early once ctx is over.
func (f *FarEnd) Run(ctx context.Context, trial *TwoWayTrial) (*TwoWayOutcome, error) {
	stop := context.AfterFunc(ctx, f.ctx.Cancel)
	defer stop()
	c := f.ctx
	c.mu.Lock()
	const test = "wait for the test master"
	ret := C.twoway_await_master(c.ctx, C.uint32_t(trial.Number), C.uint32_t(trial.Warmup.Milliseconds()))
	err := c.testError(test, ret)
	c.mu.Unlock()
	switch {
	case err == nil:
		return c.runTwoWay(C.TWOWAY_DOWN, trial)
	case errors.Is(err, ErrCancelled) || c.portError() != nil:
		return nil, err
	case ret == -C.int(unix.ETIMEDOUT):
		return nil, ErrNothingArrived
	case ret == -C.int(unix.EPROTONOSUPPORT):
		return nil, ErrTwoTags
	default:
		return nil, err
	}
}

// Progress is the bytes sent and the frames heard so far, of all parts of the trial. Any
// goroutine may ask while Run runs.
func (f *FarEnd) Progress() (uint64, uint64) {
	f.ctx.ctxMu.RLock()
	defer f.ctx.ctxMu.RUnlock()
	if f.ctx.ctx == nil {
		return 0, 0
	}
	var progress C.twoway_progress_t
	C.twoway_progress(f.ctx.ctx, &progress)
	return uint64(progress.bytes_sent), uint64(progress.frames_heard)
}

// CutOff takes the socket away from a Run that does not end with its context. Nothing is
// sent after it, though Run itself may go on.
func (f *FarEnd) CutOff() error {
	f.ctx.ctxMu.RLock()
	defer f.ctx.ctxMu.RUnlock()
	if f.ctx.ctx == nil {
		return nil
	}
	if ret := C.twoway_cut_off(f.ctx.ctx, C.int(f.nowhere.Fd())); ret < 0 {
		return fmt.Errorf("take the socket from the two-way test: %w", unix.Errno(-ret))
	}
	return nil
}

// Close lets go of the port and the socket. Run must have returned.
func (f *FarEnd) Close() {
	f.ctx.Close()
	_ = f.port.Close()
	_ = f.nowhere.Close()
}

// RunTwoWayTrial is the test master's half of a trial. Its frames carry the session's key.
func (c *Context) RunTwoWayTrial(key [16]byte, trial *TwoWayTrial) (*TwoWayOutcome, error) {
	c.mu.Lock()
	c.ctx.broadcast_key = C.stem_broadcast_key((*C.stem_byte_t)(&key[0]))
	c.mu.Unlock()
	return c.runTwoWay(C.TWOWAY_UP, trial)
}

func (c *Context) runTwoWay(sends C.twoway_direction_t, trial *TwoWayTrial) (*TwoWayOutcome, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	one := C.twoway_trial_t{
		sends:        sends,
		number:       C.uint32_t(trial.Number),
		frame_size:   C.uint32_t(trial.FrameSize),
		rate_pct:     C.double(trial.RatePct),
		warmup_sec:   C.uint32_t(trial.Warmup.Seconds()),
		measured_sec: C.uint32_t(trial.Measured.Seconds()),
	}
	var out C.twoway_outcome_t
	if err := c.testError("two-way trial", C.twoway_run_trial(c.ctx, &one, &out)); err != nil {
		return nil, err
	}
	outcome := &TwoWayOutcome{
		Sent: uint64(out.frames_sent), NotSent: uint64(out.frames_not_sent), Uneven: uint64(out.host_frames),
		Seconds: float64(out.sent_sec), Received: uint64(out.frames_received),
		Duplicates: uint64(out.duplicates), Foreign: uint64(out.foreign),
		Heard: bool(out.heard), Overlapped: bool(out.overlapped),
	}
	if out.receive_drops != C.KERNEL_DROPS_UNKNOWN {
		outcome.Dropped = new(uint64(out.receive_drops))
	}
	return outcome, nil
}
