// SPDX-License-Identifier: BUSL-1.1

package certify_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// twoWayPath is both ends of a two-way test and what each direction carries, in Mbps.
type twoWayPath struct {
	*dataplane.Context // Panics at any test but this one.

	up, down   float64
	config     dataplane.Config
	key        [16]byte
	trial      refsession.Trial
	trials     int
	sending    chan struct{}
	cancelled  chan struct{}
	untilStop  bool
	unanswered bool

	// arrived is the frames of the running trial, and signs how often the session heard of them.
	arrived, signs atomic.Uint64
	// answering is those that say that the reflector hears this computer, and answers how often
	// the session heard of these.
	answering, answers atomic.Uint64
}

const twoWayFrame = 1000

func framesOf(mbps float64, seconds float64) uint64 {
	return uint64(mbps * 1e6 / 8 / twoWayFrame * seconds)
}

func (p *twoWayPath) Configure(cfg *dataplane.Config) error { p.config = *cfg; return nil }
func (p *twoWayPath) MarksSeen() modtypes.MarksSeen         { return modtypes.MarksSeen{} }
func (p *twoWayPath) Cancel()                               { close(p.cancelled) }

func (p *twoWayPath) TwoWayFramesHeard() (uint64, uint64) {
	return p.arrived.Load(), p.answering.Load()
}

func (p *twoWayPath) Heard(answers bool) {
	p.signs.Add(1)
	if answers {
		p.answers.Add(1)
	}
}

func (p *twoWayPath) StartTrial(ctx context.Context, trial refsession.Trial) error {
	p.trial, p.trials = trial, p.trials+1
	return ctx.Err()
}

func (p *twoWayPath) RunTwoWayTrial(key [16]byte, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
	p.key = key
	if p.untilStop {
		close(p.sending)
		select {
		case <-p.cancelled:
			return nil, dataplane.ErrCancelled
		case <-time.After(trial.Warmup + trial.Measured):
			return nil, errors.New("it ran to its end")
		}
	}
	seconds := trial.Measured.Seconds()
	return &dataplane.TwoWayOutcome{
		Sent: framesOf(p.trial.UpMbps, seconds), Seconds: seconds, Dropped: new(uint64),
		Received: framesOf(min(p.trial.DownMbps, p.down), seconds), Heard: !p.unanswered, Overlapped: true,
		Delays: slices.Repeat([]dataplane.DelayPart{{Frames: 1}}, 20),
	}, nil
}

func (p *twoWayPath) TrialCounts(_ context.Context, number uint32) (refsession.TrialCounts, error) {
	seconds := float64(p.trial.Seconds)
	return refsession.TrialCounts{
		Number: number, Sent: framesOf(p.trial.DownMbps, seconds), Seconds: seconds, Dropped: new(uint64),
		Received: framesOf(min(p.trial.UpMbps, p.up), seconds), Overlapped: true, Delay: new(refsession.DelayGrowth),
	}, nil
}

func (p *twoWayPath) asked(upMbps, downMbps float64) *modtypes.TestConfig {
	return &modtypes.TestConfig{
		Interface: "eth0", Peer: "192.0.2.10", PeerPort: 4000, LinkBps: 1e9, FrameSize: twoWayFrame, Duration: 10,
		Params: map[string]any{
			"up_mbps": upMbps, "down_mbps": downMbps,
			certify.ParamPairedSession: refsession.FrameKey{7}, certify.ParamPairedFarEnd: twoway.Reflector(p),
		},
	}
}

func TestATwoWayTestFindsARateForEachDirection(t *testing.T) {
	p := &twoWayPath{up: 20, down: 100}
	res, err := certify.NewExecutorWithDataplane(p).Execute(certify.TestTwoWay, p.asked(100, 100))
	if err != nil {
		t.Fatal(err)
	}
	found, ok := res.Data.(*twoway.RatePair)
	if !ok || found.Up.Held == nil || math.Abs(found.Up.Held.Mbps-20) > 0.2 || found.Down.Held.Mbps != 100 {
		t.Fatalf("%+v, want 20 up and 100 down", res.Data)
	}
	if res.Verdict != modtypes.VerdictFail || string(res.Why.Code) != "two_way_loss_up" {
		t.Errorf("%s because of %+v, want a failure up", res.Verdict, res.Why)
	}
	if res.Criteria["upMbps"] != 100 || res.Criteria["downMbps"] != 100 || p.key != [16]byte{7} ||
		p.config.LineRate != 1e9 {
		t.Errorf("criteria %v, key %v, line rate %d", res.Criteria, p.key, p.config.LineRate)
	}
}

// The reflector does not take these frames on the port that it reflects on.
func TestATwoWayTestSendsToItsOwnPort(t *testing.T) {
	p := &twoWayPath{up: 100, down: 100}
	if _, err := certify.NewExecutorWithDataplane(p).Execute(certify.TestTwoWay, p.asked(100, 100)); err != nil {
		t.Fatal(err)
	}
	if p.config.PeerPort != refsession.TwoWayPort {
		t.Errorf("sent to port %d, want %d", p.config.PeerPort, refsession.TwoWayPort)
	}
}

// Stopping a run ends the trial that is being sent, not only the search after it.
func TestAStopEndsARunningTwoWayTrialAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &twoWayPath{untilStop: true, sending: make(chan struct{}), cancelled: make(chan struct{})}
		exec := certify.NewExecutorWithDataplane(p)
		ended := make(chan error)
		go func() {
			_, err := exec.Execute(certify.TestTwoWay, p.asked(100, 100))
			ended <- err
		}()
		<-p.sending
		began := time.Now()
		exec.Cancel()
		if err := <-ended; !errors.Is(err, dataplane.ErrCancelled) || time.Since(began) > 0 || p.trials != 1 {
			t.Errorf("%v after %v and %d trials, want it cancelled at once", err, time.Since(began), p.trials)
		}
	})
}

// A full link can hold up the messages of a reflector whose frames arrive.
func TestTheFramesOfATwoWayTrialAreASignOfTheReflector(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &twoWayPath{untilStop: true, sending: make(chan struct{}), cancelled: make(chan struct{})}
		exec := certify.NewExecutorWithDataplane(p)
		ended := make(chan struct{})
		p.arrived.Store(1000) // Of the trial before, until this one sets the counts back.
		p.answering.Store(1000)
		go func() {
			_, _ = exec.Execute(certify.TestTwoWay, p.asked(100, 100))
			close(ended)
		}()
		<-p.sending
		time.Sleep(time.Second)
		p.arrived.Store(0)
		p.answering.Store(0)
		time.Sleep(time.Second)
		if signs := p.signs.Load(); signs != 0 {
			t.Errorf("%d signs without a frame", signs)
		}
		for i := range 5 {
			if i < 2 { // Then the reflector no longer hears this computer.
				p.answering.Add(100)
			}
			p.arrived.Add(100)
			time.Sleep(time.Second)
		}
		if signs, answers := p.signs.Load(), p.answers.Load(); signs != 5 || answers != 2 {
			t.Errorf("%d signs and %d answers, want 5 and 2: one each time that such frames arrived", signs, answers)
		}
		exec.Cancel()
		<-ended
		p.arrived.Add(100)
		time.Sleep(time.Second)
		if signs := p.signs.Load(); signs != 5 {
			t.Errorf("%d signs, want none after the trial", signs)
		}
	})
}

func TestAStopBeforeATwoWayTestStartsNoTrial(t *testing.T) {
	p := &twoWayPath{cancelled: make(chan struct{})}
	exec := certify.NewExecutorWithDataplane(p)
	exec.Cancel()
	if _, err := exec.Execute(
		certify.TestTwoWay,
		p.asked(100, 100),
	); !errors.Is(err, context.Canceled) ||
		p.trials != 0 {
		t.Errorf("%v after %d trials, want none started", err, p.trials)
	}
}

func TestATwoWayTestNeedsAFarEnd(t *testing.T) {
	for _, missing := range []string{certify.ParamPairedSession, certify.ParamPairedFarEnd} {
		p := &twoWayPath{}
		cfg := p.asked(100, 100)
		delete(cfg.Params, missing)
		if _, err := certify.NewExecutorWithDataplane(p).Execute(certify.TestTwoWay, cfg); !errors.Is(
			err, certify.ErrNotPaired) || p.trials != 0 {
			t.Errorf("without %s: %v, want %v", missing, err, certify.ErrNotPaired)
		}
	}
	p := &twoWayPath{up: 100, unanswered: true}
	_, err := certify.NewExecutorWithDataplane(p).Execute(certify.TestTwoWay, p.asked(100, 100))
	if !errors.Is(err, twoway.ErrNothingCameBack) || p.trials != 1 {
		t.Errorf("%v after %d trials, want %v after one", err, p.trials, twoway.ErrNothingCameBack)
	}
}

// Whatever length of trial can be entered, the session lasts for every trial that the search may
// take, and is one that a reflector grants.
func TestTheSessionLastsForTheWholeSearch(t *testing.T) {
	limit := modtypes.SettingLimits()["twoWay"]["duration"]
	for seconds := int(limit.Min); seconds <= int(limit.Max); seconds++ {
		p := &twoWayPath{}
		cfg := p.asked(100, 20)
		cfg.Duration = seconds
		asks, test := certify.TwoWayRequest(cfg), certify.BuildTwoWayTest(cfg)
		if needs := (1 + twoway.Repeats + 1) * asks.TwoWay.TrialTakes(); asks.Duration != test.Longest ||
			asks.Duration < needs || asks.Duration > time.Hour {
			t.Errorf("%d s: a session of %v for %v of trials, at least %v", seconds, asks.Duration, test.Longest, needs)
		}
		if asks.RateMbps != 20 || asks.TwoWay.UpMbps != 100 ||
			asks.TwoWay.Seconds != max(seconds, twoway.ConfirmSeconds) {
			t.Errorf("%d s: it asks for %+v, %+v", seconds, asks, asks.TwoWay)
		}
	}
}

// Neither direction may be asked for more than the link carries, preamble and gap included.
func TestTheLoadOfATwoWayTestIsItsFasterDirection(t *testing.T) {
	for _, tc := range []struct {
		up, down float64
		field    string
	}{{100, 20, "upMbps"}, {20, 100, "downMbps"}} {
		load, ok := certify.Load(certify.TestTwoWay, (&twoWayPath{}).asked(tc.up, tc.down))
		if !ok || load.Field != tc.field || load.Mbps != 100 || math.Abs(load.WireShare-1.02) > 1e-9 {
			t.Errorf("%v up and %v down: %+v", tc.up, tc.down, load)
		}
	}
	cfg := (&twoWayPath{}).asked(0, 0)
	cfg.LinkBps = 10e6
	if load, _ := certify.Load(certify.TestTwoWay, cfg); math.Abs(load.Mbps*load.WireShare-10) > 1e-9 {
		t.Errorf("without a rate on a 10 Mbps link: %+v, want all that it carries", load)
	}
}
