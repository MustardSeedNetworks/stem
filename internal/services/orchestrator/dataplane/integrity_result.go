// SPDX-License-Identifier: BUSL-1.1

package dataplane

// LossOrigin is what the frames that did not come back say about the link.
type LossOrigin string

// The origins of a loss. This computer's own drops are never counted as the link's.
const (
	LossNone LossOrigin = "none"
	// LossOnTheWay: at least IntegrityResult.FramesLost were lost on the way.
	LossOnTheWay LossOrigin = "onTheWay"
	// LossPerhapsHere: this computer can have dropped them all.
	LossPerhapsHere LossOrigin = "perhapsHere"
	// LossUnknown: this computer cannot say what it dropped.
	LossUnknown LossOrigin = "unknown"
)

// IntegrityConfig is one trial that compares each bit that comes back with what was sent.
type IntegrityConfig struct {
	FrameSize   uint32 // 128 bytes or more
	RatePct     float64
	DurationSec uint32
	WarmupSec   uint32
}

// IntegrityResult counts changed and missing frames apart: a damaged cable makes a frame's
// checksum wrong and the next device drops it, so only a device changes one that arrives.
type IntegrityResult struct {
	FramesSent    uint64 `json:"framesSent"`
	FramesArrived uint64 `json:"framesArrived"`
	Duplicates    uint64 `json:"duplicates"` // Frames that came back again.
	FramesChanged uint64 `json:"framesChanged"`
	// FramesUnreadable are those of FramesChanged whose wrong bits could not be counted.
	FramesUnreadable uint64 `json:"framesUnreadable"`
	BitsCompared     uint64 `json:"bitsCompared"`
	BitsWrong        uint64 `json:"bitsWrong"`

	FramesMissing uint64     `json:"framesMissing"`
	FramesLost    uint64     `json:"framesLost"`
	LossOrigin    LossOrigin `json:"lossOrigin"`
	// DroppedHere is what this computer's card and system dropped of all traffic, and nil
	// when they cannot say.
	DroppedHere *uint64 `json:"droppedHere"`
	// ChecksumErrors is what arrived at this computer's card with a wrong checksum, of all
	// its traffic, and nil when no card counts it.
	ChecksumErrors *uint64 `json:"checksumErrors"`
	ElapsedSec     float64 `json:"elapsedSec"`
}
