// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type token [tokenSize]byte

// Session is one test master's use of the reflector.
type Session struct {
	// ID is random, and names the session in the log.
	ID uint32
	// Key marks the frames of the session's test, each way with a mark of its own.
	Key     FrameKey
	Peer    netip.Addr
	Request Request
	Started time.Time
	Ends    time.Time

	// Sent and Received count what the session's test moved, in bytes.
	Sent, Received atomic.Uint64

	ctx     context.Context
	cancel  context.CancelFunc
	conn    net.Conn
	writing sync.Mutex
	streams sync.WaitGroup

	// master is when the test master last gave a sign of life.
	master lastSign

	// step is what the end of the session is busy with.
	step atomic.Value

	mu     sync.Mutex
	tokens map[token]time.Time
	opened int
	// clear is when the next byte sent is within the session's rate.
	clear time.Time
	why   Reason
	ended chan struct{}

	farEnd    FarEnd
	inTrial   bool
	lastTrial uint32
}

// End finishes the session from outside it.
func (s *Session) End(why Reason) { s.end(why) }

// Ending names the step that the end of the session has come to, for the log if it
// hangs there.
func (s *Session) Ending(step string) { s.step.Store(step) }

// over is whether the session has ended and only has to be cleared away.
func (s *Session) over() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.why != ""
}

// leftBy is whether s is left over from a test master at peer that has gone: it asks for another
// session, and its sign of life in s is overdue. s ends by itself a few seconds later.
func (s *Session) leftBy(peer netip.Addr) bool {
	every := aliveEvery
	if s.Request.TwoWay != nil {
		every = twoWayAliveEvery
	}
	return s.Peer == peer && time.Since(s.master.last()) > every+time.Second
}

// Done is closed when the session has ended.
func (s *Session) Done() <-chan struct{} { return s.ended }

// end finishes the session for the first reason given.
func (s *Session) end(why Reason) {
	s.mu.Lock()
	first := s.why == ""
	if first {
		s.why = why
		clear(s.tokens)
		close(s.ended)
	}
	s.mu.Unlock()
	if !first {
		return
	}
	s.cancel()
	if why == ReasonFinished {
		// The test master ended it, and takes the end of the connection as the sign
		// that the next session can start. The server closes it after the release, and
		// does not keep it for one that takes too long.
		time.AfterFunc(letGoWithin, func() { _ = s.conn.Close() })
		return
	}
	// The test master is told why, but does not get to hold the session open by
	// not reading.
	_ = s.conn.SetDeadline(time.Now().Add(time.Second))
	_ = s.send(msgGoodbye, refusal{Reason: why})
	_ = s.conn.Close()
}

func (s *Session) send(t messageType, body any) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	return writeMessage(s.conn, t, body)
}

// run answers the test master until the session ends, and returns why it did.
func (s *Session) run() Reason {
	timeUp := time.AfterFunc(time.Until(s.Ends), func() { s.end(ReasonExpired) })
	defer timeUp.Stop()
	stop := context.AfterFunc(s.ctx, func() { s.end(ReasonRevoked) })
	defer stop()
	_ = s.conn.SetDeadline(time.Time{})
	if s.send(msgWelcome, welcome{SessionID: s.ID, Key: s.Key[:], Ends: s.Ends}) != nil {
		s.end(ReasonDisconnect)
	}
	s.Heard()
	if s.Request.TwoWay != nil {
		go s.master.whenQuiet(s.ended, func() { s.end(ReasonQuiet) })
	}
	for {
		if s.Request.TwoWay == nil { // whenQuiet knows better.
			_ = s.conn.SetReadDeadline(time.Now().Add(quietLimit))
		}
		kind, body, err := readMessage(s.conn)
		if err == nil {
			s.Heard()
			err = s.answer(kind, body)
		}
		if err != nil {
			s.end(endReason(err))
			<-s.ended
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.why
		}
	}
}

var errFinished = errors.New("finished")

func (s *Session) answer(kind messageType, body []byte) error {
	switch kind {
	case msgAlive:
		return s.send(msgAlive, struct{}{})
	case msgToken:
		issued, err := s.issue()
		if err != nil {
			return err
		}
		return s.send(msgToken, issued[:])
	case msgTrial:
		return s.beginTrial(body)
	case msgGoodbye:
		return errFinished
	case msgHello, msgWelcome, msgRefused, msgCheck, msgChecked, msgListening, msgCounted:
		return errProtocol
	default:
		return errProtocol
	}
}

func endReason(err error) Reason {
	switch {
	case errors.Is(err, errFinished):
		return ReasonFinished
	case errors.Is(err, os.ErrDeadlineExceeded):
		return ReasonQuiet
	case errors.Is(err, errProtocol):
		return ReasonRequest
	default:
		return ReasonDisconnect
	}
}

// issue makes a token for one more stream. A session gives out as many as the
// streams it asked for, so its limit holds however streams open and close.
func (s *Session) issue() (token, error) {
	var t token
	if _, err := rand.Read(t[:]); err != nil {
		return token{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.why != "" {
		return token{}, errEnded
	}
	if s.opened >= s.Request.Streams {
		return token{}, errProtocol
	}
	s.opened++
	s.tokens[t] = time.Now().Add(tokenLifetime)
	return t, nil
}

// redeem uses a token up. A caller it admits must call streams.Done.
func (s *Session) redeem(t token) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.tokens[t]
	delete(s.tokens, t)
	if !ok || s.why != "" || time.Now().After(until) {
		return false
	}
	s.streams.Add(1)
	return true
}

// Local is the address of this computer that the test master connected to.
func (s *Session) Local() netip.Addr {
	address, _ := netip.ParseAddrPort(s.conn.LocalAddr().String())
	return address.Addr().Unmap()
}

var errPace = errors.New("the session's rate cannot be paced")

// Pace waits until n more bytes are within the rate the session agreed. It lets a
// tenth of a second's worth go at once, so that waiting costs no throughput. It
// refuses a rate that no session can have, and a wait too long for a [time.Duration].
func (s *Session) Pace(ctx context.Context, n uint64) error {
	const (
		burst          = 100 * time.Millisecond
		bitsPerMegabit = 1e6
		bitsPerByte    = 8
	)
	nanoseconds := float64(n) * bitsPerByte / (s.Request.RateMbps * bitsPerMegabit) * float64(time.Second)
	if !canPace(s.Request.RateMbps) || nanoseconds >= math.MaxInt64 {
		return errPace
	}
	takes := time.Duration(nanoseconds)
	s.mu.Lock()
	now := time.Now()
	if earliest := now.Add(-burst); s.clear.Before(earliest) {
		s.clear = earliest
	}
	s.clear = s.clear.Add(takes)
	wait := s.clear.Sub(now)
	s.mu.Unlock()
	if wait <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
