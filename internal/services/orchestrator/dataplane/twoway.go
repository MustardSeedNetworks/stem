// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"errors"
	"net/netip"
	"time"
)

// Why the reflector's half of a two-way trial could not run.
var (
	// ErrPortTaken is another program that holds the UDP port of the test.
	ErrPortTaken = errors.New("another program holds the UDP port of the two-way test")
	// ErrNothingArrived is no frame of the test master's within its warm-up.
	ErrNothingArrived = errors.New("none of the test master's frames arrived")
	// ErrTwoTags is frames that arrive with two VLAN tags, which Stem cannot send.
	ErrTwoTags = errors.New("the test master's frames arrive with two VLAN tags")
	// ErrTagDoesNotFit is frames that arrive with a VLAN tag, when the link has no room for
	// one on each frame sent back.
	ErrTagDoesNotFit = errors.New("the link does not carry the trial with a VLAN tag on each frame")
	// ErrStillRuns is a trial that did not end when it was told to. It sends nothing any more.
	ErrStillRuns = errors.New("the two-way trial did not end and was cut off")
	// ErrStillSends is one that could not be cut off either.
	ErrStillSends = errors.New("the two-way trial did not end and may still send")
)

// FarEndConfig is where the reflector's half of a two-way trial sends and listens.
type FarEndConfig struct {
	Interface string
	// Local and Master are the two addresses of the session, and Key is its key.
	Local, Master netip.Addr
	Key           [16]byte
	Port          uint16
	LineRateBps   uint64
}

// TwoWayTrial is one trial as one end runs it. Both ends keep to the same number, frame
// size and times, and each has its own rate.
type TwoWayTrial struct {
	Number    uint32
	FrameSize uint32
	// RatePct is of the link, with the preamble and the gap of each frame.
	RatePct          float64
	Warmup, Measured time.Duration
	// TagFits is whether the far end's link carries the trial with a VLAN tag on each frame.
	TagFits bool
}

// TwoWayOutcome is what one end sent and received in the measured part of a trial.
type TwoWayOutcome struct {
	Sent uint64
	// NotSent is due and neither sent nor lost, and Uneven is sent ahead of the rate or
	// beside a gap: both are this computer's doing.
	NotSent, Uneven uint64
	Seconds         float64

	Received, Duplicates uint64
	// Foreign is frames of this test that the other end did not make.
	Foreign uint64
	// Dropped is what this computer lost of all that came in the whole trial, or nil when it
	// cannot say. Loss is then not known to be the network's.
	Dropped *uint64
	// Delays is of the equal parts of the measured part, one after another.
	Delays     []DelayPart
	Heard      bool
	Overlapped bool
}

// DelayPart is the frames that were sent in one part of a trial's measured part.
type DelayPart struct {
	Frames uint64
	// MeanMs is their mean delay. That of every part has the same unknown amount in it, the
	// difference between two clocks.
	MeanMs float64
}
