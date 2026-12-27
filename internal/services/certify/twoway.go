// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"cmp"
	"fmt"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

const (
	defaultTwoWayMbps     = 100.0
	defaultTwoWayDuration = 60
	// longestTwoWayTest is the longest session that a reflector grants.
	longestTwoWayTest = time.Hour
)

// BuildTwoWayTest is what cfg asks of the two-way test. It has as many trials as fit into the
// longest session.
func BuildTwoWayTest(cfg *modtypes.TestConfig) twoway.Test {
	asked := func(way string) twoway.Asked {
		return twoway.Asked{
			Mbps: cmp.Or(modtypes.GetFloat64Param(cfg.Params, way+"_mbps", 0),
				cfg.DefaultMbps(defaultTwoWayMbps, frameWireShare(cfg))),
			LossPct: modtypes.GetFloat64Param(cfg.Params, way+"_max_loss_pct", 0),
		}
	}
	test := twoway.Test{
		Asked:     [2]twoway.Asked{twoway.Up: asked("up"), twoway.Down: asked("down")},
		FrameSize: int(cfg.FrameSize),
		Seconds:   cmp.Or(cfg.Duration, defaultTwoWayDuration),
	}
	test.Within(longestTwoWayTest)
	return test
}

// TwoWayRequest is the session that the two-way test asks for: long enough for every trial that
// its search may take.
func TwoWayRequest(cfg *modtypes.TestConfig) refsession.Request {
	test := BuildTwoWayTest(cfg)
	return refsession.Request{
		Test:     refsession.TestTwoWay,
		RateMbps: test.Asked[twoway.Down].Mbps,
		Duration: test.Within(longestTwoWayTest),
		TwoWay: &refsession.TwoWay{
			UpMbps: test.Asked[twoway.Up].Mbps, FrameSize: test.FrameSize, Seconds: test.Seconds,
		},
	}
}

// frameWireShare is how many bits the wire carries for each bit of a frame.
func frameWireShare(cfg *modtypes.TestConfig) float64 {
	return (float64(cfg.FrameSize) + modtypes.WireOverheadBytes) / float64(cfg.FrameSize)
}

// twoWayLoad is the direction that is asked for more: a link carries as much one way as the other.
func twoWayLoad(cfg *modtypes.TestConfig) modtypes.Load {
	asked := BuildTwoWayTest(cfg).Asked
	load := modtypes.Load{
		Field: "upMbps", Name: "The rate to the reflector", Mbps: asked[twoway.Up].Mbps,
		WireShare: frameWireShare(cfg), Frames: fmt.Sprintf("%d-byte frames", cfg.FrameSize),
	}
	if down := asked[twoway.Down].Mbps; down > load.Mbps {
		load.Field, load.Name, load.Mbps = "downMbps", "The rate from the reflector", down
	}
	return load
}

// runTwoWay runs the search. [Executor.Cancel] ends its trial at this end, and the session that it
// closes ends the reflector's.
func (e *Executor) runTwoWay(cfg *modtypes.TestConfig) (modtypes.Judged, error) {
	key, paired := cfg.Params[ParamPairedSession].(refsession.FrameKey)
	farEnd, reachable := cfg.Params[ParamPairedFarEnd].(twoway.Reflector)
	if !paired || !reachable {
		return nil, ErrNotPaired
	}
	ctx, cancel := e.untilCancelled()
	defer cancel()
	const bitsPerMegabit = 1e6
	test := BuildTwoWayTest(cfg)
	master := func(trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
		defer e.noteFrames(farEnd)()
		return e.dp.RunTwoWayTrial(key, trial)
	}
	out, err := twoway.Run(ctx, test, twoway.Ends(farEnd, master, test, float64(cfg.LinkBps)/bitsPerMegabit))
	if err != nil {
		return nil, err
	}
	return out.Result(test), nil
}

// noteFrames tells the session of the frames that arrive, until the function it returns is
// called: a full link can hold up the reflector's messages.
func (e *Executor) noteFrames(farEnd twoway.Reflector) func() {
	const lookEvery = 50 * time.Millisecond
	done := make(chan struct{})
	before, answersBefore := e.dp.TwoWayFramesHeard() // Those of the trial before, until this one starts.
	var watch sync.WaitGroup
	watch.Go(func() {
		look := time.NewTicker(lookEvery)
		defer look.Stop()
		for {
			select {
			case <-done:
				return
			case <-look.C:
				heard, answers := e.dp.TwoWayFramesHeard()
				if heard > before {
					farEnd.Heard(answers > answersBefore)
				}
				before, answersBefore = heard, answers
			}
		}
	})
	return func() {
		close(done)
		watch.Wait() // No look at a trial that is over
	}
}
