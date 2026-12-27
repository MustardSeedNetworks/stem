// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// A two-way test loads both directions at once: the test master sends up, and the
// reflector sends a stream of its own down. It goes through trials of other rates, one
// after another. The frames are described in include/stem_twoway.h.

// What both ends keep to in every trial.
const (
	// TwoWayPort is the reflector's UDP port for these frames, open only during a trial.
	// The port that it reflects on drops what it does not answer.
	TwoWayPort = 3843
	// TwoWayWarmup is how long each end sends before its measured part and after it.
	TwoWayWarmup = 2 * time.Second
	// twoWayLate is how long each end waits at most until no more frames arrive: a slow link with
	// a long queue goes on delivering them. TWOWAY_LATE_MOST_NS in twoway.c is the same.
	twoWayLate = 6 * time.Second

	// Both ends send at a rate that nothing slows down, so an end that loses the other stops much
	// sooner than in another session: when neither a message nor a frame has come for
	// twoWayQuiet. The test master says that it is there once no frame has said for
	// twoWayAliveEvery that the reflector hears it. An end that has finished its half of a trial
	// sends no more, and waits twoWayLate longer: behind a long queue the other is silent.
	twoWayAliveEvery = time.Second
	twoWayQuiet      = 3 * time.Second
	// twoWayAcked is long enough for TCP to acknowledge a message that has arrived: Linux
	// waits up to 200 ms.
	twoWayAcked = 250 * time.Millisecond

	// The frames that have room for their mark, and the longest that Stem sends.
	minTwoWayFrame = 70
	maxTwoWayFrame = 9216
)

// TwoWay is what a two-way test asks for beside [Request.RateMbps], the most that the
// reflector sends.
type TwoWay struct {
	// UpMbps is the most that the test master sends.
	UpMbps float64 `json:"upMbps"`
	// FrameSize is of every frame, in bytes, with its checksum.
	FrameSize int `json:"frameSize"`
	// Seconds is how long the measured part of the longest trial is.
	Seconds int `json:"seconds"`
}

// TrialTakes is how long the longest trial of w lasts at most. The reflector's half begins with the
// test master's first frame, for which it waits as long as a warm-up lasts.
func (w TwoWay) TrialTakes() time.Duration {
	return TwoWayWarmup + TwoWayWarmup + time.Duration(w.Seconds)*time.Second + TwoWayWarmup + twoWayLate
}

// possible is whether at least one trial of w fits into a session of duration.
func (w TwoWay) possible(duration time.Duration) bool {
	return w.FrameSize >= minTwoWayFrame && w.FrameSize <= maxTwoWayFrame &&
		w.Seconds > 0 && time.Duration(w.Seconds) <= duration/time.Second && w.TrialTakes() <= duration
}

// Trial is one trial of a two-way test. Its rates are of frame bits, like the session's.
type Trial struct {
	// Number marks the trial's frames, so a session gives each one once, going up from 1.
	Number   uint32  `json:"number"`
	UpMbps   float64 `json:"upMbps"`
	DownMbps float64 `json:"downMbps"`
	// Seconds is how long its measured part is, at most the session's.
	Seconds int `json:"seconds"`
}

// TrialCounts is what the reflector sent and received in a trial, or why there is
// nothing. Loss is one end's Sent against the other's Received.
type TrialCounts struct {
	Number  uint32       `json:"number"`
	Failure TrialFailure `json:"failure,omitempty"`

	Sent uint64 `json:"sent"`
	// NotSent is due and neither sent nor lost: this computer could not.
	NotSent uint64 `json:"notSent"`
	// Uneven is sent ahead of the rate or beside a gap, which can cost as many frames at a
	// queue or a policer.
	Uneven uint64 `json:"uneven"`
	// Seconds is how long the measured part was open, not the time between its first frame
	// and its last. It ends once its time is over, so it is never shorter than planned.
	Seconds float64 `json:"seconds"`

	Received   uint64 `json:"received"`
	Duplicates uint64 `json:"duplicates"`
	// Foreign is frames of this test that the other end did not make.
	Foreign uint64 `json:"foreign"`
	// Dropped is lost in this computer's own socket, or nil when it cannot say: loss is then
	// not known to be the network's. A message without it is refused.
	Dropped *uint64 `json:"dropped"`
	// Delay is nil when too few frames arrived. A message without it is refused.
	Delay *DelayGrowth `json:"delay"`
	// Overlapped is whether the other end's frames were here before this end measured.
	Overlapped bool `json:"overlapped"`
}

// DelayGrowth is by how much the frames came later and later while a trial was measured, and by
// how much that may be off, because the delay also varies.
type DelayGrowth struct {
	GrowthMs    float64 `json:"growthMs"`
	UncertainMs float64 `json:"uncertainMs"`
}

// whole is whether c can be of a whole trial of seconds. A computer that ends the measured part
// more than a second late has not kept the rate.
func (c TrialCounts) whole(seconds int) bool {
	return c.Sent+c.NotSent > 0 && c.Seconds >= float64(seconds) && c.Seconds <= float64(seconds)+1
}

// TrialFailure is why the reflector has no counts of a trial.
type TrialFailure string

// The failures, a closed set.
const (
	// TrialNoPort is a UDP port that another program holds.
	TrialNoPort TrialFailure = "port"
	// TrialNothingArrived is a path that lets none of the test master's frames through: a
	// firewall, more likely than loss.
	TrialNothingArrived TrialFailure = "nothing_arrived"
	// TrialTwoTags is frames that arrive with two VLAN tags, which the reflector cannot send.
	TrialTwoTags TrialFailure = "two_tags"
	// TrialLink is a trial that the reflector's link does not carry, as it is now or with the
	// VLAN tag that the frames came with.
	TrialLink TrialFailure = "link"
	// TrialFailed is any other fault of the reflector's.
	TrialFailed TrialFailure = "failed"
)

// TrialError is a trial the reflector has no counts of.
type TrialError struct{ Failure TrialFailure }

func (e *TrialError) Error() string {
	switch e.Failure {
	case TrialNoPort:
		return "another program on the reflector holds the UDP port of the two-way test"
	case TrialNothingArrived:
		return "none of the test's frames reached the reflector"
	case TrialTwoTags:
		return "the test's frames reach the reflector with two VLAN tags"
	case TrialLink:
		return "the reflector's link does not carry this trial"
	case TrialFailed:
	}
	return "the reflector could not run its half of the trial"
}

// ErrSendsNothing is a reflector that cannot run its half of a two-way test: an older one,
// which reads the request as one for no test that it knows.
var ErrSendsNothing = errors.New("this reflector cannot send a stream of its own; update it")

// lastSign is when the other end of a two-way session last gave a sign of life.
type lastSign struct {
	at atomic.Pointer[time.Time]
	// rests is set from the end of this end's half of a trial until the next trial begins.
	rests atomic.Bool
}

func (l *lastSign) heard()          { l.at.Store(new(time.Now())) }
func (l *lastSign) last() time.Time { return *l.at.Load() }

// whenQuiet calls end once there has been no sign for twoWayQuiet, or while this end rests for
// twoWayLate more, unless done is closed first.
// A deadline on the connection would not do: a full link can hold its messages up while the
// frames arrive.
func (l *lastSign) whenQuiet(done <-chan struct{}, end func()) {
	for {
		limit := twoWayQuiet
		if l.rests.Load() {
			limit += twoWayLate
		}
		left := time.Until(l.last().Add(limit))
		if left <= 0 {
			end()
			return
		}
		select {
		case <-done:
			return
		case <-time.After(min(left, twoWayQuiet)): // The rest may be over by then.
		}
	}
}

// Heard notes a sign of life of the test master: a message, or a frame of its trial.
func (s *Session) Heard() { s.master.heard() }

// Heard notes a frame of the reflector's half of a trial. answers is that one says that the
// reflector hears this end's frames.
func (c *Client) Heard(answers bool) {
	c.reflector.heard()
	if answers {
		c.answered.heard()
	}
}

// FarEnd runs the reflector's half of a trial. It calls listening once the test master's
// frames can arrive, and then sends to the session's peer and to nobody else, at no more
// than the trial's rate. It adds the bytes of each batch of frames to s.Sent as it sends it,
// well under a second apart, because the session is held to its rate by them, and calls
// s.Heard while the test master's frames arrive. It returns
// when the trial is over, or when none of the test master's frames has come within the
// warm-up; ctx ends with the session.
type FarEnd func(ctx context.Context, s *Session, t Trial, listening func()) TrialCounts

// beginTrial starts the reflector's half of the trial in body, unless the session did
// not ask for it.
func (s *Session) beginTrial(body []byte) error {
	var t Trial
	if err := decodeBody(body, &t); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.why != "" {
		return errEnded
	}
	if s.Request.TwoWay == nil || s.inTrial || t.Number <= s.lastTrial ||
		!canPace(t.UpMbps) || t.UpMbps > s.Request.TwoWay.UpMbps ||
		!canPace(t.DownMbps) || t.DownMbps > s.Request.RateMbps ||
		t.Seconds <= 0 || t.Seconds > s.Request.TwoWay.Seconds {
		return errProtocol
	}
	s.inTrial, s.lastTrial = true, t.Number
	s.master.rests.Store(false)
	s.streams.Go(func() { s.runTrial(t) })
	return nil
}

func (s *Session) runTrial(t Trial) {
	// The test master takes one word that this end listens, and only before the counts.
	var saying sync.Mutex
	said := false
	counts := s.farEnd(s.ctx, s, t, func() {
		saying.Lock()
		defer saying.Unlock()
		if !said {
			said = true
			_ = s.send(msgListening, trialReady{Number: t.Number})
		}
	})
	saying.Lock()
	said = true
	saying.Unlock()
	counts.Number = t.Number
	s.master.rests.Store(true)
	// The test master may start the next trial as soon as it has these.
	s.mu.Lock()
	s.inTrial = false
	over := s.why != "" || s.ctx.Err() != nil
	s.mu.Unlock()
	if !over { // One that was cut short has no counts.
		_ = s.send(msgCounted, counts)
	}
}

type trialReady struct {
	Number uint32 `json:"number"`
}

// trialAnswer is the reflector's word on a trial: that it listens, or its counts.
type trialAnswer struct {
	listening bool
	counts    TrialCounts
}

// trialAnswers is how many the reflector can give before the test master takes one.
const trialAnswers = 2

func readTrialAnswer(kind messageType, body []byte) (trialAnswer, error) {
	if kind == msgListening {
		var ready trialReady
		err := decodeBody(body, &ready)
		return trialAnswer{listening: true, counts: TrialCounts{Number: ready.Number}}, err
	}
	var said struct {
		TrialCounts

		Dropped json.RawMessage `json:"dropped"`
		Delay   json.RawMessage `json:"delay"`
	}
	if err := decodeBody(body, &said); err != nil {
		return trialAnswer{}, err
	}
	// Decoded at once, a figure that is missing would read as one that is not known.
	if said.Dropped == nil || said.Delay == nil {
		return trialAnswer{}, errProtocol
	}
	var delay struct{ GrowthMs, UncertainMs *float64 }
	answer := trialAnswer{counts: said.TrialCounts}
	err := errors.Join(decodeBody(said.Dropped, &answer.counts.Dropped), decodeBody(said.Delay, &delay))
	// Half a figure is not known either, and must not read as a delay that did not grow.
	if delay.GrowthMs != nil && delay.UncertainMs != nil && *delay.UncertainMs >= 0 {
		answer.counts.Delay = &DelayGrowth{GrowthMs: *delay.GrowthMs, UncertainMs: *delay.UncertainMs}
	}
	return answer, err
}

// takeTrialAnswer keeps an answer for [Client.trialAnswer], and is false for one that it
// cannot read or that nobody waits for. It never waits itself: the end of the session comes
// over the same connection.
func (c *Client) takeTrialAnswer(kind messageType, body []byte) bool {
	answer, err := readTrialAnswer(kind, body)
	if err != nil {
		return false
	}
	select {
	case c.trials <- answer:
		return true
	default:
		return false
	}
}

// StartTrial has the reflector begin its half of t, and returns when it listens. The test
// master's frames have to follow now: the reflector sends when the first has arrived.
func (c *Client) StartTrial(ctx context.Context, t Trial) error {
	if err := c.sendBody(msgTrial, t); err != nil {
		return err
	}
	answer, err := c.trialAnswer(ctx, t.Number)
	if err != nil {
		return err
	}
	if !answer.listening {
		return &TrialError{Failure: answer.counts.Failure}
	}
	c.begun = t
	c.reflector.rests.Store(false)
	// It heard this end just now: no message is due before the trial's first frames can say so.
	c.answered.heard()
	// Beside the trial's frames the acknowledgement of that answer could be lost again and
	// again, and the reflector's counts would have to wait for it.
	select {
	case <-time.After(twoWayAcked):
		return nil
	case <-c.done:
		return errEnded
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TrialCounts waits for the reflector's counts of the trial that [Client.StartTrial]
// began. This end's frames have to be over.
func (c *Client) TrialCounts(ctx context.Context, number uint32) (TrialCounts, error) {
	c.reflector.rests.Store(true)
	answer, err := c.trialAnswer(ctx, number)
	if err != nil {
		return TrialCounts{}, err
	}
	if answer.listening {
		c.end(ReasonRequest)
		return TrialCounts{}, errProtocol
	}
	if answer.counts.Failure != "" {
		return TrialCounts{}, &TrialError{Failure: answer.counts.Failure}
	}
	if !answer.counts.whole(c.begun.Seconds) {
		return TrialCounts{}, &TrialError{Failure: TrialFailed}
	}
	return answer.counts, nil
}

// trialAnswer is the next answer. One to another trial, or none before ctx is over, ends
// the session: what the reflector sends now is not known.
func (c *Client) trialAnswer(ctx context.Context, number uint32) (trialAnswer, error) {
	select {
	case answer := <-c.trials:
		if c.Why() != "" { // It came with the end, and the end counts.
			return trialAnswer{}, errEnded
		}
		if answer.counts.Number != number {
			c.end(ReasonRequest)
			return trialAnswer{}, errProtocol
		}
		return answer, nil
	case <-c.done:
		return trialAnswer{}, errEnded
	case <-ctx.Done():
		c.end(ReasonDisconnect)
		return trialAnswer{}, ctx.Err()
	}
}
