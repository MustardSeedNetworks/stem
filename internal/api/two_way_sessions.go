// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	// twoWayLookEvery is how often a trial's bytes are added to its session.
	twoWayLookEvery = 50 * time.Millisecond
	// twoWaySaysEvery is how often a reflector that has stopped sending says that it is there
	// while the test master's last frames arrive.
	twoWaySaysEvery = time.Second
	// twoWayLinkEvery is how often a trial's link is looked at again.
	twoWayLinkEvery = time.Second
	// twoWayLinkWithin is how long a driver may take to say how fast its link is.
	twoWayLinkWithin = 2 * time.Second
	// twoWayOvertime is how much longer than planned a trial may take.
	twoWayOvertime = time.Second

	// tagBytes is what a VLAN tag adds to a frame.
	tagBytes = 4
)

// farEnd is the reflector's half of one trial.
type farEnd interface {
	Run(ctx context.Context, trial *dataplane.TwoWayTrial) (*dataplane.TwoWayOutcome, error)
	Progress() (uint64, uint64)
	Close() error
	// Released is closed once nothing is held any more, the port included.
	Released() <-chan struct{}
}

// twoWaySessions is the reflector's half of paired two-way tests. It sends a stream of its
// own, so it stays below what this computer's link carries, whatever it is asked for, and
// stops with the session even if the sending thread does not.
type twoWaySessions struct {
	open func(*dataplane.FarEndConfig) (farEnd, error)
	// link is the interface that a session's test runs on, and how fast it is now.
	link func(*refsession.Session) (string, linkspeed.Speed)
	// reflectorPort is the UDP port that the running reflector answers on, or 0.
	reflectorPort func() uint16

	mu sync.Mutex
	// stuck is how many trials were cut off and have not returned, and unstoppable how many
	// of them can still send.
	stuck, unstoppable int
	// haltDue is that the reflector has to stop, once the session is over.
	haltDue bool
}

// newTwoWaySessions is nil where this build cannot send: the reflector then refuses every
// two-way test.
func (s *Server) newTwoWaySessions() *twoWaySessions {
	if available, _ := s.dataplaneAvailable(); !available {
		return nil
	}
	return &twoWaySessions{
		open: func(cfg *dataplane.FarEndConfig) (farEnd, error) { return dataplane.OpenFarEnd(cfg) },
		link: func(session *refsession.Session) (string, linkspeed.Speed) {
			iface := interfaceWith(session.Local())
			speed, err := s.linkSpeed(iface)
			if err != nil {
				return iface, linkspeed.Speed{}
			}
			return iface, speed
		},
		reflectorPort: s.runningReflectorPort,
	}
}

// runningReflectorPort is the UDP port that the running reflector answers on, or 0.
func (s *Server) runningReflectorPort() uint16 {
	s.statsMu.RLock()
	defer s.statsMu.RUnlock()
	if s.reflectorExec == nil || !s.reflectorExec.IsRunning() {
		return 0
	}
	return *reflectorStartConfig(s.reflectorRun).Port
}

// held is what an earlier trial that did not end holds up, for the Reflector page.
func (w *twoWaySessions) held() string {
	switch {
	case w == nil:
		return ""
	case w.ready(refsession.TestBroadcast) != nil:
		return "restart"
	case w.ready(refsession.TestTwoWay) != nil:
		return "ending"
	default:
		return ""
	}
}

// ready refuses a session while an earlier trial goes on: a two-way one in any case, and any
// other as long as frames of that trial could still come.
func (w *twoWaySessions) ready(test refsession.Test) *refsession.RefusedError {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.unstoppable > 0 || test == refsession.TestTwoWay && w.stuck > 0 {
		return &refsession.RefusedError{Reason: refsession.ReasonEnding}
	}
	return nil
}

// takeHalt is whether the reflector has to stop now.
func (w *twoWaySessions) takeHalt() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	due := w.haltDue
	w.haltDue = false
	return due
}

// linkNow is link, or nothing known when the driver does not answer: the end of a session
// must not wait for it.
func (w *twoWaySessions) linkNow(session *refsession.Session) (string, linkspeed.Speed) {
	type answer struct {
		iface string
		speed linkspeed.Speed
	}
	answers := make(chan answer, 1)
	go func() {
		iface, speed := w.link(session)
		answers <- answer{iface, speed}
	}()
	select {
	case a := <-answers:
		return a.iface, a.speed
	case <-time.After(twoWayLinkWithin):
		return "", linkspeed.Speed{}
	}
}

// fits refuses a session at more than this end's link carries.
func (w *twoWaySessions) fits(session *refsession.Session) *refsession.RefusedError {
	_, speed := w.linkNow(session)
	asked := session.Request.TwoWay
	return twoWayLoad{asked.FrameSize, asked.UpMbps, session.Request.RateMbps}.fits(speed)
}

// twoWayLoad is what a trial puts on a link, in Mbps of frames.
type twoWayLoad struct {
	frameSize int
	up, down  float64
}

// fits refuses a load that a link of speed does not carry with the preamble and the gap of
// each frame. Over half duplex both ways share it.
func (l twoWayLoad) fits(speed linkspeed.Speed) *refsession.RefusedError {
	const rounding = 1 + 1e-9
	if speed.Mbps <= 0 {
		return &refsession.RefusedError{Reason: refsession.ReasonLinkUnknown}
	}
	carries := portMbps(speed) * float64(l.frameSize) / wireBytes(l.frameSize, speed.TagBytes)
	switch {
	case speed.Limit == linkspeed.HalfDuplex && l.up+l.down > carries*rounding:
		return &refsession.RefusedError{Reason: refsession.ReasonLinkShared, Limit: carries}
	case max(l.up, l.down) > carries*rounding:
		return &refsession.RefusedError{Reason: refsession.ReasonLink, Limit: carries}
	}
	return nil
}

// portMbps is the rate that frames go out at, one after another.
func portMbps(speed linkspeed.Speed) float64 {
	if speed.Limit == linkspeed.HalfDuplex {
		return speed.Mbps / linkspeed.HalfDuplexShare
	}
	return speed.Mbps
}

// wireBytes is what a frame takes on the wire.
func wireBytes(frameSize, tags int) float64 {
	const preambleAndGap = 20
	return float64(frameSize + preambleAndGap + tags)
}

// run is a [refsession.FarEnd].
func (w *twoWaySessions) run(
	ctx context.Context, session *refsession.Session, trial refsession.Trial, listening func(),
) refsession.TrialCounts {
	frameSize := session.Request.TwoWay.FrameSize
	load := twoWayLoad{frameSize, trial.UpMbps, trial.DownMbps}
	iface, speed := w.linkNow(session)
	size, ok := safeIntToUint16(frameSize)
	if !ok || load.fits(speed) != nil {
		return refsession.TrialCounts{Failure: refsession.TrialLink}
	}
	if w.reflectorPort() == refsession.TwoWayPort {
		return refsession.TrialCounts{Failure: refsession.TrialNoPort}
	}
	lineMbps := portMbps(speed) * wireBytes(frameSize, 0) / wireBytes(frameSize, speed.TagBytes)
	far, err := w.open(&dataplane.FarEndConfig{
		Interface: iface, Local: session.Local(), Master: session.Peer, Key: session.Key,
		Port: refsession.TwoWayPort, LineRateBps: uint64(lineMbps * bitsPerMegabit),
	})
	if err != nil {
		return refsession.TrialCounts{Failure: trialFailure(session, err)}
	}
	tagged := speed
	tagged.TagBytes += tagBytes
	const percent = 100
	t := &twoWayRun{
		twoWaySessions: w, session: session, far: far, load: load, iface: iface,
		trial: dataplane.TwoWayTrial{
			Number: trial.Number, FrameSize: uint32(size),
			RatePct:  min(percent, percent*trial.DownMbps*wireBytes(frameSize, 0)/float64(frameSize)/lineMbps),
			TagFits:  load.fits(tagged) == nil,
			Warmup:   refsession.TwoWayWarmup,
			Measured: time.Duration(session.Request.TwoWay.Seconds) * time.Second,
		},
	}
	outcome, err := t.run(ctx, listening)
	if err != nil {
		return refsession.TrialCounts{Failure: trialFailure(session, err)}
	}
	return refsession.TrialCounts{
		Sent: outcome.Sent, NotSent: outcome.NotSent, Uneven: outcome.Uneven, Seconds: outcome.Seconds,
		Received: outcome.Received, Duplicates: outcome.Duplicates, Foreign: outcome.Foreign,
		Dropped: outcome.Dropped, Overlapped: outcome.Overlapped,
	}
}

// trialFailure is what the test master is told of err, which the log has in full.
func trialFailure(session *refsession.Session, err error) refsession.TrialFailure {
	switch {
	case errors.Is(err, dataplane.ErrPortTaken):
		return refsession.TrialNoPort
	case errors.Is(err, dataplane.ErrNothingArrived):
		return refsession.TrialNothingArrived
	case errors.Is(err, dataplane.ErrTwoTags):
		return refsession.TrialTwoTags
	case errors.Is(err, dataplane.ErrTagDoesNotFit):
		return refsession.TrialLink
	case errors.Is(err, dataplane.ErrCancelled), errors.Is(err, dataplane.ErrStillRuns): // logged by leaveBehind
	default:
		logging.Error("The reflector could not run its half of a two-way test", "event", "reflector.session.failed",
			"client_ip", session.Peer.String(), "error", err)
	}
	return refsession.TrialFailed
}

// twoWayRun is one trial.
type twoWayRun struct {
	*twoWaySessions

	session *refsession.Session
	far     farEnd
	trial   dataplane.TwoWayTrial
	load    twoWayLoad
	iface   string

	sent, heard uint64
	// said is when the test master last had a frame or a message of the trial.
	said time.Time
}

type twoWayResult struct {
	outcome *dataplane.TwoWayOutcome
	err     error
}

// run returns when the trial is over, and at most as long after the end of ctx as
// [dataplane.FarEnd.Close] takes: a trial that goes on then is left behind without its socket.
func (t *twoWayRun) run(ctx context.Context, listening func()) (*dataplane.TwoWayOutcome, error) {
	ctx, cancel := context.WithTimeout(ctx, t.session.Request.TwoWay.TrialTakes()+twoWayOvertime)
	defer cancel()
	ran := make(chan twoWayResult, 1)
	go func() {
		outcome, err := t.far.Run(ctx, &t.trial)
		ran <- twoWayResult{outcome, err}
	}()
	// This has a goroutine of its own, which the trial cannot hold up.
	closed := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() { closed <- t.far.Close() })
	go t.watchLink(ctx)
	listening()
	look := time.NewTicker(twoWayLookEvery)
	defer look.Stop()
	for {
		select {
		case <-look.C:
			t.count()
		case result := <-ran:
			t.count()
			if stop() {
				t.closed(t.far.Close())
			} else {
				t.closed(<-closed)
			}
			return result.outcome, result.err
		case err := <-closed:
			t.count()
			if errors.Is(err, dataplane.ErrStillRuns) {
				t.leaveBehind(err)
				return nil, err
			}
			t.closed(err)
			result := <-ran
			return result.outcome, result.err
		}
	}
}

// closed notes what could not be let go after a trial that has ended. Its counts still hold.
func (t *twoWayRun) closed(err error) {
	if err != nil {
		logging.Warn("What a two-way test held could not be let go", "event", "reflector.session.failed",
			"client_ip", t.session.Peer.String(), "error", err)
	}
}

// count brings the session up to date with what the trial sent and heard.
func (t *twoWayRun) count() {
	sent, heard := t.far.Progress()
	if sent > t.sent {
		t.session.Sent.Add(sent - t.sent)
		t.sent, t.said = sent, time.Now()
	}
	if heard > t.heard {
		t.session.Received.Add((heard - t.heard) * uint64(t.trial.FrameSize))
		t.session.Heard()
		t.heard = heard
		if t.sent > 0 && time.Since(t.said) > twoWaySaysEvery {
			t.said = time.Now()
			t.session.StillHere()
		}
	}
}

// watchLink ends the session when its link has become too slow for the trial. It has a
// goroutine of its own: the count of the bytes must not wait for the driver.
func (t *twoWayRun) watchLink(ctx context.Context) {
	ticker := time.NewTicker(twoWayLinkEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		iface, speed := t.linkNow(t.session)
		refused := t.load.fits(speed)
		if iface != t.iface {
			refused = &refsession.RefusedError{Reason: refsession.ReasonLinkUnknown}
		}
		if ctx.Err() == nil && refused != nil {
			t.session.End(refused.Reason)
			return
		}
	}
}

// leaveBehind goes on without a trial that did not end. No other two-way test runs until it
// has let go of all it held, and the reflector is stopped when the session has ended: nobody
// knows what the stuck thread does.
func (t *twoWayRun) leaveBehind(err error) {
	sends := 0
	if errors.Is(err, dataplane.ErrStillSends) {
		sends = 1
	}
	t.mu.Lock()
	t.stuck++
	t.unstoppable += sends
	t.haltDue = true
	t.mu.Unlock()
	logging.Error("The reflector is being stopped: a two-way test did not end with its session",
		"event", "reflector.session.failed", "client_ip", t.session.Peer.String(), "still_sends", sends > 0,
		"error", err)
	go func() {
		<-t.far.Released()
		t.mu.Lock()
		t.stuck--
		t.unstoppable -= sends
		t.mu.Unlock()
		logging.Info("The two-way test that did not end is over", "event", "reflector.session.ended",
			"client_ip", t.session.Peer.String())
	}()
}
