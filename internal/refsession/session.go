// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"crypto/rand"
	"errors"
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
	// Key marks the session's broadcast frames and their answers.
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

	mu     sync.Mutex
	tokens map[token]time.Time
	opened int
	why    Reason
	ended  chan struct{}
}

// End finishes the session from outside it.
func (s *Session) End(why Reason) { s.end(why) }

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
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(quietLimit))
		kind, _, err := readMessage(s.conn)
		if err == nil {
			err = s.answer(kind)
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

func (s *Session) answer(kind messageType) error {
	switch kind {
	case msgAlive:
		return s.send(msgAlive, struct{}{})
	case msgToken:
		issued, err := s.issue()
		if err != nil {
			return err
		}
		return s.send(msgToken, issued[:])
	case msgGoodbye:
		return errFinished
	case msgHello, msgWelcome, msgRefused:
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
