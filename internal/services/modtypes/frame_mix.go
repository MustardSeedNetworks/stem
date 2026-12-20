// SPDX-License-Identifier: BUSL-1.1

package modtypes

import (
	"errors"
	"fmt"
)

// Bounds of a mixed-size stream. The single definitions are IMIX_MAX_ENTRIES,
// IMIX_MAX_WEIGHT and IMIX_MAX_FRAME_SIZE in include/rfc2544.h, whose fixed
// array the dataplane copies a mix into; TestFrameMixBoundsMatchTheHeader
// fails if the two drift apart.
const (
	MaxFrameMixEntries = 16
	MaxFrameMixWeight  = 1000
	MaxFrameMixSize    = 9216
	// MinFrameMixSize is the RFC 2544 minimum Ethernet frame.
	MinFrameMixSize = 64
)

// ErrInvalidFrameMix is returned for a mix the dataplane cannot send.
var ErrInvalidFrameMix = errors.New("invalid frame mix")

// FrameMixEntry is one frame size of a mixed-size stream (RFC 2544 IMIX,
// Y.1564 EMIX) and its share of the frames: Simple IMIX is 64 bytes weighted
// 7, 570 weighted 4 and 1518 weighted 1.
type FrameMixEntry struct {
	Size   uint32 `json:"size"`   // frame size in bytes, FCS included
	Weight uint32 `json:"weight"` // frames of this size per cycle of the mix
}

// Simple IMIX: per cycle, seven 64-byte frames, four of 570 and one of 1518.
const (
	simpleIMIXSmall        = 64
	simpleIMIXSmallWeight  = 7
	simpleIMIXMedium       = 570
	simpleIMIXMediumWeight = 4
	simpleIMIXLarge        = 1518
	simpleIMIXLargeWeight  = 1
)

// SimpleIMIX is the 7:4:1 mix of 64, 570 and 1518-byte frames.
func SimpleIMIX() []FrameMixEntry {
	return []FrameMixEntry{
		{Size: simpleIMIXSmall, Weight: simpleIMIXSmallWeight},
		{Size: simpleIMIXMedium, Weight: simpleIMIXMediumWeight},
		{Size: simpleIMIXLarge, Weight: simpleIMIXLargeWeight},
	}
}

// ValidateFrameMix checks that mix holds 1 to MaxFrameMixEntries distinct
// sizes from minSize to MaxFrameMixSize, each weighted 1 to MaxFrameMixWeight.
func ValidateFrameMix(mix []FrameMixEntry, minSize uint32) error {
	if len(mix) == 0 || len(mix) > MaxFrameMixEntries {
		return fmt.Errorf("%w: it needs 1 to %d frame sizes, got %d",
			ErrInvalidFrameMix, MaxFrameMixEntries, len(mix))
	}
	seen := make(map[uint32]bool, len(mix))
	for _, entry := range mix {
		if entry.Size < minSize || entry.Size > MaxFrameMixSize {
			return fmt.Errorf("%w: frame size %d is outside %d to %d bytes",
				ErrInvalidFrameMix, entry.Size, minSize, MaxFrameMixSize)
		}
		if entry.Weight == 0 || entry.Weight > MaxFrameMixWeight {
			return fmt.Errorf("%w: frame size %d has weight %d, outside 1 to %d",
				ErrInvalidFrameMix, entry.Size, entry.Weight, MaxFrameMixWeight)
		}
		if seen[entry.Size] {
			return fmt.Errorf("%w: frame size %d is listed twice", ErrInvalidFrameMix, entry.Size)
		}
		seen[entry.Size] = true
	}
	return nil
}

// FrameMixMean is the weighted mean frame size of mix, FCS included.
func FrameMixMean(mix []FrameMixEntry) float64 {
	var bytes, frames uint64
	for _, entry := range mix {
		bytes += uint64(entry.Size) * uint64(entry.Weight)
		frames += uint64(entry.Weight)
	}
	if frames == 0 {
		return 0
	}
	return float64(bytes) / float64(frames)
}

// SupportsFrameMix reports whether testType can run a mixed-size stream. The
// RFC 2544 throughput and latency trials and the Y.1564 service tests send
// one; back-to-back, recovery and reset size their bursts from one frame
// size, and MEF builds its own per-size steps.
func SupportsFrameMix(testType string) bool {
	switch testType {
	case "rfc2544_throughput", "rfc2544_latency", "y1564_config", "y1564_perf", "y1564":
		return true
	default:
		return false
	}
}
