// SPDX-License-Identifier: BUSL-1.1

package twoway

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// ErrNothingCameBack is a trial in which the reflector sent and nothing arrived here.
var ErrNothingCameBack = errors.New("none of the reflector's frames arrived")

// Reflector is the far end of a paired session, a [refsession.Client].
type Reflector interface {
	StartTrial(ctx context.Context, trial refsession.Trial) error
	TrialCounts(ctx context.Context, number uint32) (refsession.TrialCounts, error)
	// Heard notes that a frame of the reflector's has arrived. answers is that one says that the
	// reflector hears this computer's.
	Heard(answers bool)
}

// Master sends this computer's half of a trial and counts the other's.
type Master func(trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error)

// Ends runs trials with frames of frameBytes at both ends. lineMbps is the rate that master takes percents of.
func Ends(reflector Reflector, master Master, frameBytes int, lineMbps float64) Runner {
	return func(ctx context.Context, trial refsession.Trial) (*Trial, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Whoever does not answer in time ends the session.
		takes := refsession.TwoWay{Seconds: trial.Seconds}.TrialTakes()
		ctx, cancel := context.WithTimeout(ctx, takes+trialSetup)
		defer cancel()
		if err := reflector.StartTrial(ctx, trial); err != nil {
			return nil, fmt.Errorf("start trial %d: %w", trial.Number, err)
		}
		size, err := frameSize(frameBytes)
		if err != nil {
			return nil, err
		}
		here, err := master(&dataplane.TwoWayTrial{
			Number: trial.Number, FrameSize: size, RatePct: linePct(trial.UpMbps, frameBytes, lineMbps),
			Warmup: refsession.TwoWayWarmup, Measured: time.Duration(trial.Seconds) * time.Second,
		})
		if err != nil {
			return nil, fmt.Errorf("run trial %d: %w", trial.Number, err)
		}
		// Without the reflector's frames this computer stops sending after its warm-up.
		if here.Sent == 0 && here.Overlapped {
			return nil, dataplane.ErrNoTrialsRun
		}
		there, err := reflector.TrialCounts(ctx, trial.Number)
		if err != nil {
			return nil, fmt.Errorf("get the counts of trial %d: %w", trial.Number, err)
		}
		if !here.Heard && there.Sent > 0 {
			return nil, ErrNothingCameBack
		}
		return Of(trial, refsession.TrialCounts{
			Sent: here.Sent, NotSent: here.NotSent, Uneven: here.Uneven, Seconds: here.Seconds,
			Received: here.Received, Duplicates: here.Duplicates, Foreign: here.Foreign,
			Dropped: here.Dropped, Delay: DelayOf(here.Delays), Overlapped: here.Overlapped,
		}, there), nil
	}
}

func frameSize(bytes int) (uint32, error) {
	if bytes <= 0 || bytes > math.MaxUint16 {
		return 0, fmt.Errorf("no frame has %d bytes", bytes)
	}
	return uint32(bytes), nil
}

// linePct is mbps of frames as a share of the line, on which each takes a preamble and a gap too.
func linePct(mbps float64, frameSize int, lineMbps float64) float64 {
	const percent, preambleAndGap = 100, 20
	return min(percent, percent*mbps*float64(frameSize+preambleAndGap)/float64(frameSize)/lineMbps)
}
