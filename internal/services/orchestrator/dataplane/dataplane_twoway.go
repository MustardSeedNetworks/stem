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
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// FarEnd is the reflector's half of one two-way trial. It holds the test's UDP port and a
// packet socket, so that no frame is missed between two steps.
type FarEnd struct {
	ctx  *Context
	port net.PacketConn
	// nowhere takes the socket's place in CutOff. It is opened before anything is sent: a
	// process out of descriptors could not open it then.
	nowhere *os.File

	// cancel asks Run to end, and Close takes its socket if it has not within stopsWithin.
	cancel      func()
	stopsWithin time.Duration

	// closeOnce gives every caller of Close the same answer, once there is one.
	closeOnce func() error

	mu     sync.Mutex
	closed bool
	// returned is closed once Run has returned, and nil before it was called.
	returned chan struct{}
	// released is closed once nothing is held any more. sent and heard are what Progress was then.
	released    chan struct{}
	sent, heard uint64
}

// farEndStopsWithin is far more than a trial needs to see that it is cancelled.
const farEndStopsWithin = 5 * time.Second

// OpenFarEnd keeps the test master's frames from here on. It sends nothing before FarEnd.Run.
func OpenFarEnd(cfg *FarEndConfig) (*FarEnd, error) {
	local, master := cfg.Local.Unmap(), cfg.Master.Unmap()
	if !local.Is4() || !master.Is4() {
		return nil, fmt.Errorf("a two-way test needs IPv4 at both ends, not %s and %s", local, master)
	}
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
	f := &FarEnd{
		ctx: c, port: port, nowhere: nowhere, cancel: c.Cancel, stopsWithin: farEndStopsWithin,
		released: make(chan struct{}),
	}
	f.closeOnce = sync.OnceValue(f.close)
	far := C.twoway_far_end_t{port: C.uint16_t(cfg.Port), line_rate_bps: C.uint64_t(cfg.LineRateBps)}
	copyC(far.local_ip[:], local.AsSlice())
	copyC(far.master_ip[:], master.AsSlice())
	copyC(far.key[:], cfg.Key[:])
	if ret := C.twoway_open_far_end(c.ctx, &far); ret < 0 {
		return nil, errors.Join(fmt.Errorf("open the packet path: %w", unix.Errno(-ret)), f.Close())
	}
	return f, nil
}

func copyC(to []C.uint8_t, from []byte) {
	for i, b := range from {
		to[i] = C.uint8_t(b)
	}
}

// Run waits for the test master's warm-up and then sends to where its frames came from.
// It returns early once ctx is over. A far end runs one trial.
func (f *FarEnd) Run(ctx context.Context, trial *TwoWayTrial) (*TwoWayOutcome, error) {
	f.mu.Lock()
	if f.closed || f.returned != nil {
		f.mu.Unlock()
		return nil, fmt.Errorf("a far end that is closed or has run its trial: %w", ErrCancelled)
	}
	f.returned = make(chan struct{})
	f.mu.Unlock()
	defer close(f.returned)
	stop := context.AfterFunc(ctx, f.cancel)
	defer stop()
	c := f.ctx
	c.mu.Lock()
	const test = "wait for the test master"
	ret := C.twoway_await_master(c.ctx, C.uint32_t(trial.Number), C.uint32_t(trial.Warmup.Milliseconds()))
	err := c.testError(test, ret)
	tagged := c.ctx.way.vlan_tag != 0
	c.mu.Unlock()
	switch {
	case err == nil && tagged && !trial.TagFits:
		return nil, ErrTagDoesNotFit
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
		return f.sent, f.heard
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

// Close ends a Run that still goes on and lets go of the port and the socket. If Run does
// not end, Close takes its socket and returns ErrStillRuns, with ErrStillSends if that fails;
// the rest is let go once Run has returned. Until then nothing here waits for the context's
// locks, so CutOff always works; after that, CutOff and Cancel find no context under the same
// lock and do nothing. A second Close waits for the first and returns the same.
func (f *FarEnd) Close() error { return f.closeOnce() }

func (f *FarEnd) close() error {
	f.mu.Lock()
	returned := f.returned
	f.closed = true
	f.mu.Unlock()
	if returned == nil {
		return f.release()
	}
	f.cancel()
	select {
	case <-returned:
		return f.release()
	case <-time.After(f.stopsWithin):
	}
	err := ErrStillRuns
	if cut := f.CutOff(); cut != nil {
		err = errors.Join(ErrStillRuns, ErrStillSends, cut)
	}
	go func() {
		<-returned
		if late := f.release(); late != nil {
			logging.Warn("What a two-way trial held could not be let go", "event", "reflector.session.failed",
				"error", late)
		}
	}()
	return err
}

// Released is closed once nothing is held any more, the port included: when Close has
// returned nil, or when a Run that was cut off has returned.
func (f *FarEnd) Released() <-chan struct{} { return f.released }

func (f *FarEnd) release() error {
	defer close(f.released)
	f.sent, f.heard = f.Progress() // Readers come to these over the context's lock.
	f.ctx.Close()
	return errors.Join(f.port.Close(), f.nowhere.Close())
}

// TwoWayFramesHeard is how many frames of the reflector the trial has heard so far, and how many
// of them say that the reflector hears this computer's. Any
// goroutine may ask while the trial runs.
func (c *Context) TwoWayFramesHeard() (uint64, uint64) {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return 0, 0
	}
	var progress C.twoway_progress_t
	C.twoway_progress(c.ctx, &progress)
	return uint64(progress.frames_heard), uint64(progress.frames_answering)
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
	for _, part := range out.delays {
		const nsPerMs = 1e6
		outcome.Delays = append(outcome.Delays, DelayPart{
			Frames: uint64(part.frames), MeanMs: float64(part.mean_ns) / nsPerMs,
		})
	}
	return outcome, nil
}
