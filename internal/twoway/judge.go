// SPDX-License-Identifier: BUSL-1.1

// Package twoway finds the rates that a path carries in both directions at once. It decides
// which rates to try and what a trial shows; sending is up to its caller.
package twoway

import "github.com/MustardSeedNetworks/stem/internal/refsession"

// Direction is one way of the path.
type Direction int

// The two directions.
const (
	Up   Direction = iota // from the test master to the reflector
	Down                  // from the reflector to the test master
)

func (d Direction) other() Direction { return Down - d }

// Doubt is why a trial shows nothing about the network, a closed set.
type Doubt string

const (
	// SentTooLittle is a sender that did not keep its rate, when the network did not clearly
	// lose too much even so.
	SentTooLittle Doubt = "sent_too_little"
	// SentUnevenly is loss that the sender may have caused by sending in bursts.
	SentUnevenly Doubt = "sent_unevenly"
	// ReceiverDropped is loss that may have been in the receiving computer.
	ReceiverDropped Doubt = "receiver_dropped"
	// DropsUnknown is a receiving computer that cannot say what it dropped.
	DropsUnknown Doubt = "drops_unknown"
	// NotTogether is a direction that was measured without the other's load.
	NotTogether Doubt = "not_together"
	// Unsteady is a path that no longer carried together what it carried before.
	Unsteady Doubt = "unsteady"
	// NotEnoughTime is a search that did not end within the trials that its session has time for.
	NotEnoughTime Doubt = "not_enough_time"
)

// minSentPct is how much of its rate a sender has to keep, as in Stem's other tests.
const minSentPct = 99.0

// Way is what one direction did in a trial.
type Way struct {
	// Mbps is the rate that was asked for, in bits of whole frames.
	Mbps float64
	// Sent and the two after it are the sender's, and the others the receiver's.
	Sent, NotSent, Uneven         uint64
	Seconds                       float64
	Received, Duplicates, Foreign uint64
	// Dropped is nil when the receiver cannot tell.
	Dropped *uint64
	// Overlapped is whether the receiver had frames of this direction before it measured.
	Overlapped bool
}

// Lost is the frames that did not arrive, wherever they were lost.
func (w *Way) Lost() uint64 {
	if w.Received >= w.Sent {
		return 0
	}
	return w.Sent - w.Received
}

// LossPct is Lost as a share of what was sent.
func (w *Way) LossPct() float64 { return w.sharePct(w.Lost()) }

func (w *Way) sharePct(frames uint64) float64 {
	if w.Sent == 0 {
		return 0
	}
	const percent = 100
	return percent * float64(frames) / float64(w.Sent)
}

// DeliveredMbps is the rate that arrived.
func (w *Way) DeliveredMbps(frameSize int) float64 {
	return w.mbps(min(w.Received, w.Sent), frameSize)
}

// SentMbps is the rate that was sent.
func (w *Way) SentMbps(frameSize int) float64 { return w.mbps(w.Sent, frameSize) }

func (w *Way) mbps(frames uint64, frameSize int) float64 {
	if w.Seconds <= 0 {
		return 0
	}
	const bitsPerByte, perMega = 8, 1e6
	return float64(frames) * float64(frameSize) * bitsPerByte / w.Seconds / perMega
}

// holds is whether the network lost no more than allowedPct. The doubt is why nobody can say.
// Frames that one of the two computers may have cost are never held against the network, and
// never taken for a pass either.
func (w *Way) holds(allowedPct float64) (bool, Doubt) {
	switch {
	case w.Sent == 0:
		return false, SentTooLittle
	case !w.Overlapped && w.Received > 0: // Without any frame, the direction carries nothing.
		return false, NotTogether
	case w.Dropped == nil:
		return false, DropsUnknown
	}
	lossBeside := func(own uint64) float64 { return w.sharePct(w.Lost() - min(w.Lost(), own)) }
	switch {
	case lossBeside(*w.Dropped+w.Uneven) > allowedPct:
		// The network's own loss. It did not carry what was sent, so nor what was asked for.
		return false, ""
	case w.fellShort():
		return false, SentTooLittle
	case w.LossPct() <= allowedPct:
		return true, ""
	case lossBeside(*w.Dropped) <= allowedPct:
		return false, ReceiverDropped
	default:
		return false, SentUnevenly
	}
}

// fellShort is whether the sender did not keep its rate.
func (w *Way) fellShort() bool {
	const percent = 100
	return percent*float64(w.Sent) < minSentPct*float64(w.Sent+w.NotSent)
}

// Trial is one trial, both directions at once.
type Trial struct {
	Number uint32
	Ways   [2]Way
}

// Of puts the counts of the two ends together: what one sent, the other received.
func Of(trial refsession.Trial, master, far refsession.TrialCounts) *Trial {
	way := func(mbps float64, from, to refsession.TrialCounts) Way {
		return Way{
			Mbps: mbps, Sent: from.Sent, NotSent: from.NotSent, Uneven: from.Uneven, Seconds: from.Seconds,
			Received: to.Received, Duplicates: to.Duplicates, Foreign: to.Foreign, Dropped: to.Dropped,
			Overlapped: to.Overlapped,
		}
	}
	return &Trial{
		Number: trial.Number,
		Ways:   [2]Way{Up: way(trial.UpMbps, master, far), Down: way(trial.DownMbps, far, master)},
	}
}
