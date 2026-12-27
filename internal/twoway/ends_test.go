// SPDX-License-Identifier: BUSL-1.1

package twoway_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// ends stands in for both ends of a session, and notes what happens in which order.
type ends struct {
	did                      []string
	started                  refsession.Trial
	sent                     dataplane.TwoWayTrial
	deadline                 time.Duration
	startErr, sendErr, count error
	here                     dataplane.TwoWayOutcome
}

func (e *ends) StartTrial(ctx context.Context, trial refsession.Trial) error {
	e.did, e.started = append(e.did, "start"), trial
	until, _ := ctx.Deadline()
	e.deadline = time.Until(until)
	return e.startErr
}

func (e *ends) master(trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error) {
	e.did, e.sent = append(e.did, "send"), *trial
	return &e.here, e.sendErr
}

func (*ends) Heard(bool) {}

func (e *ends) TrialCounts(_ context.Context, number uint32) (refsession.TrialCounts, error) {
	e.did = append(e.did, "count")
	return refsession.TrialCounts{Number: number, Sent: 200, Seconds: 10, Received: 90}, e.count
}

func (e *ends) run(ctx context.Context) (*twoway.Trial, error) {
	test := twoway.Test{Asked: rates(100, 50), FrameSize: 1000, Seconds: 10}
	return twoway.Ends(e, e.master, test, 1000)(ctx, refsession.Trial{Number: 3, UpMbps: 100, DownMbps: 50})
}

// The reflector listens before anything is sent, and counts once it has been.
func TestATrialRunsAtBothEnds(t *testing.T) {
	e := ends{here: dataplane.TwoWayOutcome{Sent: 100, Seconds: 10, Received: 199, Heard: true, Overlapped: true}}
	trial, err := e.run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"start", "send", "count"}; !slices.Equal(e.did, want) {
		t.Errorf("it did %v, want %v", e.did, want)
	}
	if e.started.Number != 3 || e.sent.Number != 3 || e.sent.FrameSize != 1000 ||
		e.sent.Warmup != refsession.TwoWayWarmup || e.sent.Measured != 10*time.Second {
		t.Errorf("the reflector began %+v and this computer %+v, want the same trial", e.started, e.sent)
	}
	// 100 Mbps of 1000-byte frames are 102 Mbps with preamble and gap.
	if math.Abs(e.sent.RatePct-10.2) > 1e-9 {
		t.Errorf("sent at %v %% of 1000 Mbps, want 10.2", e.sent.RatePct)
	}
	if takes := (refsession.TwoWay{Seconds: 10}).TrialTakes(); e.deadline < takes {
		t.Errorf("the reflector has %v to answer, and the trial takes %v", e.deadline, takes)
	}
	if up, down := trial.Ways[twoway.Up], trial.Ways[twoway.Down]; up.Lost() != 10 || down.Lost() != 1 {
		t.Errorf("lost %d up and %d down, want 10 and 1", up.Lost(), down.Lost())
	}
}

// This computer holds its frames back until it hears the reflector's, so one that comes too late
// may leave it with none sent. That is a trial to repeat, not a path that carries nothing.
func TestAReflectorThatComesTooLateSpoilsTheTrial(t *testing.T) {
	none := uint64(0)
	e := ends{here: dataplane.TwoWayOutcome{Seconds: 10, Heard: true, Dropped: &none}}
	test := twoway.Test{Asked: rates(100, 50), FrameSize: 1000, Seconds: 10}
	found, err := twoway.Run(t.Context(), test, twoway.Ends(&e, e.master, test, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if found.Doubt == "" || found.Trials != 1+twoway.Repeats || found.Passed() {
		t.Errorf("doubt %q after %d trials, want one after %d", found.Doubt, found.Trials, 1+twoway.Repeats)
	}
}

func TestATrialThatOneEndCannotRunHasNoCounts(t *testing.T) {
	broken := errors.New("broken")
	heard := dataplane.TwoWayOutcome{Sent: 100, Seconds: 10, Received: 199, Heard: true}
	for name, tc := range map[string]struct {
		ends ends
		want error
		did  int
	}{
		"the reflector does not start": {ends{startErr: broken, here: heard}, broken, 1},
		"this computer cannot send":    {ends{sendErr: broken, here: heard}, broken, 2},
		"this computer sends nothing":  {ends{here: dataplane.TwoWayOutcome{Heard: true, Overlapped: true}}, dataplane.ErrNoTrialsRun, 2},
		"no counts come":               {ends{count: broken, here: heard}, broken, 3},
		"nothing comes back":           {ends{here: dataplane.TwoWayOutcome{Seconds: 10}}, twoway.ErrNothingCameBack, 3},
	} {
		if trial, err := tc.ends.run(
			t.Context(),
		); trial != nil || !errors.Is(err, tc.want) ||
			len(tc.ends.did) != tc.did {
			t.Errorf("%s: %+v, %v after %v; want %v", name, trial, err, tc.ends.did, tc.want)
		}
	}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	var e ends
	if _, err := e.run(over); !errors.Is(err, context.Canceled) || len(e.did) != 0 {
		t.Errorf("after the run was stopped: %v, %v; want nothing started", err, e.did)
	}
}
